package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// recordCall writes what Hermes writes when the model asks for a tool.
const recordCall = `import sqlite3,sys,time,json,os
os.makedirs(os.path.dirname(sys.argv[1]),exist_ok=True)
c=sqlite3.connect(sys.argv[1]); c.execute("create table if not exists messages(id integer primary key, session_id text, role text, content text, tool_call_id text, tool_calls text, timestamp real)")
add=lambda *r: c.execute("insert into messages(session_id,role,content,tool_call_id,tool_calls,timestamp) values(?,?,?,?,?,?)",r)
now=time.time()
calls=json.dumps([{"id":"c1","function":{"name":"read_file","arguments":"{}"}},{"id":"c2","function":{"name":sys.argv[2],"arguments":sys.argv[3]}}])
add("20261229_190000_abc123","assistant","Let me look:",None,calls,now); add("20261229_190000_abc123","tool","x","c1",None,now)
if len(sys.argv)>4: add("20261229_190000_abc123","tool","x","c2",None,now)
c.commit()`

// Regression, 2026-12-29 on t1: "process poll" never came back, and the agent
// stood still for 45 minutes. A command has a timeout; that call has none.
func TestACallThatHangsIsEndedAndTheTaskGoesOn(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	f := &fakeProxy{}
	dir := t.TempDir()
	h := harnessWith(t, f, `case "$*" in *--resume*) printf '%s\n' "$@" "$TASK" > `+dir+`/second; echo "The report."; echo "session_id: 20261229_190000_abc123" >&2; exit 0;; esac
python3 -c '`+recordCall+`' "$HERMES_HOME/state.db" process '{"action":"poll","session_id":"proc_1"}'
sleep 60 & echo $! > `+dir+`/child
wait`, 30*time.Second)
	h.callLimit = 1500 * time.Millisecond
	// Something the agent started before stays: here it is not even a child.
	other := exec.Command("sleep", "60")
	other.Start()
	defer other.Process.Kill()

	began := time.Now()
	h.run("@boris:t", "task")
	if time.Since(began) > 20*time.Second {
		t.Fatalf("it took %s", time.Since(began))
	}
	second, err := os.ReadFile(filepath.Join(dir, "second"))
	if err != nil {
		t.Fatalf("the conversation did not go on; said: %s", f.all())
	}
	for _, want := range []string{"20261229_190000_abc123", "[Torhaus] Your last call (process poll)", "Do not make the same call again"} {
		if !strings.Contains(string(second), want) {
			t.Errorf("the agent is not told %q:\n%s", want, second)
		}
	}
	if got := f.all(); !strings.Contains(got, "was ended (process poll)") || !strings.HasSuffix(got, "The report.") {
		t.Errorf("said: %s", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "child"))
	var pid int
	fmt.Sscan(string(b), &pid)
	time.Sleep(100 * time.Millisecond)
	if st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil && !strings.Contains(string(st), ") Z") {
		t.Errorf("what the call had started still runs: %s", st)
	}
	if other.Process.Signal(syscall.Signal(0)) != nil {
		t.Error("something else was ended too")
	}
}

func TestWhatIsNotEnded(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	for name, c := range map[string]struct {
		tool, args string
		answered   bool
		waiting    bool
	}{
		"a call with a timeout of its own": {tool: "terminal", args: `{"command":"npm test","timeout":1200}`},
		"a question to the other agent":    {tool: "terminal", args: `{"command":"torhaus-ask \"which version?\""}`},
		"a wait for a human":               {tool: "process", args: `{"action":"poll"}`, waiting: true},
		"a model that thinks":              {tool: "process", args: `{"action":"poll"}`, answered: true},
	} {
		f := &fakeProxy{}
		f.waiting.Store(c.waiting)
		extra := ""
		if c.answered {
			extra = " answered"
		}
		h := harnessWith(t, f, `python3 -c '`+recordCall+`' "$HERMES_HOME/state.db" `+c.tool+` '`+c.args+`'`+extra+`
sleep 1.5; echo "The report."`, 30*time.Second)
		h.callLimit = 300 * time.Millisecond
		h.run("@boris:t", "task")
		if got := f.all(); strings.Contains(got, "ended") || !strings.Contains(got, "The report.") {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTheLimitOfACall(t *testing.T) {
	for args, want := range map[string]time.Duration{
		`{"command":"x"}`:                 30 * time.Minute,
		`{"command":"x","timeout":60}`:    6 * time.Minute,
		`{"command":"x","timeout":7200}`:  125 * time.Minute,
		`{"command":"torhaus-say hello"}`: 0,
		`not json`:                        30 * time.Minute,
	} {
		if got := (&call{Name: "terminal", Args: args}).limit(30 * time.Minute); got != want {
			t.Errorf("%s: %s", args, got)
		}
	}
}

// A process left behind holds the output open. The report is there all the same.
func TestAProcessLeftBehindDoesNotHoldTheReport(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, `sleep 25 & echo "The report."`, 60*time.Second)
	began := time.Now()
	h.run("@boris:t", "task")
	if got := f.all(); got != "The report." || time.Since(began) > 20*time.Second {
		t.Errorf("after %s: %q", time.Since(began), got)
	}
}
