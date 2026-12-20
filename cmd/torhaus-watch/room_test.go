package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// to sends every request to the test server, whatever host it names.
type to struct{ u *url.URL }

func (t to) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Scheme, r.URL.Host = t.u.Scheme, t.u.Host
	return http.DefaultTransport.RoundTrip(r)
}

// Seen 2026-12-20: the homeserver was installed again, and the watchman went on
// writing into a room of the old one. No human ever saw those lines.
func TestTheAdminRoomIsMadeAgainWhenTheHomeserverForgotIt(t *testing.T) {
	made, posted := 0, []string{}
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down:
			w.WriteHeader(502)
		case strings.HasSuffix(r.URL.Path, "/createRoom"):
			made++
			json.NewEncoder(w).Encode(map[string]string{"room_id": "!new:x"})
		case strings.Contains(r.URL.Path, "!new:x"):
			posted = append(posted, r.URL.Path)
			w.Write([]byte("{}"))
		default:
			w.WriteHeader(403) // what Synapse says about a room one is not in
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	d := t.TempDir()
	setup := filepath.Join(d, "setup.json")
	os.WriteFile(setup, []byte(`{"torhaus":{"token":"t"},"approvers":["@a:x"]}`), 0o600)
	s := &service{w: newWatch(), dir: d, setupFile: setup, matrix: &http.Client{Transport: to{u}}, room: "!old:x"}

	down = true
	s.tellRoom(event{Level: "info", Text: "while it is down"})
	if s.room != "!old:x" || made != 0 {
		t.Fatalf("a homeserver that is down is no reason to leave the room: room %s, made %d", s.room, made)
	}
	down = false
	s.tellRoom(event{Level: "info", Text: "one"})
	s.tellRoom(event{Level: "info", Text: "two"})
	if made != 1 || len(posted) != 2 || s.room != "!new:x" {
		t.Fatalf("made %d rooms, posted %d lines, room %s", made, len(posted), s.room)
	}
}
