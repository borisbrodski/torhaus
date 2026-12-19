package main

import (
	"bufio"
	"encoding/json"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// flowEvent is one thing that happened, said so plainly that a page can draw
// it: a task arrived, an agent is thinking, a message passed the hold or was
// stopped there, a page was read. From and To are places in the picture:
// human, harness, research, hold, model, judge, web.
type flowEvent struct {
	Seq     int64  `json:"seq"`
	Time    string `json:"time"`
	Kind    string `json:"kind"` // task | start | done | think | message | judge | fetch | agent
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Label   string `json:"label,omitempty"`
	ID      string `json:"id,omitempty"`
	Ms      int    `json:"ms,omitempty"`
}

// rooms tells the flow which room is which: the one the human tasks the
// harness in, and the one the two agents share.
type rooms struct{ human, agents string }

const flowKeep = 400

type flow struct {
	mu    sync.Mutex
	seq   int64
	evs   []flowEvent
	rooms func() rooms
	last  map[string]string    // unit -> its last line, to drop the journal's doubles
	held  map[string]flowEvent // event id -> the held message, for the decision that follows
}

func newFlow(r func() rooms) *flow {
	return &flow{rooms: r, last: map[string]string{}, held: map[string]flowEvent{}}
}

func (f *flow) after(seq int64) []flowEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []flowEvent{}
	for _, e := range f.evs {
		if e.Seq > seq {
			out = append(out, e)
		}
	}
	return out
}

func (f *flow) add(e flowEvent) {
	f.seq++
	e.Seq = f.seq
	if e.Time == "" {
		e.Time = time.Now().Format(time.RFC3339)
	}
	f.evs = append(f.evs, e)
	if len(f.evs) > flowKeep {
		f.evs = f.evs[len(f.evs)-flowKeep:]
	}
}

func agentName(id string) string {
	switch {
	case strings.HasPrefix(id, "@agent-hermes:"):
		return "harness"
	case strings.HasPrefix(id, "@agent-research:"):
		return "research"
	}
	return ""
}

// ingest turns one line of one part's record into at most one event.
func (f *flow) ingest(unit, line string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.last[unit] == line {
		return
	}
	f.last[unit] = line
	var m map[string]any
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &m) != nil {
		return
	}
	s := func(k string) string { v, _ := m[k].(string); return v }
	ms := func() int { n, _ := strconv.Atoi(s("ms")); return n }
	self := map[string]string{"torhaus-harness.service": "harness", "torhaus-research.service": "research"}[unit]
	switch unit {
	case "torhaus-harness.service", "torhaus-research.service":
		switch s("event") {
		case "task_started":
			if from := s("from"); self == "harness" && agentName(from) == "" && strings.HasPrefix(from, "@") {
				f.add(flowEvent{Kind: "task", From: "human", To: "harness"})
			} else {
				f.add(flowEvent{Kind: "start", From: self})
			}
		case "task_finished":
			sec, _ := strconv.Atoi(s("seconds"))
			f.add(flowEvent{Kind: "done", From: self, Ms: sec * 1000, Outcome: map[bool]string{true: "", false: "failed"}[s("error") == ""]})
		}
	case "torhaus-gateway.service":
		who := s("caller")
		if who != "harness" && who != "research" {
			return
		}
		switch s("event") {
		case "model_call_started":
			f.add(flowEvent{Kind: "think", From: who, To: "model", Outcome: "start", ID: s("n")})
		case "model_call":
			f.add(flowEvent{Kind: "think", From: who, To: "model", Outcome: "end", ID: s("n"), Ms: ms()})
		case "model_call_failed":
			f.add(flowEvent{Kind: "think", From: who, To: "model", Outcome: "failed", ID: s("n"), Ms: ms()})
		}
	case "torhaus-fetch.service":
		host := ""
		if u, err := url.Parse(s("url")); err == nil {
			host = u.Hostname()
		}
		switch s("event") {
		case "fetched":
			f.add(flowEvent{Kind: "fetch", From: "research", To: "web", Outcome: "ok", Label: host})
		case "fetch_refused":
			f.add(flowEvent{Kind: "fetch", From: "research", To: "web", Outcome: "refused", Label: host})
		}
	case "torhaus-harness-proxy.service":
		id := s("event_id")
		switch s("event") {
		case "message_passed", "message_held":
			from := agentName(s("agent"))
			if from == "" || s("room") == "" {
				return
			}
			r := f.rooms()
			to := ""
			switch {
			case s("room") == r.agents && r.agents != "":
				to = map[string]string{"harness": "research", "research": "harness"}[from]
			case s("room") == r.human && from == "harness":
				to = "human"
			default:
				return
			}
			e := flowEvent{Kind: "message", From: from, To: to, ID: id, Outcome: "passed"}
			if s("event") == "message_held" {
				e.Outcome, e.Label = "held", s("rule")
				f.held[id] = e
			}
			f.add(e)
		case "message_approved", "message_rejected":
			e, ok := f.held[id]
			if !ok {
				return
			}
			delete(f.held, id)
			e.Outcome, e.Label, e.Time = strings.TrimPrefix(s("event"), "message_"), "", ""
			f.add(e)
		case "reply_read":
			f.add(flowEvent{Kind: "judge", From: "hold", To: "judge", Outcome: s("as"), ID: id})
		case "agent_stopped", "agent_started":
			if a := agentName(s("agent")); a != "" {
				f.add(flowEvent{Kind: "agent", From: a, Outcome: strings.TrimPrefix(s("event"), "agent_")})
			}
		}
	}
}

// follow reads the parts' records as they are written, for as long as the
// service runs. It starts at now: the view shows what happens, not history.
func (f *flow) follow() {
	units := []string{"torhaus-harness.service", "torhaus-research.service", "torhaus-gateway.service",
		"torhaus-fetch.service", "torhaus-harness-proxy.service"}
	for {
		args := []string{"--user", "-f", "-n", "0", "-o", "json"}
		for _, u := range units {
			args = append(args, "-u", u)
		}
		cmd := exec.Command("journalctl", args...)
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
			for sc.Scan() {
				var j struct {
					Unit    string `json:"_SYSTEMD_USER_UNIT"`
					Unit2   string `json:"USER_UNIT"`
					Message any    `json:"MESSAGE"`
				}
				if json.Unmarshal(sc.Bytes(), &j) != nil {
					continue
				}
				msg, _ := j.Message.(string)
				unit := j.Unit
				if unit == "" {
					unit = j.Unit2
				}
				if msg != "" && unit != "" {
					f.ingest(unit, msg)
				}
			}
			_ = cmd.Wait()
		}
		time.Sleep(3 * time.Second)
	}
}
