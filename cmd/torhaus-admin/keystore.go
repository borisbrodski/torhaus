package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// keystore opens the password store's own page. In an open installation one
// click is enough: this service signs in with the human's login and hands the
// browser a ticket that works once and for a minute. Anywhere else the page
// asks for the login itself. Either way it is the login that stores secrets
// and cannot read one back.
type keystore struct {
	dir  string
	open bool
}

func (k *keystore) there() bool {
	_, err := os.Stat(filepath.Join(k.dir, "ui-password"))
	return err == nil
}

func (k *keystore) enter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !k.there() {
		http.Error(w, "this installation has no password store (keystore.enabled in the settings)", http.StatusNotFound)
		return
	}
	to := "/ui/"
	if k.open {
		if ticket := k.ticket(); ticket != "" {
			to = "/ui/vault/auth?with=token&wrapped_token=" + url.QueryEscape(ticket)
		}
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (k *keystore) ticket() string {
	pw, err := os.ReadFile(filepath.Join(k.dir, "ui-password"))
	if err != nil {
		return ""
	}
	hc := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(k.dir, "run", "bao.sock"))
		}}}
	body, _ := json.Marshal(map[string]string{"password": strings.TrimSpace(string(pw))})
	req, _ := http.NewRequest("POST", "http://keystore/v1/auth/userpass/login/admin", bytes.NewReader(body))
	req.Header.Set("X-Vault-Wrap-TTL", "60s")
	res, err := hc.Do(req)
	if err != nil {
		logEvent("keystore_open_failed", "error", err.Error())
		return ""
	}
	defer res.Body.Close()
	var a struct {
		Wrap struct {
			Token string `json:"token"`
		} `json:"wrap_info"`
	}
	if json.NewDecoder(res.Body).Decode(&a) != nil || a.Wrap.Token == "" {
		logEvent("keystore_open_failed", "error", "no ticket in the answer", "status", res.Status)
	}
	return a.Wrap.Token
}
