package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The research agent's way out. It holds no private data, so what it asks
// for is not the secret; what it could reach is. It reaches listed sites over
// HTTPS, reads, and nothing else -- above all nothing on this machine or this
// network, which is where the model, the admin view and the homeserver are.

func TestOnlyListedSitesAndTheirSubdomains(t *testing.T) {
	f := &fetcher{allow: []string{"wikipedia.org", "docs.python.org"}}
	for host, want := range map[string]bool{
		"wikipedia.org":             true,
		"en.wikipedia.org":          true,
		"docs.python.org":           true,
		"python.org":                false, // the list names the docs, not the site
		"evilwikipedia.org":         false,
		"wikipedia.org.attacker.io": false,
		"WIKIPEDIA.ORG":             true,
		"":                          false,
	} {
		if got := f.listed(host); got != want {
			t.Errorf("listed(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestAddressesOnThisMachineAndThisNetworkAreNotPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"127.0.0.1": false, "::1": false, "10.1.2.3": false, "192.168.178.119": false, "172.16.0.9": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "fe80::1": false, "fd00::1": false,
		"::ffff:127.0.0.1": false, "224.0.0.1": false,
		"93.184.216.34": true, "2606:2800:220:1:248:1893:25c8:1946": true,
	} {
		if got := public(net.ParseIP(ip)); got != want {
			t.Errorf("public(%s) = %v, want %v", ip, got, want)
		}
	}
}

func site(t *testing.T, h http.HandlerFunc) (*httptest.Server, string) {
	srv := httptest.NewTLSServer(h)
	u, _ := url.Parse(srv.URL)
	return srv, u.Host
}

func ask(f *fetcher, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.handle(w, httptest.NewRequest("GET", "/fetch?url="+url.QueryEscape(target), nil))
	return w
}

func TestAListedPageIsFetched(t *testing.T) {
	srv, host := site(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("the request carried something of the caller's")
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<h1>hello</h1>"))
	})
	defer srv.Close()
	f := &fetcher{allow: []string{strings.Split(host, ":")[0]}, hc: srv.Client(), anyIP: true, anyPort: true}
	w := ask(f, "https://"+host+"/page")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hello") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestWhatIsRefused(t *testing.T) {
	srv, host := site(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) })
	defer srv.Close()
	name := strings.Split(host, ":")[0]
	f := &fetcher{allow: []string{name, "wikipedia.org"}, hc: srv.Client(), anyPort: true}
	for what, target := range map[string]string{
		"plain http":                    "http://en.wikipedia.org/",
		"a site not on the list":        "https://example.net/",
		"another scheme":                "file:///etc/passwd",
		"a name with a login":           "https://user:pw@en.wikipedia.org/",
		"not a URL":                     "wikipedia",
		"a listed name on this machine": "https://" + host + "/", // 127.0.0.1: listed, and still refused
	} {
		if w := ask(f, target); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	f.anyPort = false
	f.anyIP = true
	if w := ask(f, "https://"+host+"/"); w.Code != http.StatusForbidden {
		t.Errorf("a port other than 443: %d", w.Code)
	}
}

func TestARedirectToAnUnlistedSiteIsNotFollowed(t *testing.T) {
	srv, host := site(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.net/elsewhere", http.StatusFound)
	})
	defer srv.Close()
	f := &fetcher{allow: []string{strings.Split(host, ":")[0]}, hc: srv.Client(), anyIP: true, anyPort: true}
	if w := ask(f, "https://"+host+"/"); w.Code != http.StatusForbidden {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestAPageLargerThanTheLimitIsCut(t *testing.T) {
	srv, host := site(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", 5000)))
	})
	defer srv.Close()
	f := &fetcher{allow: []string{strings.Split(host, ":")[0]}, hc: srv.Client(), anyIP: true, anyPort: true, maxBytes: 1000}
	w := ask(f, "https://"+host+"/")
	if w.Code != 200 || w.Body.Len() != 1000 || w.Header().Get("X-Torhaus-Truncated") != "true" {
		t.Fatalf("%d, %d bytes, truncated=%q", w.Code, w.Body.Len(), w.Header().Get("X-Torhaus-Truncated"))
	}
}

func TestOnlyGetAndOnlyTheOneCall(t *testing.T) {
	f := &fetcher{allow: []string{"wikipedia.org"}}
	w := httptest.NewRecorder()
	f.handle(w, httptest.NewRequest("POST", "/fetch?url=https://en.wikipedia.org/", strings.NewReader("data")))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
	w = httptest.NewRecorder()
	f.handle(w, httptest.NewRequest("GET", "/anything-else", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("another path: %d", w.Code)
	}
}
