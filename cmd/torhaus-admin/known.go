package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"torhaus/internal/config"
)

// known tells the settings editor names that stand outside the file, so that
// it can offer them: what the model endpoints serve, which secrets the password
// store has, which branches a repository has. Names only, never a value. Only
// endpoints of the saved file are asked, never an address the page sends.
type known struct {
	conf       string
	ks         *keystore
	gitControl string
}

func (k *known) get(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"secrets": []string{}, "models": map[string][]string{}, "branches": map[string][]string{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	do := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	models := map[string][]string{}
	for _, u := range k.endpoints() {
		do(func() {
			if names := modelNames(u); len(names) > 0 {
				mu.Lock()
				models[u] = names
				mu.Unlock()
			}
		})
	}
	// Whoever may enter the store sees the names there anyway.
	if k.ks != nil && k.ks.open && k.ks.there() {
		do(func() {
			names, err := k.ks.names()
			if err != nil {
				logEvent("keystore_names_failed", "error", err.Error())
				return
			}
			mu.Lock()
			out["secrets"] = names
			mu.Unlock()
		})
	}
	if k.gitControl != "" {
		do(func() {
			hc := socketClient(k.gitControl, 5*time.Second)
			res, err := hc.Get("http://git/branches")
			if err != nil {
				return
			}
			defer res.Body.Close()
			var b map[string][]string
			if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&b) == nil {
				mu.Lock()
				out["branches"] = b
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	out["models"] = models
	writeJSON(w, out)
}

func socketClient(sock string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}}
}

// endpoints is every base_url in the saved file.
func (k *known) endpoints() []string {
	text, err := os.ReadFile(filepath.Join(k.conf, "torhaus.yaml"))
	if err != nil {
		return nil
	}
	c, _ := config.Check(text)
	if c == nil {
		return nil
	}
	return c.Endpoints()
}

func modelNames(base string) []string {
	hc := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(strings.TrimRight(base, "/") + "/models")
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var m struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&m) != nil {
		return nil
	}
	var out []string
	for _, d := range m.Data {
		out = append(out, d.ID)
	}
	return out
}

// names lists the secrets by name, folders included, four levels deep.
func (k *keystore) names() ([]string, error) {
	pw, err := os.ReadFile(filepath.Join(k.dir, "ui-password"))
	if err != nil {
		return nil, err
	}
	hc := socketClient(filepath.Join(k.dir, "run", "bao.sock"), 5*time.Second)
	call := func(method, path, token string, in, out any) (int, error) {
		b, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, "http://keystore/v1/"+path, bytes.NewReader(b))
		if token != "" {
			req.Header.Set("X-Vault-Token", token)
		}
		res, err := hc.Do(req)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		if out == nil {
			return res.StatusCode, nil
		}
		return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	var in struct {
		Auth struct {
			Token string `json:"client_token"`
		} `json:"auth"`
	}
	if _, err := call("POST", "auth/userpass/login/admin", "", map[string]string{"password": strings.TrimSpace(string(pw))}, &in); err != nil {
		return nil, err
	}
	if in.Auth.Token == "" {
		return nil, errors.New("the password store did not let the admin service in")
	}
	defer call("POST", "auth/token/revoke-self", in.Auth.Token, nil, nil)
	out := []string{}
	var walk func(folder string, depth int) error
	walk = func(folder string, depth int) error {
		var l struct {
			Data struct {
				Keys []string `json:"keys"`
			} `json:"data"`
		}
		if _, err := call("LIST", "secret/metadata/"+folder, in.Auth.Token, nil, &l); err != nil {
			return err
		}
		for _, key := range l.Data.Keys {
			if !strings.HasSuffix(key, "/") {
				out = append(out, folder+key)
			} else if depth > 1 {
				if err := walk(folder+key, depth-1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk("", 4); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}
