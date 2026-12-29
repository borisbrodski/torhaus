package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A limit for every call the agent makes to its tools. Hermes limits commands,
// and several calls at once, but not a single call to anything else: on
// 2026-12-29 the question how a background process was doing hung for 45
// minutes. The harness sees Hermes from outside, so its limit holds whatever
// hangs in there: it ends the call and lets the conversation go on.

const (
	defaultCallLimit = 30 * time.Minute
	ownLimitGrace    = 5 * time.Minute // for a call that brought a timeout of its own
	mostEndedCalls   = 5               // in one task; after that a human should look
)

// call is a tool call without an answer.
type call struct {
	Session string  `json:"session"`
	Name    string  `json:"name"`
	Args    string  `json:"args"`
	At      float64 `json:"at"`
}

func (c *call) began() time.Time { return time.UnixMilli(int64(c.At * 1000)) }

// limit is how long this call may take. What the agent asked for counts; the
// two commands that wait for a human or for the other agent end by themselves.
func (c *call) limit(most time.Duration) time.Duration {
	if strings.Contains(c.Args, "torhaus-ask") || strings.Contains(c.Args, "torhaus-say") {
		return 0
	}
	var a struct {
		Timeout float64 `json:"timeout"`
	}
	if json.Unmarshal([]byte(c.Args), &a) == nil && a.Timeout > 0 {
		return time.Duration(a.Timeout*float64(time.Second)) + ownLimitGrace
	}
	return most
}

// what names the call for a human and for the agent: "process poll", or
// "terminal: npm test".
func (c *call) what() string {
	var a map[string]any
	_ = json.Unmarshal([]byte(c.Args), &a)
	if s, ok := a["command"].(string); ok {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > 120 {
			s = string(r[:120]) + " …"
		}
		return c.Name + ": " + s
	}
	if s, ok := a["action"].(string); ok {
		return c.Name + " " + s
	}
	return c.Name
}

// openCallPy reads the newest step from Hermes' own record, read only, and
// prints the first of its calls that has no answer yet.
const openCallPy = `import json, sqlite3, sys
c = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True, timeout=2)
r = c.execute("select id, session_id, tool_calls, timestamp from messages where timestamp > ? and role in ('assistant','user') order by id desc limit 1", (float(sys.argv[2]),)).fetchone()
out = None
if r and r[2]:
    done = {x[0] for x in c.execute("select tool_call_id from messages where role='tool' and id > ? and session_id = ?", (r[0], r[1]))}
    for t in json.loads(r[2]) or []:
        if t.get("id") not in done and t.get("call_id") not in done:
            f = t.get("function") or {}
            a = f.get("arguments")
            out = {"session": r[1], "name": f.get("name", ""), "args": a if isinstance(a, str) else json.dumps(a), "at": r[3]}
            break
print(json.dumps(out))
`

func (h *harness) openCall(since time.Time) *call {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "python3", "-I", "-c", openCallPy, filepath.Join(h.home, ".hermes", "state.db"), fmt.Sprint(since.Unix())).Output()
	var c *call
	if err != nil || json.Unmarshal(out, &c) != nil || c == nil || c.Session == "" || sessionID("session_id: "+c.Session) != c.Session {
		return nil
	}
	return c
}

// hung returns the call that has taken too long, or nil. quiet is since when
// nothing has happened and nobody was waited for.
func (h *harness) hung(start, quiet, now time.Time) *call {
	if h.callLimit <= 0 || now.Sub(quiet) < min64(h.callLimit, ownLimitGrace) {
		return nil
	}
	c := h.openCall(start)
	if c == nil {
		return nil // it waits for the model, and Hermes has limits for that
	}
	if b := c.began(); b.After(quiet) {
		quiet = b
	}
	if l := c.limit(h.callLimit); l == 0 || now.Sub(quiet) < l {
		return nil
	}
	return c
}

func min64(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// endedCall is what the agent reads in place of the answer. It is told what
// was done to it, and by whom.
func endedCall(c *call, took time.Duration) string {
	return fmt.Sprintf("[Torhaus] Your last call (%s) gave no answer for %d minutes, so Torhaus ended it, with the command it ran. "+
		"Everything before it is as you left it. What you started in the background may still run: look with ps. "+
		"Do not make the same call again. For a background command, read its log file; for a long one, start it detached with a log, "+
		"or give the call a timeout. Then go on with your task.", c.what(), int(took.Minutes()))
}

// endProcess ends Hermes and what it started for the hung call: its
// descendants that are not older than that call. Older ones, a database or a
// server the agent works with, stay.
func endProcess(cmd *exec.Cmd, done <-chan error, since time.Time) {
	young := startedSince(cmd.Process.Pid, since)
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	for _, pid := range young {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func startedSince(root int, since time.Time) []int {
	boot := bootTime()
	kids := map[int][]int{}
	began := map[int]time.Time{}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		pid, _ := strconv.Atoi(filepath.Base(d))
		b, err := os.ReadFile(filepath.Join(d, "stat"))
		if err != nil {
			continue
		}
		s := string(b)
		f := strings.Fields(s[strings.LastIndex(s, ")")+1:]) // the name may hold spaces
		if len(f) < 20 {
			continue
		}
		parent, _ := strconv.Atoi(f[1])
		ticks, _ := strconv.ParseInt(f[19], 10, 64)
		kids[parent] = append(kids[parent], pid)
		began[pid] = boot.Add(time.Duration(ticks) * 10 * time.Millisecond)
	}
	var out []int
	var walk func(int)
	walk = func(p int) {
		for _, k := range kids[p] {
			if !began[k].Before(since.Add(-time.Second)) {
				out = append(out, k)
			}
			walk(k)
		}
	}
	walk(root)
	return out
}

func bootTime() time.Time {
	b, _ := os.ReadFile("/proc/stat")
	for _, l := range strings.Split(string(b), "\n") {
		if s, ok := strings.CutPrefix(l, "btime "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}

// limitLine tells the agent about the limit before it meets it.
func (h *harness) limitLine() string {
	if h.callLimit <= 0 {
		return "- a call to a tool has no time limit here. Give a command that may hang a timeout."
	}
	return fmt.Sprintf("- a call to a tool may take %d minutes; then it is ended and you go on without its answer. A command that needs longer gets a timeout from you, or runs detached.", int(h.callLimit.Minutes()))
}
