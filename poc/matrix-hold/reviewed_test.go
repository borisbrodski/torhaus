package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Decided 2026-12-30: a message that only its reviewers can read is not held.
// The human who would decide about it has it in front of them already, and
// nothing is delivered later that was not there before. As soon as anybody
// else can read the room, the check is back.

type member struct{ id, membership string }

func reviewedProxy(t *testing.T, members map[string][]member) (*proxy, *fakeHomeserver) {
	t.Helper()
	p, f := statusProxy(t)
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		if r.Method == "GET" && len(parts) > 6 && parts[6] == "members" {
			ms, ok := members[parts[5]]
			if !ok {
				w.WriteHeader(500)
				return
			}
			chunk := []map[string]any{}
			for _, m := range ms {
				chunk = append(chunk, map[string]any{"type": "m.room.member", "state_key": m.id, "content": map[string]any{"membership": m.membership}})
			}
			json.NewEncoder(w).Encode(map[string]any{"chunk": chunk})
			return
		}
		f.ServeHTTP(w, r)
	})
	sock := filepath.Join(t.TempDir(), "hs2.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	p.upstream = unixHTTP(sock, 5*time.Second)
	p.torhaus = &mx{hc: p.upstream, token: "t"}
	p.agentByToken = map[string]string{"th": "@agent-hermes:test", "tr": "@agent-research:test"}
	p.setup.Agents = map[string]Account{
		"hermes":   {UserID: "@agent-hermes:test", Token: "th", Rooms: []string{"!tasks", "!shared"}},
		"research": {UserID: "@agent-research:test", Token: "tr", Rooms: []string{"!shared"}},
	}
	return p, f
}

var justTheReviewer = []member{{"@boris:test", "join"}, {"@torhaus:test", "join"}, {"@agent-hermes:test", "join"}, {"@gone:test", "leave"}}

func say(p *proxy, room, text string) int {
	b, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": text})
	r := httptest.NewRequest("PUT", "/_matrix/client/v3/rooms/"+room+"/send/m.room.message/t1", strings.NewReader(string(b)))
	r.Header.Set("Authorization", "Bearer th")
	w := httptest.NewRecorder()
	p.agentHandler(w, r)
	return w.Code
}

const looksSecret = "The runner takes the password: from a variable"

func TestWhatOnlyItsReviewerReadsIsNotHeld(t *testing.T) {
	p, _ := reviewedProxy(t, map[string][]member{"!tasks": justTheReviewer})
	if code := say(p, "!tasks", looksSecret); code != 200 {
		t.Fatalf("send: %d", code)
	}
	if n := len(p.openHolds()); n != 0 {
		t.Fatalf("%d messages wait for the human who reads them anyway", n)
	}
}

func TestTheCheckStaysWhereAnybodyElseReads(t *testing.T) {
	with := func(m ...member) []member { return append(append([]member{}, justTheReviewer...), m...) }
	for name, c := range map[string]struct {
		room    string
		members map[string][]member
		always  bool
	}{
		"another agent":               {"!shared", map[string][]member{"!shared": justTheReviewer}, false},
		"a human who decides nothing": {"!tasks", map[string][]member{"!tasks": with(member{"@guest:test", "join"})}, false},
		"somebody who is invited":     {"!tasks", map[string][]member{"!tasks": with(member{"@guest:test", "invite"})}, false},
		"no reviewer at all":          {"!tasks", map[string][]member{"!tasks": {{"@torhaus:test", "join"}, {"@agent-hermes:test", "join"}}}, false},
		"the server does not say":     {"!tasks", map[string][]member{}, false},
		"the setting wants it":        {"!tasks", map[string][]member{"!tasks": justTheReviewer}, true},
	} {
		p, _ := reviewedProxy(t, c.members)
		p.checkHumanRooms = c.always
		if code := say(p, c.room, looksSecret); code != 200 {
			t.Fatalf("%s: send: %d", name, code)
		}
		if n := len(p.openHolds()); n != 1 {
			t.Errorf("%s: %d messages held, want 1", name, n)
		}
	}
}

func TestAnOldHoldThatOnlyTheReviewerReadsIsReleased(t *testing.T) {
	p, f := reviewedProxy(t, map[string][]member{"!tasks": justTheReviewer, "!shared": justTheReviewer})
	p.st.Held["$old"] = &heldMsg{EventID: "$old", RoomID: "!tasks", Sender: "@agent-hermes:test", Rule: "secret-pattern", State: "held", At: time.Now(), ApprovalID: "$req"}
	p.st.Held["$other"] = &heldMsg{EventID: "$other", RoomID: "!shared", Sender: "@agent-hermes:test", Rule: "secret-pattern", State: "held", At: time.Now(), ApprovalID: "$req2"}
	p.releaseReviewed()
	if s := p.st.Held["$old"].State; s != "approved" {
		t.Errorf("the old hold is %s", s)
	}
	if s := p.st.Held["$other"].State; s != "held" {
		t.Errorf("a message to the other agent is %s: that is still the human's decision", s)
	}
	if len(p.st.Pending["@agent-research:test"]) != 0 {
		t.Error("something was handed to another agent")
	}
	said := ""
	for _, ev := range f.events("!approvals") {
		if ev["type"] == "m.room.message" {
			said += body(ev) + "\n"
		}
	}
	if !strings.Contains(said, "no longer") {
		t.Errorf("the approvers are not told:\n%s", said)
	}
}

// 2026-12-30: an approval from a phone never arrived. The emoji had to be
// searched for in a picker. Now both are there, one tap away.
func TestTheRequestHasBothAnswersReadyToTap(t *testing.T) {
	p, f := reviewedProxy(t, nil)
	hold(p, "$one", "@agent-hermes:test", time.Now())
	p.announceHold("$one", "!shared", "@agent-hermes:test", "text", &rule{ID: "secret-pattern", Reason: "r"})
	var keys []string
	for _, ev := range f.events("!approvals") {
		if ev["type"] == "m.reaction" {
			rel := ev["content"].(map[string]any)["m.relates_to"].(map[string]any)
			if rel["event_id"] != p.st.Held["$one"].ApprovalID {
				t.Errorf("a reaction on %v, not on the request", rel["event_id"])
			}
			keys = append(keys, rel["key"].(string))
		}
	}
	if strings.Join(keys, " ") != "✅ ❌" {
		t.Errorf("ready to tap: %q", keys)
	}
	// Torhaus's own marks decide nothing.
	p.onReaction("!approvals", "@torhaus:test", p.st.Held["$one"].ApprovalID, "✅")
	if p.st.Held["$one"].State != "held" {
		t.Error("Torhaus approved a message by itself")
	}
}
