package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// forgeDoor opens the review server (Forgejo) for a human. In an open
// installation this service signs in with the human's login there and hands the
// browser the session; anywhere else the server asks for it itself.
type forgeDoor struct {
	dir  string // the review server's folder
	open bool
}

func (d *forgeDoor) there() bool {
	_, err := os.Stat(filepath.Join(d.dir, "ui-password"))
	return err == nil
}

var forgePath = regexp.MustCompile(`^/([A-Za-z0-9._~%-]+(/[A-Za-z0-9._~%-]+)*/?)?$`)

func (d *forgeDoor) enter(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !d.there() {
		http.Error(w, "this installation has no review server", http.StatusNotFound)
		return
	}
	at := r.URL.Query().Get("at")
	if !forgePath.MatchString(at) || strings.Contains(at, "..") {
		at = "/"
	}
	to := "/git" + at
	if !d.open {
		http.Redirect(w, r, "/git/user/login?redirect_to="+url.QueryEscape(to), http.StatusSeeOther)
		return
	}
	for _, c := range d.session() {
		w.Header().Add("Set-Cookie", c)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (d *forgeDoor) session() []string {
	read := func(f string) string {
		b, _ := os.ReadFile(filepath.Join(d.dir, f))
		return strings.TrimSpace(string(b))
	}
	hc := &http.Client{Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(d.dir, "run", "forgejo.sock"))
		}}}
	res, err := hc.PostForm("http://forge/user/login", url.Values{"user_name": {read("ui-user")}, "password": {read("ui-password")}, "remember": {"on"}})
	if err != nil {
		logEvent("forge_login_failed", "error", err.Error())
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		logEvent("forge_login_failed", "status", res.Status)
		return nil
	}
	return res.Header.Values("Set-Cookie")
}
