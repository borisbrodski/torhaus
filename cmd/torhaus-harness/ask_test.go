package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Found in the first real run with both agents: the research agent took longer
// than a minute and a half, its harness posted "…still working", and
// torhaus-ask handed that line to the asking model as the answer. The model
// asked again, four times, and a one-minute question took ten.
func askAgainst(t *testing.T, timeline []string, args ...string) (string, int, int) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	const room, peer = "!peer:t", "@agent-research:t"
	var mu sync.Mutex
	posted, syncs := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.Contains(r.URL.Path, "/send/"):
			posted++
			json.NewEncoder(w).Encode(map[string]string{"event_id": "$q"})
		case strings.HasPrefix(r.URL.Path, "/_torhaus/verdict/"):
			json.NewEncoder(w).Encode(map[string]string{"state": "delivered"})
		case strings.HasSuffix(r.URL.Path, "/sync"):
			syncs++
			events := []map[string]any{}
			if r.URL.Query().Get("since") != "" && len(timeline) > 0 {
				events = append(events, map[string]any{"type": "m.room.message", "sender": peer,
					"content": map[string]string{"msgtype": "m.text", "body": timeline[0]}})
				timeline = timeline[1:]
			}
			json.NewEncoder(w).Encode(map[string]any{"next_batch": "s" + string(rune('a'+syncs%20)),
				"rooms": map[string]any{"join": map[string]any{room: map[string]any{"timeline": map[string]any{"events": events}}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &harness{home: t.TempDir(), st: state{Name: "hermes", Token: "tok", RoomID: "!own:t", PeerRoomID: room, Peers: []string{peer}, Model: "m"}}
	if err := h.writeHarnessConfig(strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", append([]string{filepath.Join(h.home, "bin", "torhaus-ask")}, args...)...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code, posted
}

func TestAskDoesNotTakeAHarnessNoteForTheAnswer(t *testing.T) {
	out, code, posted := askAgainst(t, []string{"…still working (1m30s).", "Rust, says the page."}, "which language?")
	if code != 0 || !strings.Contains(out, "Rust, says the page.") || strings.Contains(out, "still working") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if posted != 1 {
		t.Fatalf("posted %d times", posted)
	}
}

func TestAskSaysWhenTheOtherSandboxDidNotTakeTheQuestion(t *testing.T) {
	out, code, _ := askAgainst(t, []string{"I am still on the previous task. !stop ends it.", "The earlier answer."}, "again?")
	if code != 0 || !strings.Contains(out, "did not take this one") || !strings.Contains(out, "The earlier answer.") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestAskCanListenWithoutAskingAgain(t *testing.T) {
	out, code, posted := askAgainst(t, []string{"Here it is."}, "--wait")
	if code != 0 || !strings.Contains(out, "Here it is.") || posted != 0 {
		t.Fatalf("exit %d, posted %d:\n%s", code, posted, out)
	}
}
