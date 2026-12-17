package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// What became of a message, for the agent that sent it. Decided 2026-12-17:
// sending is something the sender waits on, and the outcome is the result of
// its own call -- delivered, held, rejected with the one fixed sentence, or
// stopped. Never the rule, never the reason, never a human's words, and
// nothing at all about a message that is not its own.

const verdictPrefix = "/_torhaus/verdict/"

// wakeWaiters lets every waiting verdict call look again. The caller holds p.mu.
func (p *proxy) wakeWaiters() {
	if p.decided != nil {
		close(p.decided)
	}
	p.decided = make(chan struct{})
}

func (p *proxy) agentVerdict(w http.ResponseWriter, r *http.Request, agent string) {
	id, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), verdictPrefix))
	ms, _ := strconv.Atoi(r.URL.Query().Get("timeout"))
	if ms < 0 {
		ms = 0
	}
	if ms > 30000 {
		ms = 30000
	}
	deadline := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer deadline.Stop()
	for {
		p.mu.Lock()
		h := p.st.Held[id]
		state := "delivered" // not held, or not this agent's: nothing to tell
		if h != nil && h.Sender == agent {
			state = h.State
		}
		if p.decided == nil {
			p.decided = make(chan struct{})
		}
		wait := p.decided
		p.mu.Unlock()
		out := map[string]string{"state": state}
		switch state {
		case "approved":
			out["state"] = "delivered"
		case "rejected":
			out["text"] = rejectionNotice
		}
		if state == "held" {
			select {
			case <-wait:
				continue
			case <-r.Context().Done():
				return
			case <-deadline.C:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
		return
	}
}

// recentRejections counts an agent's rejected messages held within the window.
func recentRejections(held map[string]*heldMsg, agent string, now time.Time, window time.Duration) int {
	n := 0
	for _, h := range held {
		if h.Sender == agent && h.State == "rejected" && now.Sub(h.At) <= window {
			n++
		}
	}
	return n
}
