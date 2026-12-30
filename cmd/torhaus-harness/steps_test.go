package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Regression, 2026-12-29 on t1: after 400 steps the room got "(the run ended
// with: exit status 1)" and no report.
func TestATaskOutOfStepsStillReports(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	steps := `import sqlite3,sys,time,json,os
os.makedirs(os.path.dirname(sys.argv[1]),exist_ok=True)
c=sqlite3.connect(sys.argv[1]); c.execute("create table messages(id integer primary key, session_id text, role text, content text, tool_call_id text, tool_calls text, timestamp real)")
for i in range(int(sys.argv[2])):
    for copy in (0,1): c.execute("insert into messages(session_id,role,content,tool_calls,timestamp) values(?,?,?,?,?)",("s","assistant","",json.dumps([{"id":"c%d"%i}]),time.time()+1+copy))
c.commit()`
	for _, c := range []struct {
		steps  string
		report bool
	}{{"20", true}, {"12", false}} { // 12 steps, each written twice, are not 20
		f := &fakeProxy{}
		h := harnessWith(t, f, `case "$TASK" in *"used all its 20 steps"*) echo "The report: play 3 is done."; exit 0;; esac
python3 -c '`+steps+`' "$HERMES_HOME/state.db" `+c.steps+`
echo "(clarify timed out)"; exit 1`, 30*time.Second)
		h.maxTurns = 20
		h.run("@boris:t", "task")
		for i := 0; i < 100 && !strings.Contains(f.all(), "The report"); i++ {
			time.Sleep(30 * time.Millisecond)
			if !c.report && i > 20 {
				break
			}
		}
		got := f.all()
		if c.report && (!strings.Contains(got, "used all its 20 steps") || !strings.Contains(got, "The report: play 3") || strings.Contains(got, "clarify")) {
			t.Errorf("said: %s", got)
		}
		if !c.report && (strings.Contains(got, "The report") || !strings.Contains(got, "exit status 1")) {
			t.Errorf("a failure of another kind: %s", got)
		}
	}
}
