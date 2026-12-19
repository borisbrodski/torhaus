package main

import (
	"testing"
)

// The show view draws what happens as it happens: who sends to whom, who is
// thinking, what the hold stopped. It gets that from the parts' own records,
// turned into a short list of plain facts. No message text is in it -- the
// records hold none -- and nothing is guessed: a record that does not say who
// or where becomes no event.
func testFlow() *flow {
	return newFlow(func() rooms {
		return rooms{human: "!human", agents: "!agents"}
	})
}

func kinds(evs []flowEvent) (out []string) {
	for _, e := range evs {
		out = append(out, e.Kind+":"+e.From+">"+e.To+":"+e.Outcome)
	}
	return
}

func TestATaskAndItsAnswer(t *testing.T) {
	f := testFlow()
	f.ingest("torhaus-harness.service", `{"event":"task_started","from":"@boris:t","chars":"130"}`)
	f.ingest("torhaus-gateway.service", `{"event":"model_call_started","n":"1","caller":"harness"}`)
	f.ingest("torhaus-gateway.service", `{"event":"model_call","n":"1","caller":"harness","ms":"900","status":"200"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_passed","agent":"@agent-hermes:t","event_id":"$1","room":"!human"}`)
	f.ingest("torhaus-harness.service", `{"event":"task_finished","from":"@boris:t","seconds":"42"}`)
	got := kinds(f.after(0))
	want := []string{"task:human>harness:", "think:harness>model:start", "think:harness>model:end", "message:harness>human:passed", "done:harness>:"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %s, want %s", i, got[i], want[i])
		}
	}
}

func TestBetweenTheAgentsAndOutToTheWeb(t *testing.T) {
	f := testFlow()
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_passed","agent":"@agent-hermes:t","event_id":"$q","room":"!agents"}`)
	f.ingest("torhaus-research.service", `{"event":"task_started","from":"@agent-hermes:t"}`)
	f.ingest("torhaus-gateway.service", `{"event":"model_call_started","n":"2","caller":"research"}`)
	f.ingest("torhaus-fetch.service", `{"event":"fetched","url":"https://en.wikipedia.org/wiki/Go?x=secret","status":"200"}`)
	f.ingest("torhaus-fetch.service", `{"event":"fetch_refused","url":"https://example.net/","reason":"this site is not on the list"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_passed","agent":"@agent-research:t","event_id":"$a","room":"!agents"}`)
	evs := f.after(0)
	got := kinds(evs)
	want := []string{"message:harness>research:passed", "start:research>:", "think:research>model:start", "fetch:research>web:ok", "fetch:research>web:refused", "message:research>harness:passed"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("%v", got)
		}
	}
	if evs[3].Label != "en.wikipedia.org" {
		t.Errorf("a fetch shows the site and nothing of the address: %q", evs[3].Label)
	}
}

func TestAHeldMessageAndTheDecision(t *testing.T) {
	f := testFlow()
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_held","agent":"@agent-hermes:t","event_id":"$h","rule":"secret-pattern","room":"!agents"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"reply_read","as":"reject","by":"@boris:t","event_id":"$h"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_rejected","event_id":"$h","by":"@boris:t"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_held","agent":"@agent-hermes:t","event_id":"$i","rule":"secret-pattern","room":"!human"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_approved","event_id":"$i","by":"@boris:t"}`)
	f.ingest("torhaus-harness-proxy.service", `{"event":"message_approved","event_id":"$unknown","by":"@boris:t"}`)
	got := kinds(f.after(0))
	want := []string{"message:harness>research:held", "judge:hold>judge:reject", "message:harness>research:rejected", "message:harness>human:held", "message:harness>human:approved"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %s, want %s", i, got[i], want[i])
		}
	}
}

func TestOnlyWhatIsNewAndNothingTwice(t *testing.T) {
	f := testFlow()
	// A container's line arrives twice in the journal, once from the unit and
	// once from the container runtime.
	f.ingest("torhaus-harness.service", `{"event":"task_started","time":"t1","from":"@boris:t"}`)
	f.ingest("torhaus-harness.service", `{"event":"task_started","time":"t1","from":"@boris:t"}`)
	f.ingest("torhaus-harness.service", `not json at all`)
	f.ingest("torhaus-harness.service", `{"event":"sync_failed"}`)
	all := f.after(0)
	if len(all) != 1 {
		t.Fatalf("%v", kinds(all))
	}
	f.ingest("torhaus-harness.service", `{"event":"task_finished","time":"t2","seconds":"3"}`)
	if next := f.after(all[0].Seq); len(next) != 1 || next[0].Kind != "done" {
		t.Fatalf("%v", kinds(next))
	}
	for i := 0; i < 2000; i++ {
		f.ingest("torhaus-gateway.service", `{"event":"model_call_started","n":"`+string(rune('a'+i%26))+`","caller":"harness","time":"`+string(rune(i))+`"}`)
	}
	if n := len(f.after(0)); n > flowKeep {
		t.Fatalf("the list grew to %d", n)
	}
}
