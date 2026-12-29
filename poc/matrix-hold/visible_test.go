package main

import "testing"

// A human who types a reply to a held message has rejected it, and the words
// are for the record, not for the sender. The reply is still an ordinary
// message in a room the agent reads -- so unless the proxy takes it out of the
// agent's timeline, "the text is dropped" is true of the notice and false of
// the room. Found 2026-12-17: the research harness took such a reply as a task.
func TestAReplyToAHeldMessageNeverReachesAnAgent(t *testing.T) {
	p := &proxy{setup: Setup{Torhaus: Account{UserID: "@torhaus:test"}}}
	p.st.Held = map[string]*heldMsg{
		"$held": {EventID: "$held", Sender: "@agent:test", State: "rejected",
			NoticeID: "$notice", ApprovalID: "$approval"},
	}
	reply := func(target string) map[string]any {
		return map[string]any{
			"type": "m.room.message", "sender": "@human:test", "event_id": "$r-" + target,
			"content": map[string]any{
				"msgtype": "m.text", "body": "never post the password",
				"m.relates_to": map[string]any{"m.in_reply_to": map[string]any{"event_id": target}},
			},
		}
	}
	for _, target := range []string{"$held", "$notice", "$approval"} {
		for _, agent := range []string{"@agent:test", "@other:test"} {
			if p.visibleToAgent(reply(target), agent) {
				t.Fatalf("a reply to %s reached %s", target, agent)
			}
		}
	}
	if !p.visibleToAgent(reply("$something-else"), "@agent:test") {
		t.Fatal("a reply to an ordinary message must still be delivered")
	}
}

// Regression, 2026-12-29 on t1: the result of a review stood in the agent's
// room, and the proxy kept it from the agent like a hold notice.
func TestOnlyMarkedMessagesOfTheInstallationReachAnAgent(t *testing.T) {
	p := &proxy{setup: Setup{Torhaus: Account{UserID: "@torhaus:test"}}}
	say := func(sender string, content map[string]any) map[string]any {
		content["msgtype"] = "m.text"
		return map[string]any{"type": "m.room.message", "sender": sender, "event_id": "$x", "content": content}
	}
	if !p.visibleToAgent(say("@torhaus:test", map[string]any{"body": "🔁 Push #2 was refused", "org.torhaus.for_agent": true}), "@agent:test") {
		t.Error("the result of a review does not reach the agent")
	}
	for _, c := range []map[string]any{
		{"body": "⚠️ Held, not delivered"},
		{"body": "🔁 Push #2 was refused"},
		{"body": "x", "org.torhaus.for_agent": "true"},
	} {
		if p.visibleToAgent(say("@torhaus:test", c), "@agent:test") {
			t.Errorf("%v reached the agent", c)
		}
	}
}
