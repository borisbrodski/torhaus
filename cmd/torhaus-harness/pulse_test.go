package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheRoomHearsWhatTheAgentDoes(t *testing.T) {
	h := &harness{}
	t0 := time.Now()
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	p := pulse{start: t0, said: t0}
	for _, c := range []struct {
		now, step int
		words     string
		want      string
	}{
		{3, 3, "", ""}, // nothing to say yet
		{6, 6, "The seed never ran.\nLet me look:", "…6 min: The seed never ran. Let me look"},
		{9, 9, "The seed never ran.\nLet me look:", ""}, // the same words once
		{12, 12, "Now play 4:", "…12 min: Now play 4"},
		{27, 27, "Now play 4:", "still working (27 min)"}, // steps without words
		// Regression, 2026-12-29 on t1: 45 minutes of "still working" while the
		// agent hung. It is said once, and again after half an hour.
		{36, 27, "Now play 4:", ""},
		{39, 27, "Now play 4:", "No step for 12 minutes"},
		{42, 27, "Now play 4:", ""},
		{69, 27, "Now play 4:", "No step for 42 minutes"},
		{72, 71, "It goes on:", "…1 h 12 min: It goes on"},
		{84, 72, "It goes on:", "No step for 12 minutes"}, // a new stop is news
	} {
		got := p.line(h, at(c.now), at(c.step), c.words)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("minute %d: %q, not %q", c.now, got, c.want)
		}
	}
	if got := shortWords(strings.Repeat("word ", 200)); len([]rune(got)) > 310 {
		t.Errorf("%d characters", len([]rune(got)))
	}
}

func TestTheWordsComeFromHermesRecord(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	h := &harness{home: t.TempDir()}
	if got := h.lastWords(time.Unix(0, 0)); got != "" {
		t.Errorf("without a record: %q", got)
	}
	os.MkdirAll(filepath.Join(h.home, ".hermes"), 0o755)
	mk := `import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute("create table messages(id integer primary key, role text, content text, tool_calls text, timestamp real)")
for r in [("assistant","old words",'[{}]',50),("assistant","Let me look:",'[{}]',101),("tool","output",None,102),("assistant","",'[{}]',103),("user","a task",None,104),("assistant","The report.",None,105)]: c.execute("insert into messages(role,content,tool_calls,timestamp) values(?,?,?,?)",r)
c.commit()`
	if out, err := exec.Command("python3", "-c", mk, filepath.Join(h.home, ".hermes", "state.db")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := h.lastWords(time.Unix(100, 0)); got != "Let me look:" {
		t.Errorf("%q", got)
	}
	// Regression, 2026-12-30 on t1: Hermes' summary of a compaction is an
	// assistant message with a call, and its first lines came into the room.
	sum := `import sqlite3,sys
c=sqlite3.connect(sys.argv[1])
c.execute("insert into messages(role,content,tool_calls,timestamp) values('assistant','[PRIOR CONTEXT — for reference only; not a new message]\n\n[CONTEXT COMPACTION — REFERENCE ONLY] Earlier turns','[{}]',103)")
c.commit()`
	if out, err := exec.Command("python3", "-c", sum, filepath.Join(h.home, ".hermes", "state.db")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := h.lastWords(time.Unix(100, 0)); got != "Let me look:" {
		t.Errorf("the summary of a compaction: %q", got)
	}
	if got := h.lastWords(time.Unix(102, 0)); got != "" {
		t.Errorf("words of before, or the report: %q", got)
	}
}
