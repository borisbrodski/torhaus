package main

import (
	"regexp"
	"strings"
)

// A model sometimes writes a call to a tool in a broken form. Hermes then sees
// no call, takes the text for the answer, and the task ends in the middle: on
// 2026-12-30 the room got half a shell script as the tester's report. Such a
// text is no report, and the task goes on in the same conversation.

const mostBroken = 3 // in a row; after that a human should see what it writes

const brokenTurn = "[Torhaus] Your last message was a call to a tool in a broken form, so nothing was run and your task stopped there. " +
	"Nothing is lost. Make that call again, in the proper form, and go on with your task to its end."

var callMark = regexp.MustCompile(`(?m)^\s*(</?tool_call>|<function=[A-Za-z_]+>?|</function>|<parameter=[A-Za-z_]+>|</parameter>|=[a-z_]+>\s*$)`)

// brokenCall says whether an answer is a call that went wrong. One mark can
// stand in a report that explains such a thing; a call has at least two, and
// the last one stands near its end.
func brokenCall(s string) bool {
	at := callMark.FindAllStringIndex(s, -1)
	if len(at) < 2 {
		return false
	}
	return len([]rune(strings.TrimSpace(s[at[len(at)-1][1]:]))) < 40 && strings.Count(s, "```") < 2
}
