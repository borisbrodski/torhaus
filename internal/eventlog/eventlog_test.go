package eventlog

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func line(origin, msg string, min int) Entry {
	return Parse("torhaus-"+origin+".service", msg, noon.Add(time.Duration(min)*time.Minute))
}

func open(t *testing.T) *Log {
	t.Helper()
	l, err := Open(filepath.Join(t.TempDir(), "log", "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func fill(t *testing.T) *Log {
	l := open(t)
	err := l.Add([]Entry{
		line("git", `2026/12/29 13:10:13 {"event":"git_push_sent","id":"63","status":"pushed"}`, 0),
		line("gateway", `{"event":"loop_stopped","n":"12","caller":"harness","call":"terminal"}`, 1),
		line("watch", `{"at":"2026-12-29T06:40:31+01:00","level":"warn","what":"memory","text":"Less than 6% of the memory is available."}`, 2),
		line("keystore", `2026-12-29T11:51:40.213+0100 [WARN]  storage.raft: heartbeat timeout reached`, 3),
		line("harness-proxy", `{"event":"message_held","agent":"@agent-hermes:t","rule":"constitution-4","reason":"Müller & Söhne"}`, 4),
	}, "cursor-5")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func texts(t *testing.T, l *Log, q Query) []string {
	t.Helper()
	es, err := l.Find(q)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Origin+"/"+e.Event)
	}
	return out
}

func TestALineIsReadForWhatItSays(t *testing.T) {
	e := line("git", `2026/12/29 13:10:13 {"event":"git_push_sent","id":"63","status":"pushed"}`, 0)
	if e.Origin != "git" || e.Event != "git_push_sent" || e.Text != "id 63 · status pushed" || e.Level != "info" {
		t.Errorf("%+v", e)
	}
	if e := line("watch", `{"at":"x","level":"warn","what":"memory","text":"Low."}`, 0); e.Level != "warn" || e.Event != "memory" || e.Text != "Low." {
		t.Errorf("%+v", e)
	}
	if e := line("keystore", `2026-12-29T11:51:40.213+0100 [WARN]  storage.raft: heartbeat`, 0); e.Level != "warn" || e.Text != "storage.raft: heartbeat" {
		t.Errorf("%+v", e)
	}
	if e := line("gateway", `{"event":"model_call_failed","error":"no route"}`, 0); e.Level != "error" {
		t.Errorf("a failure is not marked: %+v", e)
	}
}

func TestNewestFirstAndFiltered(t *testing.T) {
	l := fill(t)
	if got := texts(t, l, Query{}); fmt.Sprint(got) != "[harness-proxy/message_held keystore/ watch/memory gateway/loop_stopped git/git_push_sent]" {
		t.Errorf("%v", got)
	}
	if got := texts(t, l, Query{Origins: []string{"git", "watch"}}); len(got) != 2 {
		t.Errorf("by origin: %v", got)
	}
	if got := texts(t, l, Query{From: noon.Add(time.Minute), To: noon.Add(2 * time.Minute)}); len(got) != 2 {
		t.Errorf("by time: %v", got)
	}
	if got := texts(t, l, Query{Levels: []string{"warn", "error"}}); len(got) != 4 {
		t.Errorf("by level: %v", got)
	}
}

func TestSearchFindsWordsAndTheirBeginnings(t *testing.T) {
	l := fill(t)
	for q, want := range map[string]int{
		"loop":             1, // the beginning of loop_stopped
		"stopped":          1, // its second word
		"63 pushed":        1, // both words, any place
		"muller":           1, // without the dots
		"constitution-4":   1,
		`"heartbeat time`:  1, // a quote is a letter, not an operator
		"pushed OR loop":   0, // no operators: all words must be there
		"memory git":       0,
		"nothing-like-it*": 0,
	} {
		if got := texts(t, l, Query{Text: q}); len(got) != want {
			t.Errorf("%q: %v, want %d", q, got, want)
		}
	}
}

func TestPagesDoNotOverlap(t *testing.T) {
	l := fill(t)
	first, _ := l.Find(Query{Limit: 2})
	second, _ := l.Find(Query{Limit: 2, Before: first[1].ID})
	if len(second) != 2 || second[0].ID >= first[1].ID {
		t.Errorf("%v %v", first, second)
	}
}

func TestItGoesOnWhereItStopped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	l, _ := Open(path)
	l.Add([]Entry{line("git", "a", 0)}, "here")
	l.Close()
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Cursor() != "here" {
		t.Errorf("cursor %q", l.Cursor())
	}
}

func TestOldEventsGoAndTheirWordsToo(t *testing.T) {
	l := fill(t)
	if err := l.Prune(noon.Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, l, Query{}); len(got) != 2 {
		t.Errorf("%v", got)
	}
	if got := texts(t, l, Query{Text: "loop"}); len(got) != 0 {
		t.Errorf("a pruned event is still found: %v", got)
	}
}

func TestTheAdminPagesOwnQuestionsAreNoEvents(t *testing.T) {
	for origin, msg := range map[string]string{
		"edge":         `{"event":"edge_request","method":"GET","path":"/admin/api/snapshot","to":"x"}`,
		"admin":        `{"event":"admin_client","cn":"edge-from-outside"}`,
		"demo-synapse": `2026-12-29 12:18:04,854 - synapse.http.site - 751 - WARNING - sentinel - forwarded request lacks an x-forwarded-proto header`,
		"git":          "",
	} {
		if !Noise(line(origin, msg, 0)) {
			t.Errorf("%s: %s is kept", origin, msg)
		}
	}
	if !Noise(line("edge", `2026/12/29 13:18:04 http: TLS handshake error from 192.0.2.1:40546: remote error: tls: unknown certificate`, 0)) {
		t.Error("a browser that does not trust the installation fills the log")
	}
	if Noise(line("edge", `{"event":"edge_refused","path":"/etc"}`, 0)) || Noise(line("edge", `{"event":"edge_request","method":"POST","path":"/admin/api/act"}`, 0)) {
		t.Error("something a human wants to see is thrown away")
	}
}

func TestANewLogDoesNotTellAboutAnEarlierInstallation(t *testing.T) {
	month := 30 * 24 * time.Hour
	if got := first(noon, month, noon.Add(-time.Hour)); got != time.Hour {
		t.Errorf("born an hour ago: %v", got)
	}
	if got := first(noon, month, noon.Add(-90*24*time.Hour)); got != month {
		t.Errorf("born long ago: %v", got)
	}
	if got := first(noon, month, time.Time{}); got != month {
		t.Errorf("not known: %v", got)
	}
}
