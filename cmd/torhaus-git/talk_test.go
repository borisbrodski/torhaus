package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

// homeserver stands in for Synapse: it takes rooms and messages.
type homeserver struct {
	mu    sync.Mutex
	made  []map[string]any
	joins int
	sent  []map[string]string
	gone  bool // the rooms it knew are gone
}

func newRoom(t *testing.T) (*reviewRoom, *homeserver) {
	t.Helper()
	hs := &homeserver{}
	dir, err := os.MkdirTemp("", "hs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hs.mu.Lock()
		defer hs.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		switch {
		case r.Header.Get("Authorization") != "Bearer tok":
			w.WriteHeader(401)
			return
		case strings.HasSuffix(r.URL.Path, "/createRoom"):
			var m map[string]any
			json.Unmarshal(b, &m)
			hs.made = append(hs.made, m)
			hs.gone = false
			fmt.Fprintf(w, `{"room_id":"!r%d:test"}`, len(hs.made))
			return
		case strings.Contains(r.URL.Path, "/join/"):
			hs.joins++
		case strings.Contains(r.URL.Path, "/send/"):
			if hs.gone {
				w.WriteHeader(403)
				return
			}
			var m map[string]string
			json.Unmarshal(b, &m)
			hs.sent = append(hs.sent, m)
			fmt.Fprintf(w, `{"event_id":"$%d"}`, len(hs.sent))
			return
		}
		fmt.Fprint(w, "{}")
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	setup := filepath.Join(dir, "setup.json")
	os.WriteFile(setup, []byte(`{"torhaus":{"token":"tok"},"approvers":["@boris:test"]}`), 0o600)
	return &reviewRoom{m: newMatrix(filepath.Join(dir, "s"), setup), file: filepath.Join(dir, "room.json"), base: "https://house:1"}, hs
}

func (h *homeserver) last() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.sent) == 0 {
		return ""
	}
	return h.sent[len(h.sent)-1]["body"]
}

func (w *world) ask(method, path, body string) (int, string) {
	req, _ := http.NewRequest(method, w.srv.URL+path, strings.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestTheConversationOnTheRealServer(t *testing.T) {
	f := realForge(t)
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = f
	w.g.conf.Review.Agent.Wait = ptr(0)
	room, hs := newRoom(t)
	w.g.room = room
	boris := human(t, f)
	w.commit("vault/findings/one.md", "first\nsecond\nthird\n", "Finding: <one>")
	if out, err := w.push("candidate"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w.g.step()
	w.g.step()
	if len(hs.made) != 1 || hs.joins != 1 {
		t.Fatalf("rooms %d, joins %d", len(hs.made), hs.joins)
	}
	if m := hs.sent[0]; m["msgtype"] != "m.text" || !strings.Contains(m["body"], "Review #1 waits for you: 1 commit") || !strings.Contains(m["body"], "https://house:1/admin/api/reviews/open?at=/torhaus/proj/pulls/1") ||
		!strings.Contains(m["formatted_body"], "Finding: &lt;one&gt;") {
		t.Errorf("news: %v", m)
	}

	// A word and a word at a line: both reach the agent, and the push stays held.
	pr, issue := f.repo("proj")+"/pulls/1", f.repo("proj")+"/issues/1"
	boris.call("POST", issue+"/comments", map[string]string{"body": "Why three lines?"}, nil)
	boris.call("POST", pr+"/reviews", map[string]any{"event": "COMMENT", "comments": []map[string]any{{"path": "vault/findings/one.md", "new_position": 2, "body": "What is this?"}}}, nil)
	w.g.step()
	if len(w.told) != 1 {
		t.Fatalf("told: %q", w.told)
	}
	for _, s := range []string{"🔁 ", "still held", "boris: Why three lines?", "vault/findings/one.md:2): What is this?", "torhaus-review reply 'proj#1'"} {
		if !strings.Contains(w.told[0], s) {
			t.Errorf("the message lacks %q:\n%s", s, w.told[0])
		}
	}
	if w.newest().Status != "held" {
		t.Error("a comment decided the push")
	}
	w.g.step()
	if len(w.told) != 1 {
		t.Errorf("told twice: %q", w.told[1:])
	}

	// The agent reads the review and answers at the line.
	if code, b := w.ask("GET", "/torhaus/reviews", ""); code != 200 || !strings.Contains(b, `"id":"proj#1"`) || !strings.Contains(b, `"status":"held"`) {
		t.Errorf("list: %d %s", code, b)
	}
	var shown struct{ Text string }
	_, b := w.ask("GET", "/torhaus/reviews/show?id=proj%231", "")
	json.Unmarshal([]byte(b), &shown)
	var line int64
	for _, l := range strings.Split(shown.Text, "\n") {
		if strings.Contains(l, "What is this?") {
			fmt.Sscanf(l[strings.Index(l, "[c")+2:], "%d", &line)
		}
	}
	if line == 0 {
		t.Fatalf("show: %s", shown.Text)
	}
	if code, b := w.ask("POST", "/torhaus/reviews/reply", fmt.Sprintf(`{"id":"proj#1","to":%d,"text":"A leftover. I drop it."}`, line)); code != 200 {
		t.Fatalf("reply: %d %s", code, b)
	}
	es, _ := f.events("proj", 1, time.Time{})
	last := es[len(es)-1]
	words, _ := f.said("proj", 1, last)
	if last.User.Login != agentAccount || len(words) != 1 || words[0].File != "vault/findings/one.md" || words[0].Line != 2 {
		t.Errorf("the reply: %+v %+v", last, words)
	}
	w.g.step()
	if !strings.Contains(hs.last(), "The agent wrote in review #1") || !strings.Contains(hs.last(), "A leftover.") {
		t.Errorf("the humans were told: %s", hs.last())
	}
	if len(w.told) != 1 {
		t.Errorf("the agent was told its own words: %q", w.told[1:])
	}

	// What it may not say, and where.
	for body, want := range map[string]int{
		`{"id":"proj#1","text":""}`:                                                        400,
		`{"id":"proj#9","text":"x"}`:                                                       404,
		`{"id":"../x#1","text":"x"}`:                                                       404,
		`{"id":"proj#1","to":99999,"text":"x"}`:                                            404,
		`{"id":"proj#1","text":"` + strings.Repeat("x", 4001) + `"}`:                       400,
		`{"id":"proj#1","text":"the token is ghp_` + strings.Repeat("aB3dE6gH9", 4) + `"}`: 403,
	} {
		if code, b := w.ask("POST", "/torhaus/reviews/reply", body); code != want {
			t.Errorf("%.60s: %d %s", body, code, b)
		}
	}

	// Request changes: the decision and the reason come in one message, and the
	// commits can still be fetched.
	boris.call("POST", pr+"/reviews", map[string]any{"event": "REQUEST_CHANGES", "body": "Shorter.", "commit_id": w.newest().Tip}, nil)
	w.g.step()
	if len(w.told) != 2 || !strings.Contains(w.told[1], "was refused by boris") || !strings.Contains(w.told[1], "boris: Shorter.") || strings.Contains(w.told[1], "Why three lines") {
		t.Fatalf("told: %q", w.told)
	}
	if !strings.Contains(w.told[1], "git fetch origin refs/pushes/1") {
		t.Errorf("the agent does not learn where its commits are: %s", w.told[1])
	}
	run(t, w.clone, "git", "fetch", "--quiet", "origin", "refs/pushes/1")
	if got := strings.TrimSpace(run(t, w.clone, "git", "rev-parse", "FETCH_HEAD")); got != w.newest().Tip {
		t.Errorf("fetched %s", got)
	}

	// A word after the decision is heard too.
	boris.call("POST", issue+"/comments", map[string]string{"body": "Take your time."}, nil)
	w.g.step()
	if len(w.told) != 3 || !strings.Contains(w.told[2], "Take your time.") {
		t.Errorf("told: %q", w.told[2:])
	}
	w.g.conf.Review.Agent.Reply = ptr(false)
	if code, _ := w.ask("POST", "/torhaus/reviews/reply", `{"id":"proj#1","text":"x"}`); code != 403 {
		t.Errorf("a reply that is switched off: %d", code)
	}
}

func TestTheAgentHearsItAfterAPause(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = &forge{owner: "torhaus"}
	put := func(th thread) {
		w.g.threads(func(ts map[string]*thread) { clear(ts); ts[th.id()] = &th })
	}
	word := comment{ID: 4, By: "boris", Text: "Shorter."}
	for _, c := range []struct {
		name   string
		notify string
		th     thread
		heard  bool
	}{
		{"just written", "", thread{Remote: "proj", No: 1, Last: time.Now(), Waiting: []comment{word}}, false},
		{"quiet for a while", "", thread{Remote: "proj", No: 1, Last: time.Now().Add(-6 * time.Minute), Waiting: []comment{word}}, true},
		{"decisions only", "decisions", thread{Remote: "proj", No: 1, Last: time.Now().Add(-6 * time.Minute), Waiting: []comment{word}}, false},
		{"decisions only, decided", "decisions", thread{Remote: "proj", No: 1, Last: time.Now().Add(-6 * time.Minute), Waiting: []comment{word}, Outcome: []string{"Push #1 was refused."}}, true},
		{"nothing to say", "", thread{Remote: "proj", No: 1}, false},
	} {
		w.told = nil
		w.g.conf.Review.Agent.Notify = c.notify
		put(c.th)
		w.g.deliver()
		if (len(w.told) == 1) != c.heard {
			t.Errorf("%s: %q", c.name, w.told)
		}
	}

	// A message that did not arrive is said again.
	w.g.conf.Review.Agent = agentConfig{Wait: ptr(0)}
	put(thread{Remote: "proj", No: 1, Waiting: []comment{word}})
	good := w.g.notify
	w.g.notify = func(string) error { return io.EOF }
	w.g.deliver()
	w.g.notify = good
	w.told = nil
	w.g.deliver()
	if len(w.told) != 1 {
		t.Error("a word was lost when the room did not answer")
	}
}

func TestTheReviewRoomIsReadOnlyAndComesBack(t *testing.T) {
	r, hs := newRoom(t)
	g := &gateway{room: r, forge: &forge{owner: "torhaus"}, pushes: &store{dir: t.TempDir()}}
	// A room that comes later begins with what waits already.
	g.pushes.put(&push{ID: 7, Remote: "proj", Branch: "candidate", Status: "held", ReviewNo: 2})
	g.sendNews()
	if !strings.Contains(hs.last(), "Review #2 waits for you") {
		t.Fatalf("the new room says %q", hs.last())
	}
	g.pushes.put(&push{ID: 7, Remote: "proj", Branch: "candidate", Status: "pushed", ReviewNo: 2})
	hs.sent = nil
	g.tellHumans(news{Text: "one"})
	g.sendNews()
	pl, _ := hs.made[0]["power_level_content_override"].(map[string]any)
	if pl["events_default"] != 50.0 || pl["users_default"] != 0.0 || pl["users"] != nil {
		t.Errorf("a human could write there: %v", pl)
	}
	// The same room after a restart.
	r.id = ""
	g.tellHumans(news{Text: "two", Quiet: true})
	g.sendNews()
	if len(hs.made) != 1 || len(hs.sent) != 2 || hs.sent[1]["msgtype"] != "m.notice" {
		t.Errorf("rooms %d, sent %v", len(hs.made), hs.sent)
	}
	// A homeserver that was set up again: a new room, and nothing is lost.
	hs.gone = true
	g.tellHumans(news{Text: "three"})
	g.sendNews()
	g.sendNews()
	if len(hs.made) != 2 || hs.last() != "three" {
		t.Errorf("rooms %d, last %q", len(hs.made), hs.last())
	}
}

func TestWithoutAReviewServerTheSandboxIsToldSo(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	if code, b := w.ask("GET", "/torhaus/reviews", ""); code != 404 || !strings.Contains(b, "no review server") {
		t.Errorf("%d %s", code, b)
	}
	if _, b := w.ask("GET", "/torhaus/remotes", ""); !strings.Contains(b, `"reviews":false`) {
		t.Error(b)
	}
}

// upstreamGets commits to the upstream the way somebody else does.
func (w *world) upstreamGets(path, text string) {
	w.t.Helper()
	other := filepath.Join(w.t.TempDir(), "other")
	run(w.t, filepath.Dir(other), "git", "clone", "--quiet", "--branch", "candidate", w.upstream, other)
	write(w.t, filepath.Join(other, path), text)
	run(w.t, other, "git", "add", "-A")
	run(w.t, other, "git", "commit", "--quiet", "-m", "Somebody else")
	run(w.t, other, "git", "push", "--quiet", "origin", "candidate")
	w.g.synced["proj"] = time.Time{}
}

// Regression, 2026-12-29 on t1: the branch moved while a push waited, and the
// review server then offered no merge and did not say why.
func TestAWaitingPushMovesWithTheBranch(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	w.commit("vault/findings/one.md", "one\n", "Finding: one\n\nWith a second paragraph.")
	w.commit("vault/findings/two.md", "two\n", "Finding: two")
	w.push("candidate")
	w.g.step()
	w.g.step()
	if len(must(w.g.pushes.list())) != 1 {
		t.Fatal("moved without a reason")
	}
	w.upstreamGets("core/engine.ts", "export const x = 3;\n")
	w.g.step()
	p := w.newest()
	if p.ID != 2 || p.Status != "held" || p.Moved != 1 || len(p.Commits) != 2 {
		t.Fatalf("%+v", p)
	}
	if old, _ := w.g.pushes.get(1); old.Status != "superseded" {
		t.Errorf("the old one: %s", old.Status)
	}
	dir := w.g.repoDir("proj")
	if out, _ := git(dir, "log", "-1", "--format=%an|%ae|%cn|%B", p.Tip+"^"); !strings.HasPrefix(out, "Tester|tester@example.org|Tester|Finding: one\n\nWith a second") {
		t.Errorf("the commit changed: %q", out)
	}
	if len(w.told) != 0 {
		t.Errorf("the agent was bothered: %q", w.told)
	}
	// The agent goes on from there without losing or repeating anything.
	run(t, w.clone, "git", "fetch", "--quiet")
	run(t, w.clone, "git", "rebase", "--quiet", "origin/candidate")
	w.commit("vault/findings/three.md", "three\n", "Finding: three")
	if out, err := w.push("candidate"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w.g.step()
	if p := w.newest(); p.ID != 3 || len(p.Commits) != 3 {
		t.Fatalf("%+v", p)
	}
	if q, err := w.g.decide(3, true, "@boris:test", ""); err != nil || q.Status != "pushed" {
		t.Fatalf("%+v %v", q, err)
	}
	if !w.upstreamHas("candidate", "Finding: three") || !w.upstreamHas("candidate", "Somebody else") {
		t.Error("upstream lacks something")
	}
}

func must[T any](v T, _ error) T { return v }

func TestAConflictGoesBackToTheAgentOnce(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	w.commit("vault/findings/README.md", "mine\n", "Finding: mine")
	w.push("candidate")
	w.g.step()
	w.upstreamGets("vault/findings/README.md", "theirs\n")
	w.g.step()
	w.g.step()
	if p := w.newest(); p.ID != 1 || p.Status != "held" || p.Stuck == "" {
		t.Fatalf("%+v", p)
	}
	if len(w.told) != 1 || !strings.Contains(w.told[0], "no longer fit") || !strings.Contains(w.told[0], "refs/pushes/1") {
		t.Errorf("told: %q", w.told)
	}
}

func TestAPushThatIsUpstreamAlreadyIsDone(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	w.commit("vault/findings/one.md", "one\n", "Finding: one")
	w.push("candidate")
	w.g.step()
	w.upstreamGets("vault/findings/one.md", "one\n")
	w.g.step()
	if p := w.newest(); p.ID != 1 || p.Status != "superseded" || !strings.Contains(p.Error, "upstream already") {
		t.Fatalf("%+v", p)
	}
}

func TestAMovedPushCanBeMergedOnTheRealServer(t *testing.T) {
	f := realForge(t)
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = f
	w.g.conf.Review.Agent.Wait = ptr(0)
	boris := human(t, f)
	w.commit("vault/findings/one.md", "one\n", "Finding: one")
	w.push("candidate")
	w.g.step()
	w.g.step()
	w.upstreamGets("core/engine.ts", "export const x = 3;\n")
	w.g.step()
	w.g.step()
	p := w.newest()
	if p.ID != 2 || p.ReviewNo != 1 {
		t.Fatalf("%+v", p)
	}
	if err := soon(func() error {
		err := boris.call("POST", f.repo("proj")+"/pulls/1/merge", map[string]string{"Do": "fast-forward-only"}, nil)
		if fe, ok := err.(*forgeError); ok && fe.code == 405 {
			fe.code = 404 // it still looks whether it can
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.g.step()
	if q := w.newest(); q.Status != "pushed" || !w.upstreamHas("candidate", "Finding: one") {
		t.Fatalf("%+v", q)
	}
}
