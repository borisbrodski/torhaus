package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

// The step limit protects against a model that runs in circles. A long task
// can meet it too, in the middle of a thought: on 2026-12-29 the tester's
// ended after 400 steps with one meaningless line in the room, its work not
// pushed and no report. So a task that ran out of steps gets one more turn, to
// put away what it has and to say how far it came.

const stepsTurn = "[Torhaus] Your task has used all its %d steps and was stopped in the middle of its work. That is a limit of this installation, not a fault of yours. " +
	"Do not begin anything new now. Commit what is finished and push it if the task asked for a push; leave unfinished work in the workspace. " +
	"Then write your complete report as your last message: what is done, with results; what is half done, and what is missing for it; what was not begun; what you found."

// Steps are counted by their calls: compaction writes a message again, with a
// new time, but its calls keep their numbers.
const stepsPy = `import json, sqlite3, sys
c = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True, timeout=5)
seen = set()
for (t,) in c.execute("select tool_calls from messages where role='assistant' and timestamp > ? and coalesce(tool_calls,'') not in ('','[]')", (float(sys.argv[2]),)):
    try:
        seen.add(json.loads(t)[0]["id"])
    except (ValueError, KeyError, IndexError, TypeError):
        pass
print(len(seen))
`

func (h *harness) stepsSince(start time.Time) int {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "python3", "-I", "-c", stepsPy, filepath.Join(h.home, ".hermes", "state.db"), fmt.Sprint(start.Unix())).Output()
	n := 0
	if err != nil || json.Unmarshal(out, &n) != nil {
		return 0
	}
	return n
}

// outOfSteps says whether a run that failed did so at the step limit. A few
// steps have no call in them, so it is not counted to the last one.
func (h *harness) outOfSteps(start time.Time, err error) bool {
	return err != nil && h.maxTurns >= 10 && h.stepsSince(start) >= h.maxTurns*95/100
}
