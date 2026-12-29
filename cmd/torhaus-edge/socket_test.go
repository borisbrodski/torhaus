package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func behind(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "e")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "path=%s host=%s user=%q origin=%s proto=%s", r.URL.RequestURI(), r.Host, r.Header.Values("X-Webauth-User"), r.Header.Get("X-Torhaus-Origin"), r.Header.Get("X-Forwarded-Proto"))
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return sock
}

func ask(t *testing.T, routes routeList, path string) string {
	t.Helper()
	r := httptest.NewRequest("GET", "https://spark:18443"+path, nil)
	r.Header.Set("X-Webauth-User", "mallory")
	r.Header.Set("X-Torhaus-Origin", "internal")
	w := httptest.NewRecorder()
	door(routes, http.DefaultTransport, nil).ServeHTTP(w, r)
	return fmt.Sprint(w.Code, " ", w.Body.String())
}

func TestARouteToASocketLosesItsPrefixAndKeepsTheHost(t *testing.T) {
	var rs routeList
	if err := rs.Set("/git=unix:" + behind(t)); err != nil {
		t.Fatal(err)
	}
	if got := ask(t, rs, "/git/a%2Fb/c?x=1"); got != `200 path=/a%2Fb/c?x=1 host=spark:18443 user=[] origin=outside proto=https` {
		t.Error(got)
	}
	if got := ask(t, rs, "/git"); got != `200 path=/ host=spark:18443 user=[] origin=outside proto=https` {
		t.Error(got)
	}
	if got := ask(t, rs, "/gitolite/x"); got[:3] != "404" {
		t.Error("a path that only begins like a route is not that route: ", got)
	}
}

func TestPlainHTTPToTheInsideIsStillRefused(t *testing.T) {
	var rs routeList
	for _, bad := range []string{"/x=http://127.0.0.1:1", "/x=unix:relative/path"} {
		if rs.Set(bad) == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}

// Markdown that an agent wrote may name a picture outside: the browser of the
// human who reads it must not fetch it.
func TestPagesBehindASocketLoadNothingFromOutside(t *testing.T) {
	var rs routeList
	if err := rs.Set("/git=unix:" + behind(t)); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	door(rs, http.DefaultTransport, nil).ServeHTTP(w, httptest.NewRequest("GET", "https://spark:18443/git/x", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "img-src 'self' data:") || strings.Contains(csp, "http") || strings.Contains(csp, "*") {
		t.Errorf("policy: %q", csp)
	}
}
