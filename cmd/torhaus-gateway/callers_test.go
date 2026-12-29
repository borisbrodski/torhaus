package main

import "testing"

func base() *gateway {
	return &gateway{upstream: "http://a/v1", model: "general", thinking: "on", thinkMost: 24576, temp: 1, topK: 20, maxAnswer: 32768, loopLimit: 12, maxBody: 7, known: &lengthCache{}}
}

func TestACallerWithoutSettingsOfItsOwnUsesTheSharedOnes(t *testing.T) {
	g, err := base().withOwn("research", nil)
	if err != nil || g.thinkMost != 24576 || g.caller != "research" || g.model != "general" {
		t.Fatalf("%+v %v", g, err)
	}
}

func TestACallersOwnSettingsReplaceTheSharedOnes(t *testing.T) {
	g, err := base().withOwn("research", []string{"upstream=http://b/v1/", "model=small", "thinking-budget=1000", "temperature=0", "preserve-thinking=true"})
	if err != nil {
		t.Fatal(err)
	}
	if g.upstream != "http://b/v1" || g.model != "small" || g.thinkMost != 1000 || g.temp != 0 || !g.preserveThinking {
		t.Errorf("%+v", g)
	}
	// What it does not name is not taken from the other agent.
	if g.thinking != "" || g.topK != 0 || g.maxAnswer != 8192 {
		t.Errorf("settings of the worker reached the research agent: %+v", g)
	}
	// The limits of the gateway itself hold for everybody.
	if g.loopLimit != 12 || g.maxBody != 7 {
		t.Errorf("%+v", g)
	}
	if g.known == nil {
		t.Error("no cache for the context length")
	}
	if w := base(); w.known == g.known {
		t.Error("two models share one context length")
	}
}

func TestAnUnknownOwnSettingIsRefused(t *testing.T) {
	for _, bad := range []string{"temprature=1", "top-k=many", "nothing"} {
		if _, err := base().withOwn("research", []string{bad}); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}
