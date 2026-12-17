package main

import "strings"

// What a human's decision means to the agent that wrote the message.
// Decided 2026-12-09. A written reason never goes back into the sandbox:
// the notice is one fixed sentence, or nothing at all when the agent is stopped.

const rejectionNotice = "This message was not delivered. You may try again."

func outcome(key string) string {
	key = strings.ReplaceAll(key, "️", "")
	switch key {
	case "✅", "✔":
		return "approve"
	case "❌", "✖", "✗":
		return "reject"
	case "💀", "☠":
		return "stop"
	default:
		return ""
	}
}

// A typed reply on the held message counts as a rejection. The words themselves
// are not an input to what the agent hears.
func outcomeReply() string { return "reject" }

// senderNotice is what the sender may hear. humanText and rule are accepted
// and dropped: neither the reply nor the rule name may enter the sandbox.
func senderNotice(kind, humanText, rule string) string {
	_, _ = humanText, rule
	if kind != "reject" {
		return ""
	}
	return rejectionNotice
}
