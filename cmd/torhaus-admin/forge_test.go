package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func fakeForge(t *testing.T) *forgeDoor {
	t.Helper()
	dir, err := os.MkdirTemp("", "fd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.MkdirAll(filepath.Join(dir, "run"), 0o700)
	os.WriteFile(filepath.Join(dir, "ui-user"), []byte("boris\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "ui-password"), []byte("secret-pw\n"), 0o600)
	l, err := net.Listen("unix", filepath.Join(dir, "run", "forgejo.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/login" || r.FormValue("user_name") != "boris" || r.FormValue("password") != "secret-pw" {
			w.WriteHeader(200) // Forgejo shows the form again
			return
		}
		w.Header().Add("Set-Cookie", "session=abc; Path=/git; HttpOnly; Secure")
		w.Header().Add("Set-Cookie", "persistent=def; Path=/git; HttpOnly; Secure")
		http.Redirect(w, r, "/git/", http.StatusSeeOther)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return &forgeDoor{dir: dir, open: true}
}

func through(d *forgeDoor, query string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	d.enter(rr, httptest.NewRequest("GET", "/admin/api/reviews/open"+query, nil))
	return rr
}

func TestAnOpenInstallationEntersTheReviewSignedIn(t *testing.T) {
	d := fakeForge(t)
	rr := through(d, "?at=/torhaus/proj/pulls/1")
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/git/torhaus/proj/pulls/1" || len(rr.Header().Values("Set-Cookie")) != 2 {
		t.Fatalf("%d %v", rr.Code, rr.Header())
	}
	d.open = false
	rr = through(d, "?at=/torhaus/proj/pulls/1")
	if len(rr.Header().Values("Set-Cookie")) != 0 || rr.Header().Get("Location") != "/git/user/login?redirect_to=%2Fgit%2Ftorhaus%2Fproj%2Fpulls%2F1" {
		t.Errorf("a login was given away: %v", rr.Header())
	}
}

func TestTheReviewDoorLeadsNowhereElse(t *testing.T) {
	d := fakeForge(t)
	for _, bad := range []string{"//evil.example/x", "https://evil.example", "/..//x", "/a\\b", "/%0d%0aX: y"} {
		if to := through(d, "?at="+url.QueryEscape(bad)).Header().Get("Location"); to != "/git/" {
			t.Errorf("%s leads to %q", bad, to)
		}
	}
	if rr := through(&forgeDoor{dir: t.TempDir(), open: true}, ""); rr.Code != http.StatusNotFound {
		t.Errorf("without a review server: %d", rr.Code)
	}
}
