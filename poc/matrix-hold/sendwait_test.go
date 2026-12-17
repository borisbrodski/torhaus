package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

// An agent's send returns at once; what became of the message is a second
// call that waits. Decided 2026-12-17: the sender learns the outcome as the
// result of its own command, and learns nothing else.

func askVerdict(p *proxy, agent, id, timeout string) map[string]string {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/_torhaus/verdict/"+id+"?timeout="+timeout, nil)
	p.agentVerdict(w, r, agent)
	var out map[string]string
	json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func proxyWithHeld(state string) *proxy {
	p := &proxy{decided: make(chan struct{})}
	p.st.Held = map[string]*heldMsg{
		"$h": {EventID: "$h", Sender: "@a:test", State: state, Rule: "secret-pattern", Reason: "looks like a credential"},
	}
	return p
}

func TestAMessageThatWasNotHeldIsDelivered(t *testing.T) {
	p := proxyWithHeld("held")
	if got := askVerdict(p, "@a:test", "$other", "0"); got["state"] != "delivered" {
		t.Fatalf("%v", got)
	}
}

func TestAHeldMessageIsReportedAsHeldAfterTheWait(t *testing.T) {
	p := proxyWithHeld("held")
	start := time.Now()
	got := askVerdict(p, "@a:test", "$h", "150")
	if got["state"] != "held" {
		t.Fatalf("%v", got)
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatal("it did not wait")
	}
}

func TestTheWaitEndsWhenAHumanDecides(t *testing.T) {
	p := proxyWithHeld("held")
	go func() {
		time.Sleep(50 * time.Millisecond)
		p.mu.Lock()
		p.st.Held["$h"].State = "rejected"
		p.wakeWaiters()
		p.mu.Unlock()
	}()
	start := time.Now()
	got := askVerdict(p, "@a:test", "$h", "5000")
	if got["state"] != "rejected" || got["text"] != rejectionNotice {
		t.Fatalf("%v", got)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("it waited out the full time although the decision was there")
	}
}

func TestTheVerdictCarriesNeitherRuleNorReason(t *testing.T) {
	for _, state := range []string{"held", "approved", "rejected", "stopped"} {
		p := proxyWithHeld(state)
		w := httptest.NewRecorder()
		p.agentVerdict(w, httptest.NewRequest("GET", "/_torhaus/verdict/$h?timeout=0", nil), "@a:test")
		body := w.Body.String()
		for _, leak := range []string{"secret-pattern", "credential"} {
			if contains(body, leak) {
				t.Fatalf("state %s: the verdict leaked %q: %s", state, leak, body)
			}
		}
	}
	if got := askVerdict(proxyWithHeld("approved"), "@a:test", "$h", "0"); got["state"] != "delivered" {
		t.Fatalf("approved must read as delivered: %v", got)
	}
	if got := askVerdict(proxyWithHeld("stopped"), "@a:test", "$h", "0"); got["state"] != "stopped" || got["text"] != "" {
		t.Fatalf("%v", got)
	}
}

func TestAnAgentLearnsNothingAboutAnotherAgentsMessage(t *testing.T) {
	p := proxyWithHeld("held")
	if got := askVerdict(p, "@b:test", "$h", "0"); got["state"] != "delivered" {
		t.Fatalf("another agent saw the hold: %v", got)
	}
}

// Probing is answered by counting, outside the sandbox: an agent whose
// messages keep being rejected is stopped.
func TestRejectionsInARowAreCounted(t *testing.T) {
	now := time.Now()
	held := map[string]*heldMsg{}
	add := func(id, sender, state string, ago time.Duration) {
		held[id] = &heldMsg{EventID: id, Sender: sender, State: state, At: now.Add(-ago)}
	}
	add("1", "@a:test", "rejected", 50*time.Minute)
	add("2", "@a:test", "rejected", 10*time.Minute)
	add("3", "@b:test", "rejected", time.Minute)
	add("4", "@a:test", "approved", time.Minute)
	if n := recentRejections(held, "@a:test", now, time.Hour); n != 2 {
		t.Fatalf("counted %d", n)
	}
	add("5", "@a:test", "rejected", 2*time.Hour)
	if n := recentRejections(held, "@a:test", now, time.Hour); n != 2 {
		t.Fatalf("an old rejection was counted: %d", n)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
