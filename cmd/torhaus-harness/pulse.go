package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// What the room hears while a task runs. "Still working" alone was no help: on
// 2026-12-29 it came every three minutes for three quarters of an hour while
// the agent hung on one question to its own tools. So the room gets what the
// agent writes between its steps, and a warning when there are no steps.

const (
	stuckAfter = 10 * time.Minute // no word from the model for this long is worth a look
	stuckAgain = 30 * time.Minute // and then said again only this often
	quietFor   = 15 * time.Minute // steps, but no words: say at least that it works
)

type pulse struct {
	start  time.Time
	said   time.Time // the last line in the room
	warned time.Time
	words  string // the last ones that were posted
}

// line decides what to say now, or "". step is when the model last answered.
func (p *pulse) line(h *harness, now, step time.Time, words string) string {
	if step.Before(p.start) {
		step = p.start
	}
	took := now.Sub(p.start).Round(time.Minute)
	if quiet := now.Sub(step); quiet >= stuckAfter {
		if !p.warned.IsZero() && now.Sub(p.warned) < stuckAgain {
			return ""
		}
		p.warned, p.said = now, now
		logJSON("no_step", "minutes", fmt.Sprint(int(quiet.Minutes())))
		return h.line("stuck", fmt.Sprint(int(quiet.Minutes())))
	}
	p.warned = time.Time{}
	if words = shortWords(words); words != "" && words != p.words {
		p.words, p.said = words, now
		return fmt.Sprintf("…%s: %s", brief(took), words)
	}
	if now.Sub(p.said) >= quietFor {
		p.said = now
		return h.line("working", brief(took))
	}
	return ""
}

func brief(d time.Duration) string {
	m := int(d.Minutes())
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%d h %02d min", m/60, m%60)
}

// shortWords makes one line of what an agent wrote before a step.
func shortWords(s string) string {
	s = strings.TrimSuffix(strings.Join(strings.Fields(s), " "), ":")
	r := []rune(s)
	if len(r) > 300 {
		s = strings.TrimSpace(string(r[:300])) + " …"
	}
	return s
}

// wordsPy reads the newest words from Hermes' own record, read only. Hermes
// writes its summary of a compaction as words of the agent; those are left out.
const wordsPy = `import json, sqlite3, sys
c = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True, timeout=2)
r = c.execute("select content from messages where role='assistant' and timestamp > ? and trim(coalesce(content,'')) <> '' and coalesce(tool_calls,'') not in ('','[]') and content not like '[PRIOR CONTEXT%' and content not like '[CONTEXT COMPACTION%' order by id desc limit 1", (float(sys.argv[2]),)).fetchone()
print(json.dumps(r[0] if r else ""))
`

// lastWords is what the agent wrote before its newest step of this task. An
// answer without a step is the report, and that comes at the end by itself.
func (h *harness) lastWords(since time.Time) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "python3", "-I", "-c", wordsPy, filepath.Join(h.home, ".hermes", "state.db"), fmt.Sprint(since.Unix())).Output()
	var s string
	if err != nil || json.Unmarshal(out, &s) != nil {
		return ""
	}
	return s
}
