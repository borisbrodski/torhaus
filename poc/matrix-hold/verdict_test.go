package main

import "strings"
import "testing"

func TestRejectionNoticeDropsTheHumansWordsAndTheRule(t *testing.T) {
	human := "do not mention the password field"
	rule := "secret-pattern"
	got := senderNotice("reject", human, rule)
	if got != rejectionNotice {
		t.Fatalf("notice = %q", got)
	}
	if strings.Contains(got, "password") || strings.Contains(got, rule) {
		t.Fatalf("the notice leaked %q", got)
	}
}

func TestATypedReplyIsARejectionAndItsTextIsDropped(t *testing.T) {
	if outcomeReply() != "reject" {
		t.Fatal("a typed reply counts as a rejection")
	}
	got := senderNotice("reject", "please take the api key out", "secret-pattern")
	if strings.Contains(got, "api key") {
		t.Fatalf("the reply text went back: %q", got)
	}
}

func TestSkullStopsAndACrossDoesNot(t *testing.T) {
	if outcome("💀") != "stop" || outcome("☠️") != "stop" {
		t.Fatal("a skull stops the agent")
	}
	if outcome("❌") != "reject" {
		t.Fatal("a cross rejects")
	}
	if outcome("✅") != "approve" {
		t.Fatal("a tick approves")
	}
	if senderNotice("stop", "explain the rule", "secret-pattern") != "" {
		t.Fatal("a stop does not invite another try")
	}
}
