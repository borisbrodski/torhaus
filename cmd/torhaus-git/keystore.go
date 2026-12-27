package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// secretSource hands out a short-lived upstream token for a secret's name.
type secretSource interface {
	token(name string) (string, error)
}

// baoSecrets reads a secret from OpenBao's key-value store (version 2, mounted
// at secret/) with the gateway's own token, whose policy lets it read the
// secrets of its remotes and nothing else. A secret holds either
//
//	token                                   a fine-grained token, used as it is, or
//	app_id, installation_id, private_key    a GitHub App, from which a token of
//	                                        one hour is made for each use.
type baoSecrets struct {
	addr      string
	tokenFile string
	hc        *http.Client
	githubAPI string // tests only; "" = https://api.github.com

	mu    sync.Mutex
	cache map[string]minted
}

type minted struct {
	token   string
	expires time.Time
}

// newBao reaches OpenBao over a Unix socket ("unix:///path") or over HTTP.
func newBao(addr, tokenFile string) *baoSecrets {
	b := &baoSecrets{addr: strings.TrimRight(addr, "/"), tokenFile: tokenFile, hc: &http.Client{Timeout: 20 * time.Second}}
	if sock, ok := strings.CutPrefix(addr, "unix://"); ok {
		b.addr = "http://bao"
		b.hc.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}
	}
	return b
}

// keepAlive renews the gateway's own token twice a day: it is a periodic
// token, which lives as long as it is renewed and no longer.
func (b *baoSecrets) keepAlive() {
	for {
		if own, err := os.ReadFile(b.tokenFile); err == nil {
			req, _ := http.NewRequest("POST", b.addr+"/v1/auth/token/renew-self", bytes.NewReader([]byte("{}")))
			req.Header.Set("X-Vault-Token", strings.TrimSpace(string(own)))
			if res, err := b.hc.Do(req); err != nil {
				log.Printf(`{"event":"keystore_renew_failed","error":%q}`, err.Error())
			} else {
				res.Body.Close()
				if res.StatusCode != 200 {
					log.Printf(`{"event":"keystore_renew_failed","status":%d}`, res.StatusCode)
				}
			}
		}
		time.Sleep(12 * time.Hour)
	}
}

func (b *baoSecrets) token(name string) (string, error) {
	fields, err := b.read(name)
	if err != nil {
		return "", err
	}
	if t := fields["token"]; t != "" {
		return t, nil
	}
	if fields["app_id"] != "" && fields["installation_id"] != "" && fields["private_key"] != "" {
		b.mu.Lock()
		defer b.mu.Unlock()
		if m, ok := b.cache[name]; ok && time.Until(m.expires) > 5*time.Minute {
			return m.token, nil
		}
		api := b.githubAPI
		if api == "" {
			api = "https://api.github.com"
		}
		tok, exp, err := appToken(b.hc, api, fields["app_id"], fields["installation_id"], fields["private_key"])
		if err != nil {
			return "", err
		}
		if b.cache == nil {
			b.cache = map[string]minted{}
		}
		b.cache[name] = minted{tok, exp}
		return tok, nil
	}
	return "", fmt.Errorf("the secret %s has neither a token nor a GitHub App", name)
}

func (b *baoSecrets) read(name string) (map[string]string, error) {
	if strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
		return nil, errors.New("not a secret's name: " + name)
	}
	own, err := os.ReadFile(b.tokenFile)
	if err != nil {
		return nil, errors.New("the gateway has no keystore token yet")
	}
	req, _ := http.NewRequest("GET", b.addr+"/v1/secret/data/"+name, nil)
	req.Header.Set("X-Vault-Token", strings.TrimSpace(string(own)))
	res, err := b.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the keystore did not answer: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, fmt.Errorf("the keystore has no secret %s yet", name)
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the keystore answered %d for %s", res.StatusCode, name)
	}
	var out struct {
		Data struct {
			Data map[string]string `json:"data"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out.Data.Data, nil
}

// appToken makes an installation token of a GitHub App: a JSON web token
// signed with the app's key proves the app, and GitHub answers with a token
// for the one installation, valid for an hour.
func appToken(hc *http.Client, api, appID, installation, keyPEM string) (string, time.Time, error) {
	blk, _ := pem.Decode([]byte(keyPEM))
	if blk == nil {
		return "", time.Time{}, errors.New("the app's private key is not PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(blk.Bytes); err == nil {
		key = k
	} else if k8, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
		if rk, ok := k8.(*rsa.PrivateKey); ok {
			key = rk
		}
	}
	if key == nil {
		return "", time.Time{}, errors.New("the app's private key is not an RSA key")
	}
	now := time.Now()
	enc := base64.RawURLEncoding
	head := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"iat": now.Add(-60 * time.Second).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": appID})
	signing := head + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", time.Time{}, err
	}
	jwt := signing + "." + enc.EncodeToString(sig)
	req, _ := http.NewRequest("POST", api+"/app/installations/"+installation+"/access_tokens", bytes.NewReader(nil))
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "torhaus-git")
	res, err := hc.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("GitHub did not answer: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 201 {
		return "", time.Time{}, fmt.Errorf("GitHub answered %d when asked for an installation token", res.StatusCode)
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil || out.Token == "" {
		return "", time.Time{}, errors.New("GitHub's answer had no token")
	}
	return out.Token, out.ExpiresAt, nil
}
