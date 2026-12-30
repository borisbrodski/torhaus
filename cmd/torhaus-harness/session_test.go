package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression, 2026-12-28 on t1: "hermes -z" builds its agent without a turn
// limit (always 90, whatever agent.max_turns says) and returns before it reads
// --continue, so every task started a new conversation. The tester was cut off
// after 4 minutes, and a push's result would have reached an agent that no
// longer knew what it had pushed. The harness runs "hermes chat" instead.
func TestHermesGetsTheTurnLimitAndKeepsTheConversation(t *testing.T) {
	f := &fakeProxy{}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	h := harnessWith(t, f, `printf '%s\n' "$@" >> `+argsFile+`; echo ---- >> `+argsFile+`
echo "the answer"
echo "session_id: 20261228_010000_abc123" >&2`, 5*time.Second)
	h.maxTurns = 400
	h.run("@boris:t", "first task")
	h.run("@boris:t", "second task")

	b, _ := os.ReadFile(argsFile)
	runs := strings.Split(strings.TrimSuffix(string(b), "----\n"), "----\n")
	if len(runs) != 2 {
		t.Fatalf("%d runs:\n%s", len(runs), b)
	}
	first, second := strings.Split(runs[0], "\n"), strings.Split(runs[1], "\n")
	for _, a := range []string{"chat", "-Q", "-q", "--yolo", "--max-turns", "400"} {
		if !contains(first, a) {
			t.Errorf("first run lacks %q: %q", a, first)
		}
	}
	for _, a := range []string{"-z", "--ignore-user-config", "--resume"} {
		if contains(first, a) {
			t.Errorf("first run has %q", a)
		}
	}
	if i := index(second, "--resume"); i < 0 || second[i+1] != "20261228_010000_abc123" {
		t.Errorf("the second run does not go on with the first one's conversation: %q", second)
	}
	if !strings.Contains(f.all(), "the answer") {
		t.Errorf("said: %s", f.all())
	}

	// !fresh: the next task starts a new conversation.
	h.session.Store(time.Now().UnixNano())
	_ = os.Remove(argsFile)
	h.run("@boris:t", "third task")
	b, _ = os.ReadFile(argsFile)
	if strings.Contains(string(b), "--resume") {
		t.Errorf("after !fresh the old conversation goes on:\n%s", b)
	}
}

// A conversation Hermes no longer has (its store was cleared) is not a failed
// task: the harness starts a new one.
func TestAConversationThatIsGoneStartsANewOne(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, `case "$*" in *--resume*) echo "Session not found: gone" >&2; exit 1;; esac
echo "fresh answer"; echo "session_id: 20261228_020000_def456" >&2`, 5*time.Second)
	h.maxTurns = 10
	h.rememberConversation("20261228_000000_old")
	h.run("@boris:t", "task")
	if got := f.all(); !strings.Contains(got, "fresh answer") || strings.Contains(got, "failed") {
		t.Fatalf("said: %s", got)
	}
	if h.conversation() != "20261228_020000_def456" {
		t.Errorf("kept %q", h.conversation())
	}
}

func contains(s []string, v string) bool { return index(s, v) >= 0 }

func index(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// Regression, 2026-12-28 on t1: "hermes chat -Q" printed one "⟳ compacting
// context…" line per compression on stdout; a stopped run posted 80 of them.
func TestHermesStatusLinesStayOutOfTheRoom(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, `printf '⟳ compacting context…\n  ⟳ compacting context…\nThe report.\n'`, 5*time.Second)
	h.maxTurns = 10
	h.run("@boris:t", "task")
	if got := f.all(); strings.Contains(got, "compacting") || !strings.Contains(got, "The report.") {
		t.Fatalf("said: %q", got)
	}
}

// Regression, 2026-12-31 on t1: the task was an argument of Hermes, so it stood
// in the process list. The task named the jar of an application, the agent ended
// that application with "kill $(pgrep -f <the jar>)", and that was Hermes too:
// "exit status 130", the report was lost. A task is no part of a command line.
func TestTheTaskIsNotInTheProcessList(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, `echo "line: $(tr '\0' ' ' < /proc/$$/cmdline)"; echo "task: $(echo "$TASK" | tail -1)"`, 5*time.Second)
	h.run("@boris:t", "start the-shop-1.3.0.jar")
	got := f.all()
	if !strings.Contains(got, "task: start the-shop-1.3.0.jar") {
		t.Errorf("Hermes did not get its task: %s", got)
	}
	line, _, _ := strings.Cut(got[strings.Index(got, "line: "):], "\n")
	if strings.Contains(line, "the-shop") {
		t.Errorf("the task is in the command line: %s", line)
	}
}
