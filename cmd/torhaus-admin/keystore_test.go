package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBao answers a login on a Unix socket the way OpenBao does.
func fakeBao(t *testing.T) (string, *string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ks") // a socket's path must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.MkdirAll(filepath.Join(dir, "run"), 0o700)
	os.WriteFile(filepath.Join(dir, "ui-password"), []byte("secret-pw\n"), 0o600)
	l, err := net.Listen("unix", filepath.Join(dir, "run", "bao.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var seen string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = r.Method + " " + r.URL.Path + " wrap=" + r.Header.Get("X-Vault-Wrap-TTL") + " " + string(b)
		fmt.Fprint(w, `{"wrap_info":{"token":"s.once","ttl":60}}`)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return dir, &seen
}

func open(k *keystore) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	k.enter(rr, httptest.NewRequest("GET", "/admin/api/keystore/open", nil))
	return rr
}

func TestAnOpenInstallationEntersTheKeystoreWithOneClick(t *testing.T) {
	dir, seen := fakeBao(t)
	rr := open(&keystore{dir: dir, open: true})
	to := rr.Header().Get("Location")
	if rr.Code != http.StatusSeeOther || !strings.HasPrefix(to, "/ui/") || !strings.Contains(to, "wrapped_token=s.once") {
		t.Fatalf("%d %q", rr.Code, to)
	}
	if !strings.Contains(*seen, "/v1/auth/userpass/login/admin") || !strings.Contains(*seen, "wrap=60s") || !strings.Contains(*seen, "secret-pw") {
		t.Errorf("the login: %s", *seen)
	}
	if strings.Contains(to+rr.Body.String(), "secret-pw") {
		t.Error("the password is in the answer")
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer may be kept")
	}
}

func TestAnyOtherInstallationIsAskedForTheLogin(t *testing.T) {
	dir, seen := fakeBao(t)
	rr := open(&keystore{dir: dir})
	if to := rr.Header().Get("Location"); rr.Code != http.StatusSeeOther || to != "/ui/" {
		t.Errorf("%d %q", rr.Code, to)
	}
	if *seen != "" {
		t.Errorf("a login was made: %s", *seen)
	}
}

func TestWithoutAKeystoreThereIsNothingToOpen(t *testing.T) {
	if rr := open(&keystore{dir: t.TempDir(), open: true}); rr.Code != http.StatusNotFound {
		t.Errorf("%d", rr.Code)
	}
}
