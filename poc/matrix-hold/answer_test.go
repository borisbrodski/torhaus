package main

import "testing"

func TestAnAnswerMayOnlyNameAQuestionOfTheOtherAgentInThisRoom(t *testing.T) {
	p := &proxy{}
	p.noteSent("$q", "@hermes", "!shared")
	p.noteSent("$own", "@research", "!shared")
	for name, c := range map[string]struct {
		v          any
		room, want string
	}{
		"the question":       {"$q", "!shared", "$q"},
		"another room":       {"$q", "!else", ""},
		"its own message":    {"$own", "!shared", ""},
		"hidden text":        {"password=hunter2", "!shared", ""},
		"something else":     {map[string]any{"a": 1}, "!shared", ""},
		"nothing":            {nil, "!shared", ""},
		"an empty reference": {"", "!shared", ""},
	} {
		if got := p.answerTo(c.v, "@research", c.room); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
