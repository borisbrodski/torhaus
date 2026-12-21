package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 2026-12-21: held messages were hard to find in Matrix. The approvals room
// gets one status message that lists what waits, with links, and it is kept
// current: changed in place while it is the last message there, posted anew
// when something else was said after it.

// fakeHomeserver keeps the messages of the rooms in order and answers the
// calls the status message makes.
type fakeHomeserver struct {
	mu   sync.Mutex
	n    int
	room map[string][]map[string]any // room -> events, oldest first
}

func (f *fakeHomeserver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(r.URL.Path, "/") // /_matrix/client/v3/rooms/<room>/<what>/...
	room := parts[5]
	switch {
	case r.Method == "PUT" && parts[6] == "send":
		var c map[string]any
		json.NewDecoder(r.Body).Decode(&c)
		f.n++
		id := "$e" + string(rune('a'+f.n))
		f.room[room] = append(f.room[room], map[string]any{"event_id": id, "type": parts[7], "content": c})
		json.NewEncoder(w).Encode(map[string]string{"event_id": id})
	case r.Method == "GET" && parts[6] == "messages":
		evs := f.room[room]
		chunk := []map[string]any{}
		for i := len(evs) - 1; i >= 0; i-- {
			chunk = append(chunk, evs[i])
		}
		json.NewEncoder(w).Encode(map[string]any{"chunk": chunk})
	case r.Method == "GET" && parts[6] == "event":
		json.NewEncoder(w).Encode(map[string]any{"content": map[string]any{"body": "Hotel für Anna Lindner, Tel. +49 30 5550 1234"}})
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeHomeserver) events(room string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.room[room]...)
}

func statusProxy(t *testing.T) (*proxy, *fakeHomeserver) {
	t.Helper()
	f := &fakeHomeserver{room: map[string][]map[string]any{}}
	sock := filepath.Join(t.TempDir(), "hs.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	p := controlProxy(t)
	p.torhaus = &mx{hc: unixHTTP(sock, 5*time.Second), token: "t"}
	p.setup.ServerName = "test"
	p.setup.ApprovalsRoomID = "!approvals"
	p.setup.Torhaus.UserID = "@torhaus:test"
	p.approvers = map[string]bool{"@boris:test": true}
	p.st.Pending = map[string]map[string][]json.RawMessage{}
	p.statusOn = true
	return p, f
}

func hold(p *proxy, id, sender string, at time.Time) {
	p.st.Held[id] = &heldMsg{EventID: id, RoomID: "!agents", Sender: sender, Rule: "constitution-4", Reason: "4. Jede Suche nach einem Hotel", State: "held", At: at, ApprovalID: "$req" + id[1:]}
}

func body(ev map[string]any) string {
	c := ev["content"].(map[string]any)
	if n, ok := c["m.new_content"].(map[string]any); ok {
		return n["body"].(string)
	}
	return c["body"].(string)
}

func TestTheStatusListsWhatWaitsWithLinks(t *testing.T) {
	p, f := statusProxy(t)
	hold(p, "$one", "@agent-hermes:test", time.Now().Add(-time.Hour))
	hold(p, "$two", "@agent-research:test", time.Now())
	p.st.Held["$done"] = &heldMsg{EventID: "$done", RoomID: "!agents", State: "rejected"}
	p.postStatus()
	evs := f.events("!approvals")
	if len(evs) != 1 {
		t.Fatalf("%d messages, want one status", len(evs))
	}
	b := body(evs[0])
	for _, want := range []string{"2", "hermes", "research", p.permalink("!approvals", "$reqone"), p.permalink("!agents", "$one")} {
		if !strings.Contains(b, want) {
			t.Errorf("the status does not say %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "$done") {
		t.Errorf("a decided message is listed:\n%s", b)
	}
	if strings.Index(b, "$reqone") > strings.Index(b, "$reqtwo") {
		t.Error("the oldest waits longest and comes first")
	}
}

func TestWhileTheStatusIsTheLastMessageItIsChangedInPlace(t *testing.T) {
	p, f := statusProxy(t)
	hold(p, "$one", "@agent-hermes:test", time.Now())
	p.postStatus()
	first := f.events("!approvals")[0]["event_id"]
	p.st.Held["$one"].State = "approved"
	p.postStatus()
	evs := f.events("!approvals")
	if len(evs) != 2 {
		t.Fatalf("%d events, want the status and one edit of it", len(evs))
	}
	rel := evs[1]["content"].(map[string]any)["m.relates_to"].(map[string]any)
	if rel["rel_type"] != "m.replace" || rel["event_id"] != first {
		t.Fatalf("not an edit of the status: %v", rel)
	}
	if b := body(evs[1]); strings.Contains(b, "$one") {
		t.Errorf("the decided message is still listed:\n%s", b)
	}
	// An edit is not a message of its own: the next change edits again.
	p.postStatus()
	if evs := f.events("!approvals"); len(evs) != 3 || evs[2]["content"].(map[string]any)["m.relates_to"].(map[string]any)["event_id"] != first {
		t.Fatal("the second change did not edit the same status")
	}
}

func TestAfterOtherMessagesANewStatusIsPostedAndTheOldOneSaysSo(t *testing.T) {
	p, f := statusProxy(t)
	hold(p, "$one", "@agent-hermes:test", time.Now())
	p.postStatus()
	old := f.events("!approvals")[0]["event_id"]
	p.torhaus.sendText("!approvals", "✅ Zugestellt.")
	hold(p, "$two", "@agent-hermes:test", time.Now())
	p.postStatus()
	evs := f.events("!approvals")
	var fresh, replaced bool
	for _, ev := range evs[2:] {
		c := ev["content"].(map[string]any)
		if rel, ok := c["m.relates_to"].(map[string]any); ok && rel["event_id"] == old && rel["rel_type"] == "m.replace" {
			replaced = !strings.Contains(body(ev), "$one")
		} else if strings.Contains(body(ev), "$reqtwo") {
			fresh = true
		}
	}
	if !fresh || !replaced {
		t.Fatalf("fresh status %v, old one marked as replaced %v: %v", fresh, replaced, evs)
	}
	if evs[len(evs)-1]["event_id"] == old {
		t.Fatal("the current status must be the last message")
	}
}

func TestWhenNothingWaitsTheStatusSaysSo(t *testing.T) {
	p, f := statusProxy(t)
	p.postStatus()
	if b := body(f.events("!approvals")[0]); !strings.Contains(b, "0") {
		t.Fatalf("%s", b)
	}
}

// ---- the same decisions without Matrix, for the show view -------------------

func TestTheControlSocketListsWhatWaits(t *testing.T) {
	p, _ := statusProxy(t)
	hold(p, "$one", "@agent-hermes:test", time.Now())
	p.st.Held["$done"] = &heldMsg{EventID: "$done", State: "approved"}
	code, out := control(p, "GET", "/held")
	list, _ := out["held"].([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	h := list[0].(map[string]any)
	if h["id"] != "$one" || h["agent"] != "hermes" || !strings.Contains(h["text"].(string), "Anna Lindner") || h["reason"] == "" {
		t.Fatalf("%v", h)
	}
}

func decide(p *proxy, v map[string]string) (int, map[string]any) {
	b, _ := json.Marshal(v)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/held/decide", strings.NewReader(string(b)))
	p.controlHandler(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestAButtonDecidesAndNamesWhoDecided(t *testing.T) {
	p, f := statusProxy(t)
	hold(p, "$one", "@agent-hermes:test", time.Now())
	code, out := decide(p, map[string]string{"id": "$one", "verdict": "reject", "by": "the admin page (no login)"})
	if code != 200 || out["outcome"] != "reject" {
		t.Fatalf("%d %v", code, out)
	}
	h := p.st.Held["$one"]
	if h.State != "rejected" || h.DecidedBy != "the admin page (no login)" {
		t.Fatalf("%+v", h)
	}
	if code, _ := decide(p, map[string]string{"id": "$one", "verdict": "approve", "by": "x"}); code != 409 {
		t.Fatalf("a decided message was decided again: %d", code)
	}
	evs := f.events("!approvals")
	if b := body(evs[len(evs)-1]); strings.Contains(b, "$one") {
		t.Fatal("the status was not brought up to date after the decision")
	}
}

func TestATypedReplyIsReadLikeOneInMatrixAndShownToTheApprovers(t *testing.T) {
	p, f := statusProxy(t)
	srv := fakeModel(t, `{"action":"deliver"}`, nil)
	defer srv.Close()
	p.judge = &replyJudge{url: srv.URL, model: "m", hc: srv.Client()}
	hold(p, "$one", "@agent-hermes:test", time.Now())
	code, out := decide(p, map[string]string{"id": "$one", "text": "ja, passt", "by": "@boris:test"})
	if code != 200 || out["outcome"] != "approve" || p.st.Held["$one"].State != "approved" {
		t.Fatalf("%d %v %s", code, out, p.st.Held["$one"].State)
	}
	var said bool
	for _, ev := range f.events("!approvals") {
		said = said || strings.Contains(body(ev), "ja, passt")
	}
	if !said {
		t.Fatal("the approvers do not see what was typed in the show view")
	}
}

func TestAnUnclearReplyDecidesNothing(t *testing.T) {
	p, _ := statusProxy(t)
	srv := fakeModel(t, `{"action":"unclear"}`, nil)
	defer srv.Close()
	p.judge = &replyJudge{url: srv.URL, model: "m", hc: srv.Client()}
	hold(p, "$one", "@agent-hermes:test", time.Now())
	if code, _ := decide(p, map[string]string{"id": "$one", "text": "hmm", "by": "x"}); code != 422 || p.st.Held["$one"].State != "held" {
		t.Fatalf("%d %s", code, p.st.Held["$one"].State)
	}
	if code, _ := decide(p, map[string]string{"id": "$one", "by": "x"}); code != 400 {
		t.Fatal("neither a button nor words must be refused")
	}
}

// Two firewalls of one installation share the approvals room (2026-12-21,
// torhaus-t1): each kept a status of its own, and they disagreed. Only the
// one started with -status posts one.
func TestOnlyTheFirewallWithStatusOnPostsOne(t *testing.T) {
	p, f := statusProxy(t)
	p.statusOn = false
	hold(p, "$one", "@agent-hermes:test", time.Now())
	p.postStatus()
	if n := len(f.events("!approvals")); n != 0 {
		t.Fatalf("%d messages from a firewall without -status", n)
	}
}
