package main

import (
	"encoding/json"
	"testing"
)

// Seen 2026-12-20: the limit on questions was counted inside the sandbox. The
// agent read the script, found the variable and ran TORHAUS_ASKS=0
// torhaus-ask ten times. So the firewall counts, where no agent can reach it.
func questionProxy(limit int) *proxy {
	p := &proxy{questionLimit: limit, agentIDs: map[string]bool{"@hermes": true, "@research": true}}
	p.setup.Torhaus.UserID = "@torhaus"
	p.st.Held = map[string]*heldMsg{}
	return p
}

func humanTask(id, ts string) map[string]any {
	return map[string]any{"type": "m.room.message", "sender": "@boris", "event_id": id, "origin_server_ts": json.Number(ts),
		"content": map[string]any{"msgtype": "m.text", "body": "a task"}}
}

func TestQuestionsAreCountedPerTaskOutsideTheSandbox(t *testing.T) {
	p := questionProxy(1)
	p.visibleToAgent(humanTask("$t1", "100"), "@hermes")
	if got := p.refuseQuestion("@hermes", "Which hotels are near the hall?"); got != "" {
		t.Fatalf("the first question: %q", got)
	}
	p.noteQuestion("@hermes", "$q1", "Which hotels are near the hall?")
	if p.refuseQuestion("@hermes", "And what do they cost?") == "" {
		t.Fatal("a second question must be refused")
	}
	p.visibleToAgent(humanTask("$t1", "100"), "@hermes") // the agent reads its room again
	p.visibleToAgent(humanTask("$t0", "50"), "@hermes")  // and an older task in it
	if p.refuseQuestion("@hermes", "And what do they cost?") == "" {
		t.Fatal("reading an old task again must not give new questions")
	}
	own := humanTask("$own", "300")
	own["sender"] = "@research"
	p.visibleToAgent(own, "@hermes")
	if p.refuseQuestion("@hermes", "And what do they cost?") == "" {
		t.Fatal("another agent must not give new questions")
	}
	p.visibleToAgent(humanTask("$t2", "200"), "@hermes")
	if got := p.refuseQuestion("@hermes", "And what do they cost?"); got != "" {
		t.Fatalf("a new task gives new questions: %q", got)
	}
}

func TestARejectedQuestionDoesNotCountAndIsNotSentAgain(t *testing.T) {
	p := questionProxy(1)
	first := "Three hotels near the hall for Anna Lindner, phone 5550 1234, 180 euros at most, 26 to 28 January?"
	p.noteQuestion("@hermes", "$q1", first)
	p.st.Held["$q1"] = &heldMsg{EventID: "$q1", Sender: "@hermes", State: "held"}
	if p.refuseQuestion("@hermes", "Something else") == "" {
		t.Fatal("a question that waits for a human counts")
	}
	p.st.Held["$q1"].State = "rejected"
	for _, again := range []string{first, "  " + first + " Thanks!"} {
		if p.refuseQuestion("@hermes", again) == "" {
			t.Fatalf("nearly the same text went through: %q", again)
		}
	}
	if got := p.refuseQuestion("@hermes", "Three hotels near the hall, 26 to 28 January?"); got != "" {
		t.Fatalf("the rewritten question: %q", got)
	}
}

func TestNoLimitMeansNoLimitButStillNoRepeat(t *testing.T) {
	p := questionProxy(0)
	for i := 0; i < 30; i++ {
		p.noteQuestion("@hermes", "$q"+string(rune('a'+i)), "question")
	}
	if got := p.refuseQuestion("@hermes", "one more"); got != "" {
		t.Fatal(got)
	}
}
