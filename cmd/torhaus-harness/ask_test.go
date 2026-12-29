package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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
				// "$q|text" is an answer to $q, anything else a line without a question.
				content := map[string]string{"msgtype": "m.text", "body": timeline[0]}
				if id, text, ok := strings.Cut(timeline[0], "|"); ok {
					content["body"], content["org.torhaus.answer_to"] = text, id
				}
				events = append(events, map[string]any{"type": "m.room.message", "sender": peer, "content": content})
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
	out, code, posted := askAgainst(t, []string{"…still working (1m30s).", "$q|Rust, says the page."}, "which language?")
	if code != 0 || !strings.Contains(out, "Rust, says the page.") || strings.Contains(out, "still working") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if posted != 1 {
		t.Fatalf("posted %d times", posted)
	}
}

// Seen 2026-12-20: the question about a cello was answered with the list of
// hotels the other agent had still been working on, and asked again nine times.
func TestAskTakesOnlyTheAnswerToItsOwnQuestion(t *testing.T) {
	out, code, posted := askAgainst(t, []string{"I have finished and prepare the answer.", "$old|Three hotels.", "$q|A cello needs its own seat."}, "a cello?")
	if code != 0 || posted != 1 || !strings.Contains(out, "its own seat") || strings.Contains(out, "hotels") || strings.Contains(out, "prepare") {
		t.Fatalf("exit %d, posted %d:\n%s", code, posted, out)
	}
}

func TestAskPrintsALongAnswerToItsEnd(t *testing.T) {
	out, code, _ := askAgainst(t, []string{"$q|" + strings.Repeat("a", 3000), "$q|the end"}, "long?")
	if code != 0 || !strings.Contains(out, "aaa") || !strings.Contains(out, "the end") {
		t.Fatalf("exit %d, %d characters", code, len(out))
	}
}

func TestAskCanListenWithoutAskingAgain(t *testing.T) {
	out, code, posted := askAgainst(t, []string{"$q|Here it is."}, "--wait")
	if code != 0 || !strings.Contains(out, "Here it is.") || posted != 0 {
		t.Fatalf("exit %d, posted %d:\n%s", code, posted, out)
	}
}

// The firewall counts the questions and refuses; the command only passes on
// its words. And "--help" is not a question: it was once sent as one.
func TestTheAskCommandPassesOnTheFirewallsRefusal(t *testing.T) {
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/send/") {
			sent.Add(1)
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]string{"errcode": "M_LIMIT_EXCEEDED", "error": "Not sent. Used up (1)."})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"next_batch": "s"})
	}))
	defer srv.Close()
	h := &harness{home: t.TempDir(), st: state{Token: "t", RoomID: "!o:t", PeerRoomID: "!p:t", Peers: []string{"@r:t"}}}
	if err := h.writeHarnessConfig(strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		arg, want string
		sent      int64
	}{{"--help", "usage", 0}, {"Which hotels?", "Not sent. Used up (1).", 1}} {
		cmd := exec.Command("python3", filepath.Join(h.home, "bin", "torhaus-ask"), c.arg)
		cmd.Env = append(os.Environ(), "HOME="+h.home)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), c.want) || sent.Load() != c.sent {
			t.Fatalf("%s: %v, sent %d: %s", c.arg, err, sent.Load(), out)
		}
	}
}

// Seen 2026-12-20: an agent posted its finished report with the command for
// progress lines, seventy-five times, and never ended its work.
func TestTheSayCommandTakesShortLinesOnceAndNoReports(t *testing.T) {
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/send/") {
			sent.Add(1)
		}
		json.NewEncoder(w).Encode(map[string]string{"event_id": "$e", "state": "delivered"})
	}))
	defer srv.Close()
	h := &harness{home: t.TempDir(), st: state{Token: "t", RoomID: "!o:t"}}
	if err := h.writeHarnessConfig(strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.home, ".torhaus"), 0o755); err != nil {
		t.Fatal(err)
	}
	say := func(text string, env ...string) string {
		cmd := exec.Command("python3", filepath.Join(h.home, "bin", "torhaus-say"), text)
		cmd.Env = append(append(os.Environ(), "HOME="+h.home), env...)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	for i, c := range []struct {
		text, env, want string
		sent            int64
	}{
		{"Ich frage die Recherche.", "TORHAUS_ROOM=!o:t", "posted", 1},
		{"Ich frage die Recherche.", "TORHAUS_ROOM=!o:t", "already in the room", 1},
		{strings.Repeat("Reisezettel ", 60), "TORHAUS_ROOM=!o:t", "your last message", 1},
		{"Ich frage die Recherche.", "TORHAUS_ROOM=", "posted", 2},
		// Seen 2026-12-20: thirteen lines that announced an answer, and a model
		// that lost the answer over them. Three lines a task, then the result.
		{"Die Antwort ist da.", "TORHAUS_ROOM=!o:t", "posted", 3},
		{"Ich schreibe den Bericht.", "TORHAUS_ROOM=!o:t", "posted", 4},
		{"Gleich fertig.", "TORHAUS_ROOM=!o:t", "write the complete result now", 4},
	} {
		if out := say(c.text, c.env); !strings.Contains(out, c.want) || sent.Load() != c.sent {
			t.Fatalf("%d: sent %d: %s", i, sent.Load(), out)
		}
	}
	// 2026-12-29: a task of hours was silent after its third line. Ten minutes
	// later the next one goes through, and then it is quiet again.
	old := time.Now().Add(-11 * time.Minute)
	if err := os.Chtimes(filepath.Join(h.home, ".torhaus", "said"), old, old); err != nil {
		t.Fatal(err)
	}
	if out := say("Spiel 4 ist fertig.", "TORHAUS_ROOM=!o:t"); !strings.Contains(out, "posted") || sent.Load() != 5 {
		t.Errorf("sent %d: %s", sent.Load(), out)
	}
	if out := say("Spiel 5 beginnt.", "TORHAUS_ROOM=!o:t"); !strings.Contains(out, "less than ten minutes") || sent.Load() != 5 {
		t.Errorf("sent %d: %s", sent.Load(), out)
	}
}
