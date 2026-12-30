package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fetchFrom(t *testing.T, f *fetcher, target string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	f.handle(w, httptest.NewRequest("GET", "/fetch?url="+url.QueryEscape(target), nil))
	b, _ := io.ReadAll(w.Result().Body)
	return w.Code, string(b)
}

func patientFetcher(t *testing.T, h http.HandlerFunc, ttl time.Duration) (*fetcher, string) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &fetcher{allow: []string{u.Hostname()}, hc: srv.Client(), anyIP: true, anyPort: true, rec: &recorder{},
		pause: 10 * time.Millisecond, kept: pages{ttl: ttl}}, srv.URL
}

func TestASiteThatAsksToWaitIsAskedAgain(t *testing.T) {
	n := 0
	f, base := patientFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		if n++; n < 3 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		io.WriteString(w, "the page")
	}, 0)
	if code, body := fetchFrom(t, f, base+"/a"); code != 200 || body != "the page" || n != 3 {
		t.Fatalf("%d %q after %d requests", code, body, n)
	}
}

func TestASiteThatKeepsRefusingIsReportedAsItIs(t *testing.T) {
	n := 0
	f, base := patientFetcher(t, func(w http.ResponseWriter, r *http.Request) { n++; w.WriteHeader(429) }, time.Hour)
	if code, _ := fetchFrom(t, f, base+"/a"); code != 429 || n != 4 {
		t.Fatalf("%d after %d requests", code, n)
	}
}

func TestAPageIsKeptForAWhileAndAnErrorIsNot(t *testing.T) {
	n := 0
	f, base := patientFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		if strings.HasSuffix(r.URL.Path, "missing") {
			w.WriteHeader(404)
		}
		io.WriteString(w, "x")
	}, time.Hour)
	fetchFrom(t, f, base+"/a")
	fetchFrom(t, f, base+"/a")
	if n != 1 {
		t.Fatalf("a kept page was asked for %d times", n)
	}
	fetchFrom(t, f, base+"/missing")
	if code, _ := fetchFrom(t, f, base+"/missing"); code != 404 || n != 3 {
		t.Fatalf("%d, %d requests", code, n)
	}
	// The list still decides: a page that is kept is not handed out for a site
	// that is no longer on it.
	f.allow = []string{"elsewhere.example"}
	if code, _ := fetchFrom(t, f, base+"/a"); code != 403 {
		t.Fatalf("got %d for a site that is not listed", code)
	}
}

// Seen 2026-12-30: Wikipedia's search was too busy and said so with status
// 200. That answer was kept, and for hours the agent was told that no article
// matches its words.
func TestABusySearchIsAskedAgainAndNeverKept(t *testing.T) {
	const busy = `{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy. Please try again later."}}`
	n, quietAfter := 0, 2
	f, base := patientFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if n++; n <= quietAfter {
			io.WriteString(w, busy)
			return
		}
		io.WriteString(w, `{"query":{"search":[]}}`)
	}, time.Hour)
	if code, body := fetchFrom(t, f, base+"/w/api.php?a"); code != 200 || strings.Contains(body, "busy") || n != 3 {
		t.Fatalf("%d %q after %d requests", code, body, n)
	}
	n, quietAfter = 0, 100
	if _, body := fetchFrom(t, f, base+"/w/api.php?b"); !strings.Contains(body, "busy") || n != 4 {
		t.Fatalf("%q after %d requests: what the site said goes on as it is", body, n)
	}
	n, quietAfter = 0, 0
	if _, body := fetchFrom(t, f, base+"/w/api.php?b"); strings.Contains(body, "busy") {
		t.Fatal("the refusal was kept")
	}
}
