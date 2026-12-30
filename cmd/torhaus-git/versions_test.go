package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// 2026-12-30: 85 small commits waited in one review, and nobody could make
// eight of them: a push that replaces waiting commits was refused like one
// that rewrites the upstream's history. What only waits here may be rewritten.

func threeFindings(w *world) {
	w.t.Helper()
	for _, n := range []string{"one", "two", "three"} {
		w.commit("vault/findings/"+n+".md", n+"\n", "Finding: "+n)
	}
	if out, err := w.push("candidate"); err != nil {
		w.t.Fatal(out)
	}
	w.g.step()
}

// combine puts everything that is not upstream into one commit, the way the
// briefing tells the agent to.
func (w *world) combine(msg string) {
	w.t.Helper()
	run(w.t, w.clone, "git", "fetch", "--quiet", "origin", "refs/upstream/candidate")
	run(w.t, w.clone, "git", "reset", "--quiet", "--soft", "FETCH_HEAD")
	run(w.t, w.clone, "git", "commit", "--quiet", "-m", msg)
}

func TestWaitingCommitsCanBeCombined(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	threeFindings(w)
	w.combine("Three findings")
	out, err := w.push("--force", "candidate")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "3 waiting commits are now 1") || !strings.Contains(out, "exactly the same") {
		t.Errorf("the agent is not told what became of it:\n%s", out)
	}
	p := w.newest()
	if len(p.Commits) != 1 || p.Version != 2 || p.Replaced != 3 || p.Changed == nil || *p.Changed != 0 {
		t.Fatalf("%+v", p)
	}
	if old, _ := w.g.pushes.get(1); old.Status != "superseded" {
		t.Errorf("the old version: %s", old.Status)
	}
	// Nothing is lost: the commits before are still readable for the agent.
	run(t, w.clone, "git", "fetch", "--quiet", "origin", keptRef(1))
	w.g.step()
	if q, err := w.g.decide(p.ID, true, "@boris:test", ""); err != nil || q.Status != "pushed" {
		t.Fatalf("%v %+v", err, q)
	}
	if !w.upstreamHas("candidate", "Three findings") || w.upstreamHas("candidate", "Finding: one") {
		t.Error("the upstream has the wrong commits")
	}
}

func TestARewriteThatChangesAFileIsSaidSo(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	threeFindings(w)
	w.combine("Three findings")
	w.commit("vault/findings/two.md", "something else\n", "x")
	w.combine("Three findings")
	out, err := w.push("--force", "candidate")
	if err != nil || !strings.Contains(out, "1 file differs") {
		t.Fatalf("%v\n%s", err, out)
	}
	if p := w.newest(); p.Changed == nil || *p.Changed != 1 {
		t.Fatalf("%+v", p)
	}
}

func TestWhatIsUpstreamIsNeverRewritten(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	threeFindings(w)
	run(t, w.clone, "git", "fetch", "--quiet", "origin", "refs/upstream/candidate")
	run(t, w.clone, "git", "checkout", "--quiet", "--orphan", "fresh")
	run(t, w.clone, "git", "commit", "--quiet", "-m", "history of my own")
	if out, err := w.push("--force", "fresh:candidate"); err == nil || !strings.Contains(out, "Only commits that wait for review may be replaced") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := w.push("--force", "fresh:refs/upstream/candidate"); err == nil {
		t.Errorf("the gateway's own record of the upstream was changed:\n%s", out)
	}
	if p := w.newest(); p.ID != 1 {
		t.Errorf("a refused push was recorded: %+v", p)
	}
}

func TestReplacingCanBeSwitchedOff(t *testing.T) {
	r := findingsRules()
	r.ReplaceWaiting = ptr(false)
	w := newWorld(t, r, nil)
	threeFindings(w)
	w.combine("Three findings")
	if out, err := w.push("--force", "candidate"); err == nil || !strings.Contains(out, "rewrites history") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestTheAgentCanTakeEverythingBack(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	threeFindings(w)
	run(t, w.clone, "git", "fetch", "--quiet", "origin", "refs/upstream/candidate")
	out, err := w.push("--force", "FETCH_HEAD:refs/heads/candidate")
	if err != nil || !strings.Contains(out, "taken back") {
		t.Fatalf("%v\n%s", err, out)
	}
	all := must(w.g.pushes.list())
	if len(all) != 1 || all[0].Status != "withdrawn" {
		t.Fatalf("%+v", all[0])
	}
	w.g.step()
	if len(w.told) != 0 {
		t.Errorf("the agent is told what it did itself: %q", w.told)
	}
}

func TestVersionsCountWhatTheAgentDid(t *testing.T) {
	w := newWorld(t, findingsRules(), nil)
	threeFindings(w)
	w.g.step()
	w.upstreamGets("core/engine.ts", "export const x = 3;\n")
	w.g.step()
	if p := w.newest(); p.ID != 2 || p.Version != 1 {
		t.Fatalf("a move by the gateway is a new version: %+v", p)
	}
	run(t, w.clone, "git", "fetch", "--quiet")
	run(t, w.clone, "git", "reset", "--quiet", "--hard", "origin/candidate")
	w.commit("vault/findings/four.md", "four\n", "Finding: four")
	if out, err := w.push("candidate"); err != nil {
		t.Fatal(out)
	}
	if p := w.newest(); p.Version != 2 || p.Added != 1 || p.Replaced != 0 {
		t.Fatalf("%+v", p)
	}
	w.g.step()
	w.g.decide(w.newest().ID, false, "@boris:test", "no")
	w.commit("vault/findings/five.md", "five\n", "Finding: five")
	w.push("candidate")
	if p := w.newest(); p.Version != 3 {
		t.Errorf("after a refusal the same review goes on: %+v", p)
	}
	w.g.step()
	w.g.decide(w.newest().ID, true, "@boris:test", "")
	w.commit("vault/findings/six.md", "six\n", "Finding: six")
	w.push("candidate")
	if p := w.newest(); p.Version != 1 {
		t.Errorf("a new review begins at 1: %+v", p)
	}
}

// Pushes from before there were versions get their numbers once.
func TestOldPushesGetTheirVersions(t *testing.T) {
	s := &store{dir: t.TempDir()}
	for i, st := range []string{"superseded", "pushed", "superseded", "superseded", "held"} {
		p := &push{ID: i + 1, Remote: "proj", Branch: "candidate", Status: st}
		if i == 3 {
			p.Moved = 3
		}
		s.put(p)
	}
	s.number()
	var got []string
	for _, p := range must(s.list()) {
		got = append([]string{fmt.Sprint(p.Version)}, got...)
	}
	if strings.Join(got, " ") != "1 2 1 1 2" {
		t.Errorf("%v", got)
	}
}

// 39 versions of one review looked like 39 reviews: a message for each, each
// with a number of its own. The room has one message about it, kept current.
func TestTheRoomHasOneMessageAboutAReview(t *testing.T) {
	r, hs := newRoom(t)
	g := &gateway{room: r, forge: &forge{owner: "torhaus"}, pushes: &store{dir: t.TempDir()}}
	three := []commit{{Subject: "c"}, {Subject: "b"}, {Subject: "a"}}
	say := func(p *push, again, loud bool) map[string]string {
		p.Remote, p.Branch = "proj", "candidate"
		g.tellHumans(shown(p, 4, again, loud))
		g.sendNews()
		return hs.sent[len(hs.sent)-1]
	}
	first := say(&push{ID: 8, Version: 1, Commits: three}, false, true)
	if first["msgtype"] != "m.text" || !strings.Contains(first["body"], "Review #4 waits for you: 3 commits") || strings.Contains(first["body"], "ush #8") {
		t.Errorf("%v", first)
	}
	second := say(&push{ID: 9, Version: 2, Added: 1, Commits: append([]commit{{Subject: "the new one"}}, three...)}, true, false)
	if !strings.HasPrefix(second["body"], "* Review #4 waits for you: 4 commits") || !strings.Contains(second["body"], "Version 2") || !strings.Contains(second["body"], "the new one") || strings.Contains(second["body"], "> b") {
		t.Errorf("not an edit that shows what is new: %v", second)
	}
	same := 0
	third := say(&push{ID: 10, Version: 3, Added: 1, Replaced: 4, Changed: &same, Commits: []commit{{Subject: "all in one"}}}, true, false)
	if !strings.Contains(third["body"], "4 waiting commits are now 1") || !strings.Contains(third["body"], "exactly the same") {
		t.Errorf("%v", third)
	}
	// Somebody waits for an answer: that is worth a sound, and a new message.
	if m := say(&push{ID: 11, Version: 4, Added: 1, Commits: three}, true, true); strings.HasPrefix(m["body"], "* ") || m["msgtype"] != "m.text" {
		t.Errorf("%v", m)
	}
	// After something else was said, an edit further up would not be seen.
	g.tellHumans(news{Text: "Another thing", Quiet: true})
	if m := say(&push{ID: 12, Version: 5, Added: 1, Commits: three}, true, false); strings.HasPrefix(m["body"], "* ") || m["msgtype"] != "m.notice" {
		t.Errorf("%v", m)
	}
}

func TestACombinedPushOnTheRealServer(t *testing.T) {
	f := realForge(t)
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = f
	room, hs := newRoom(t)
	w.g.room = room
	boris := human(t, f)
	threeFindings(w)
	w.g.step()
	w.combine("Three findings")
	if out, err := w.push("--force", "candidate"); err != nil {
		t.Fatal(out)
	}
	w.g.step()
	w.g.step()
	path := f.repo("proj") + "/pulls/1"
	var pr struct{ Title, Body, State string }
	if err := boris.call("GET", path, nil, &pr); err != nil {
		t.Fatal(err)
	}
	if pr.Title != "candidate: Three findings" || !strings.Contains(pr.Body, "**Version 2.**") || !strings.Contains(pr.Body, "3 waiting commits are now 1") {
		t.Errorf("%+v", pr)
	}
	var cs []struct{ SHA string }
	for i := 0; i < 40; i++ { // it notices the new state a moment after the push
		cs = nil
		boris.call("GET", path+"/commits", nil, &cs)
		if len(cs) == 1 {
			t.Logf("shown after %d ms", i*250)
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(cs) != 1 || w.newest().ReviewNo != 1 {
		t.Errorf("%d commits in review %d", len(cs), w.newest().ReviewNo)
	}
	// Taken back: the review is closed, and the humans hear why.
	run(t, w.clone, "git", "fetch", "--quiet", "origin", "refs/upstream/candidate")
	if out, err := w.push("--force", "FETCH_HEAD:refs/heads/candidate"); err != nil {
		t.Fatal(out)
	}
	for i := 0; i < 3; i++ {
		w.g.step()
		time.Sleep(50 * time.Millisecond)
	}
	boris.call("GET", path, nil, &pr)
	if pr.State != "closed" || !strings.Contains(hs.last(), "took everything back") {
		t.Errorf("%s, %q", pr.State, hs.last())
	}
	n := len(hs.sent)
	w.g.step()
	if len(hs.sent) != n {
		t.Error("it is said again and again")
	}
}
