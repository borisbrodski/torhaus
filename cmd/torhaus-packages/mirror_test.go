package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"torhaus/internal/holds"
)

// now is the clock of every test: 27 December 2026, noon.
var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func days(n int) string { return now.Add(-time.Duration(n) * 24 * time.Hour).Format(time.RFC3339) }

// upstream is a fake registry: an npm package "lodash-ish" with an old and a
// new version, a scoped package, and a Maven artifact of each age.
func upstream(t *testing.T, hits *int64) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	packument := func(name string) map[string]any {
		base := srv.URL + "/npm/" + name + "/-/"
		short := name[strings.LastIndex(name, "/")+1:]
		return map[string]any{
			"name":      name,
			"dist-tags": map[string]string{"latest": "1.1.0"},
			"time":      map[string]string{"created": days(400), "modified": days(3), "1.0.0": days(100), "1.1.0": days(3)},
			"versions": map[string]any{
				"1.0.0": map[string]any{"name": name, "version": "1.0.0", "dist": map[string]string{"tarball": base + short + "-1.0.0.tgz", "integrity": "sha512-old"}},
				"1.1.0": map[string]any{"name": name, "version": "1.1.0", "dist": map[string]string{"tarball": base + short + "-1.1.0.tgz", "integrity": "sha512-new"}},
			},
		}
	}
	mux.HandleFunc("/npm/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(hits, 1)
		p := strings.TrimPrefix(r.URL.EscapedPath(), "/npm/")
		switch {
		case p == "lodash-ish" || p == "@scope%2Fthing" || p == "@scope%2fthing":
			name := strings.ReplaceAll(strings.ReplaceAll(p, "%2F", "/"), "%2f", "/")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(packument(name))
		case strings.HasSuffix(p, ".tgz"):
			fmt.Fprint(w, "tarball:"+p)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/maven2/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(hits, 1)
		p := strings.TrimPrefix(r.URL.Path, "/maven2/")
		switch {
		case strings.Contains(p, "/2.0.0/"): // published three days ago
			w.Header().Set("Last-Modified", now.Add(-72*time.Hour).Format(http.TimeFormat))
		case strings.Contains(p, "/1.0.0/") || strings.HasSuffix(p, "maven-metadata.xml"):
			w.Header().Set("Last-Modified", now.Add(-200*24*time.Hour).Format(http.TimeFormat))
		default:
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodHead {
			fmt.Fprint(w, "maven:"+p)
		}
	})
	mux.HandleFunc("/distributions/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(hits, 1)
		w.Header().Set("Last-Modified", now.Add(-400*24*time.Hour).Format(http.TimeFormat))
		if r.Method != http.MethodHead {
			fmt.Fprint(w, "zip:"+r.URL.Path)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newTestMirror(t *testing.T) (*mirror, *httptest.Server, *int64) {
	t.Helper()
	var hits int64
	up := upstream(t, &hits)
	dir := t.TempDir()
	m := &mirror{
		cooldown:   14 * 24 * time.Hour,
		ask:        true,
		now:        func() time.Time { return now },
		npm:        up.URL + "/npm/",
		maven:      []string{up.URL + "/maven2/"},
		gradleDist: up.URL + "/distributions/",
		self:       "http://127.0.0.1:8083",
		cache:      filepath.Join(dir, "cache"),
		held:       filepath.Join(dir, "held"),
		allowFile:  filepath.Join(dir, "allowed.txt"),
		rec:        &recorder{path: filepath.Join(dir, "packages.jsonl")},
		hc:         up.Client(),
		maxBytes:   1 << 20,
	}
	return m, up, &hits
}

func get(t *testing.T, m *mirror, path string) (int, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rr.Result().Body)
	return rr.Code, string(b)
}

func TestPackumentHidesVersionsInTheCooldown(t *testing.T) {
	m, _, _ := newTestMirror(t)
	code, body := get(t, m, "/npm/lodash-ish")
	if code != 200 {
		t.Fatalf("code %d: %s", code, body)
	}
	var p struct {
		DistTags map[string]string         `json:"dist-tags"`
		Versions map[string]map[string]any `json:"versions"`
		Time     map[string]string         `json:"time"`
	}
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Versions["1.1.0"]; ok {
		t.Error("a version three days old is offered")
	}
	if _, ok := p.Time["1.1.0"]; ok {
		t.Error("the time of a hidden version is still listed")
	}
	if p.DistTags["latest"] != "1.0.0" {
		t.Errorf("latest = %q, want the newest version past the cooldown", p.DistTags["latest"])
	}
	tb := p.Versions["1.0.0"]["dist"].(map[string]any)["tarball"].(string)
	if tb != "http://127.0.0.1:8083/npm/lodash-ish/-/lodash-ish-1.0.0.tgz" {
		t.Errorf("tarball points to %s, want the mirror", tb)
	}
}

func TestScopedPackageWorksEscapedAndPlain(t *testing.T) {
	m, _, _ := newTestMirror(t)
	for _, path := range []string{"/npm/@scope%2fthing", "/npm/@scope/thing"} {
		code, body := get(t, m, path)
		if code != 200 || !strings.Contains(body, `"http://127.0.0.1:8083/npm/@scope/thing/-/thing-1.0.0.tgz"`) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	code, body := get(t, m, "/npm/@scope/thing/-/thing-1.0.0.tgz")
	if code != 200 || body != "tarball:@scope/thing/-/thing-1.0.0.tgz" {
		t.Errorf("scoped tarball: %d %q", code, body)
	}
}

func TestOldTarballIsServedAndCached(t *testing.T) {
	m, _, hits := newTestMirror(t)
	code, body := get(t, m, "/npm/lodash-ish/-/lodash-ish-1.0.0.tgz")
	if code != 200 || body != "tarball:lodash-ish/-/lodash-ish-1.0.0.tgz" {
		t.Fatalf("%d %q", code, body)
	}
	before := atomic.LoadInt64(hits)
	code, body = get(t, m, "/npm/lodash-ish/-/lodash-ish-1.0.0.tgz")
	if code != 200 || body != "tarball:lodash-ish/-/lodash-ish-1.0.0.tgz" {
		t.Fatalf("second time: %d %q", code, body)
	}
	if atomic.LoadInt64(hits) != before {
		t.Error("a cached tarball was fetched again")
	}
}

func TestNewTarballIsHeldUntilAllowed(t *testing.T) {
	m, _, _ := newTestMirror(t)
	code, body := get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	if code != http.StatusForbidden || !strings.Contains(body, "held") || !strings.Contains(body, "3 days") {
		t.Fatalf("new tarball: %d %q", code, body)
	}
	hs, err := holds.List(m.held)
	if err != nil || len(hs) != 1 {
		t.Fatalf("held list: %v %v", hs, err)
	}
	h := hs[0]
	if h.Ecosystem != "npm" || h.Name != "lodash-ish" || h.Version != "1.1.0" || h.AgeDays != 3 {
		t.Errorf("held record %+v", h)
	}
	// Asked again: still one record, counted twice.
	get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	hs, _ = holds.List(m.held)
	if len(hs) != 1 || hs[0].Asked != 2 {
		t.Errorf("after a second ask: %+v", hs)
	}

	// A human allows it: the tarball is served and the version is offered.
	if err := holds.Decide(m.allowFile, m.held, "allow", "npm", "lodash-ish", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	code, body = get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	if code != 200 {
		t.Fatalf("allowed tarball: %d %q", code, body)
	}
	_, pk := get(t, m, "/npm/lodash-ish")
	if !strings.Contains(pk, `"1.1.0"`) {
		t.Error("an allowed version is still hidden in the packument")
	}
	if hs, _ := holds.List(m.held); len(hs) != 0 {
		t.Errorf("allowed package still listed as held: %+v", hs)
	}
}

func TestRefusedPackageIsNotHeldAgain(t *testing.T) {
	m, _, _ := newTestMirror(t)
	get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	if err := holds.Decide(m.allowFile, m.held, "refuse", "npm", "lodash-ish", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	code, body := get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	if code != http.StatusForbidden || !strings.Contains(body, "refused") {
		t.Errorf("refused package: %d %q", code, body)
	}
	if hs, _ := holds.List(m.held); len(hs) != 0 {
		t.Errorf("a refused package is held again: %+v", hs)
	}
}

func TestMavenCooldownByLastModified(t *testing.T) {
	m, _, _ := newTestMirror(t)
	code, body := get(t, m, "/maven/org/example/lib/1.0.0/lib-1.0.0.jar")
	if code != 200 || body != "maven:org/example/lib/1.0.0/lib-1.0.0.jar" {
		t.Errorf("old jar: %d %q", code, body)
	}
	code, body = get(t, m, "/maven/org/example/lib/2.0.0/lib-2.0.0.jar")
	if code != http.StatusForbidden {
		t.Errorf("new jar: %d %q", code, body)
	}
	hs, _ := holds.List(m.held)
	if len(hs) != 1 || hs[0].Ecosystem != "maven" || hs[0].Name != "org.example:lib" || hs[0].Version != "2.0.0" {
		t.Errorf("held: %+v", hs)
	}
	code, _ = get(t, m, "/maven/org/example/lib/maven-metadata.xml")
	if code != 200 {
		t.Errorf("metadata: %d", code)
	}
	code, _ = get(t, m, "/maven/org/example/missing/3.0.0/missing-3.0.0.pom")
	if code != 404 {
		t.Errorf("missing artifact: %d, want 404 so that Gradle tries the next repository", code)
	}
}

func TestGradleDistribution(t *testing.T) {
	m, _, _ := newTestMirror(t)
	code, body := get(t, m, "/gradle-dist/gradle-8.10.2-bin.zip")
	if code != 200 || body != "zip:/distributions/gradle-8.10.2-bin.zip" {
		t.Errorf("%d %q", code, body)
	}
}

func TestOnlyKnownRoutesAndNoTraversal(t *testing.T) {
	m, _, _ := newTestMirror(t)
	for _, p := range []string{"/", "/admin", "/npm/../etc/passwd", "/maven/../../x", "/npm/-/npm/v1/security/advisories/bulk", "/gradle-dist/../x"} {
		if code, _ := get(t, m, p); code == 200 {
			t.Errorf("%s answered 200", p)
		}
	}
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, httptest.NewRequest("PUT", "/npm/lodash-ish", strings.NewReader("{}")))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT answered %d: the mirror is read only", rr.Code)
	}
}

func TestEveryAnswerIsRecorded(t *testing.T) {
	m, _, _ := newTestMirror(t)
	get(t, m, "/npm/lodash-ish/-/lodash-ish-1.0.0.tgz")
	get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	b, err := os.ReadFile(m.rec.path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"event":"package_served"`) || !strings.Contains(s, `"event":"package_held"`) {
		t.Errorf("record:\n%s", s)
	}
}

func TestDisabledEcosystemIsRefused(t *testing.T) {
	m, _, _ := newTestMirror(t)
	m.maven = nil
	if code, _ := get(t, m, "/maven/org/example/lib/1.0.0/lib-1.0.0.jar"); code != 404 {
		t.Errorf("maven switched off answered %d", code)
	}
}

// Regression, 2026-12-27 on t1: Maven Central answered 429 to Gradle's many
// parallel requests. The mirror asked each file twice (HEAD, then GET), passed
// a 429 on to the next repository, and called it "not found".
func TestBusyUpstreamIsWaitedForNotCalledMissing(t *testing.T) {
	var busy, heads int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			atomic.AddInt64(&heads, 1)
		}
		if atomic.AddInt64(&busy, 1) <= 2 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Last-Modified", now.Add(-400*24*time.Hour).Format(http.TimeFormat))
		fmt.Fprint(w, "jar")
	}))
	defer srv.Close()
	m, _, _ := newTestMirror(t)
	m.maven = []string{srv.URL + "/m2/"}
	m.hc = srv.Client()
	code, body := get(t, m, "/maven/org/example/lib/1.0.0/lib-1.0.0.jar")
	if code != 200 || body != "jar" {
		t.Fatalf("after two 429s: %d %q", code, body)
	}
	if heads != 0 {
		t.Errorf("%d HEAD requests; one GET is enough", heads)
	}
}

func TestUpstreamThatKeepsFailingIsNotAMissingFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	m, _, _ := newTestMirror(t)
	m.maven = []string{srv.URL + "/m2/"}
	m.hc = srv.Client()
	m.retryWait = time.Millisecond
	code, body := get(t, m, "/maven/org/example/lib/1.0.0/lib-1.0.0.jar")
	if code == 404 || code == 200 {
		t.Fatalf("a busy upstream became %d: %s", code, body)
	}
	if !strings.Contains(body, "429") {
		t.Errorf("the answer does not say why: %q", body)
	}
}

// Regression, 2026-12-27 on t1: Maven Central answers 429 to Go's default
// User-Agent, whatever the rate. The mirror names itself.
func TestTheMirrorNamesItself(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		w.Header().Set("Last-Modified", now.Add(-400*24*time.Hour).Format(http.TimeFormat))
		fmt.Fprint(w, "jar")
	}))
	defer srv.Close()
	m, _, _ := newTestMirror(t)
	m.maven = []string{srv.URL + "/m2/"}
	m.hc = named(srv.Client())
	get(t, m, "/maven/org/example/lib/1.0.0/lib-1.0.0.jar")
	if !strings.HasPrefix(ua, "torhaus-packages/") {
		t.Errorf("User-Agent %q", ua)
	}
}

// Regression, 2026-12-28 on t1: npm shows the body of a 403 only when it is
// JSON with an "error" field. The tester saw npm's generic "forbidden by your
// security policy" and not that the version was held by the cooldown.
func TestNpmIsToldWhyAPackageIsHeld(t *testing.T) {
	m, _, _ := newTestMirror(t)
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, httptest.NewRequest("GET", "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz", nil))
	var body struct{ Error string }
	if rr.Code != http.StatusForbidden || !strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %s", rr.Code, rr.Header().Get("Content-Type"))
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || !strings.Contains(body.Error, "cooldown") || !strings.Contains(body.Error, "3 days") {
		t.Fatalf("npm would show %q (%v)", body.Error, err)
	}
}
