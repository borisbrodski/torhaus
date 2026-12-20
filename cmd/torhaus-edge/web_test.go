package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A test installation can hand out a Matrix client from its own door, so that
// a human with a browser and nothing else can talk to the agents. The door
// serves the client's files and tells it one thing: this door is your
// homeserver.
func client(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<title>client</title>"), 0o644)
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"default_server_config":{"m.homeserver":{"base_url":"https://matrix.org"}}}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "bundles"), 0o755)
	os.WriteFile(filepath.Join(dir, "bundles", "app.js"), []byte("app()"), 0o644)
	os.WriteFile(filepath.Join(filepath.Dir(dir), "outside.txt"), []byte("not yours"), 0o644)
	return webClient("/element", dir)
}

func get(h http.Handler, method, host, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://door"+path, nil)
	req.Host = host
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestTheDoorServesTheClientsFiles(t *testing.T) {
	h := client(t)
	if w := get(h, "GET", "door:18443", "/element/"); w.Code != 200 || !strings.Contains(w.Body.String(), "client") {
		t.Errorf("index: %d %q", w.Code, w.Body.String())
	}
	if w := get(h, "GET", "door:18443", "/element/bundles/app.js"); w.Code != 200 || w.Body.String() != "app()" {
		t.Errorf("a file: %d", w.Code)
	}
	if w := get(h, "GET", "door:18443", "/element"); w.Code != http.StatusMovedPermanently && w.Code != http.StatusFound {
		t.Errorf("without the slash it should lead to the page: %d", w.Code)
	}
	if w := get(h, "GET", "door:18443", "/element/../outside.txt"); w.Code == 200 && strings.Contains(w.Body.String(), "not yours") {
		t.Error("a file outside the client's directory was served")
	}
	if w := get(h, "POST", "door:18443", "/element/"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("the client is read, never written: %d", w.Code)
	}
	if w := get(h, "GET", "door:18443", "/element/"); w.Header().Get("X-Frame-Options") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", w.Header())
	}
}

func TestTheClientIsToldThatThisDoorIsItsHomeserver(t *testing.T) {
	h := client(t)
	for _, host := range []string{"192.168.178.119:18443", "spark.fritz.box:18443", "[fd00::1]:18443"} {
		w := get(h, "GET", host, "/element/config.json")
		var c struct {
			Server struct {
				HS struct {
					Base string `json:"base_url"`
				} `json:"m.homeserver"`
			} `json:"default_server_config"`
			NoCustom bool `json:"disable_custom_urls"`
			NoGuests bool `json:"disable_guests"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("%s: %d %q", host, w.Code, w.Body.String())
		}
		if c.Server.HS.Base != "https://"+host {
			t.Errorf("%s: the homeserver is the address the browser came by, got %q", host, c.Server.HS.Base)
		}
		if !c.NoCustom || !c.NoGuests {
			t.Errorf("%s: no other homeserver and no guests: %+v", host, c)
		}
	}
	// The file on disk is not what is served, and a made-up Host is not echoed.
	if w := get(h, "GET", "door:18443", "/element/config.json"); strings.Contains(w.Body.String(), "matrix.org") {
		t.Error("the packaged config was served")
	}
	if w := get(h, "GET", `evil"}/x`, "/element/config.json"); w.Code == 200 {
		t.Errorf("a Host that is not a host name was accepted: %q", w.Body.String())
	}
	// A per-host config would be asked for first; there is none.
	if w := get(h, "GET", "door:18443", "/element/config.door.json"); w.Code != 404 {
		t.Errorf("config.door.json: %d", w.Code)
	}
}
