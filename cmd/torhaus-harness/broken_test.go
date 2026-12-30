package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const seenOnT1 = "=terminal>\nexport PATH=/home/agent/bin:$PATH; cd /workspace/migace\n# Add a section to the finding.\n</parameter>\n<parameter=timeout>\n15\n</parameter>"

func TestABrokenCallIsNoReport(t *testing.T) {
	for text, want := range map[string]bool{
		seenOnT1: true,
		"Let me look:\n<tool_call>\n<function=terminal>\n<parameter=command>\nls\n</parameter>\n</function>\n</tool_call>": true,
		"The report. Play 3 passed.": false,
		"The model wrote this:\n```\n<parameter=timeout>\n15\n</parameter>\n```\nand nothing ran.": false,
		"<parameter=x>\n</parameter>\n" + strings.Repeat("Then a long report follows. ", 5):        false,
	} {
		if got := brokenCall(text); got != want {
			t.Errorf("%v: %.60q", got, text)
		}
	}
}

// Regression, 2026-12-30 on t1: half a shell script stood in the room as the
// report, and the task was over.
func TestATaskGoesOnAfterABrokenCall(t *testing.T) {
	for _, healed := range []bool{true, false} {
		f := &fakeProxy{}
		n := filepath.Join(t.TempDir(), "n")
		script := `echo x >> ` + n + `
case "$TASK" in *"in a broken form"*) `
		if healed {
			script += `echo "The report: all done."; echo "session_id: 20261230_010000_abc123" >&2; exit 0`
		}
		script += `;; esac
printf '%s' '` + seenOnT1 + `'; echo "session_id: 20261230_010000_abc123" >&2`
		script = strings.Replace(script, ") ;;", ") true;;", 1)
		h := harnessWith(t, f, script, 30*time.Second)
		h.run("@boris:t", "task")
		for i := 0; i < 100 && !strings.Contains(f.all(), "The report") && !strings.Contains(f.all(), "=terminal>"); i++ {
			time.Sleep(30 * time.Millisecond)
		}
		got := f.all()
		if healed && (!strings.Contains(got, "The report: all done.") || strings.Contains(got, "=terminal>")) {
			t.Errorf("said: %s", got)
		}
		if !healed && !strings.Contains(got, "=terminal>") {
			t.Errorf("a model that cannot do better must be seen: %s", got)
		}
	}
}
