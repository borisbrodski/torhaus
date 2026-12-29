package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"torhaus/internal/config"
	"torhaus/internal/eventlog"
)

func TestTheLogIsSearchedByTextOriginAndTime(t *testing.T) {
	in, h := insideAt(t, true)
	if w := do(h, "GET", "log", ""); w.Code != 404 {
		t.Fatalf("without a log: %d", w.Code)
	}
	l, err := eventlog.Open(filepath.Join(t.TempDir(), "e.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	l.Add([]eventlog.Entry{
		eventlog.Parse("torhaus-git.service", `{"event":"git_push_sent","id":"63"}`, at),
		eventlog.Parse("torhaus-gateway.service", `{"event":"loop_stopped","n":"63"}`, at.Add(time.Hour)),
	}, "")
	in.log = l
	for q, want := range map[string]int{"log": 2, "log?q=63": 2, "log?q=63&origin=git": 1, "log?from=2026-12-29T12:30:00Z": 1, "log?level=error": 0, "log?origin=git&origin=gateway": 2} {
		w := do(h, "GET", q, "")
		var out struct {
			Events  []eventlog.Entry
			Origins []string
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Events) != want || len(out.Origins) != 2 {
			t.Errorf("%s: %d %s", q, w.Code, w.Body)
		}
	}
	if w := do(h, "GET", "log?from=yesterday", ""); w.Code != 400 {
		t.Errorf("a time that is none: %d", w.Code)
	}
	in.open = false
	if w := do(h, "GET", "log", ""); w.Code != 401 {
		t.Errorf("the log without a login: %d", w.Code)
	}
}

// Every settings button must lead to a place the schema knows.
func TestEverySettingsButtonLeadsSomewhere(t *testing.T) {
	for _, id := range []string{"harness", "research", "fetch", "gateway", "trusted-model", "harness-proxy", "git", "review", "packages", "keystore", "admin"} {
		at := settingsOf(id)
		if at == "" || !config.Known(at) {
			t.Errorf("%s leads to %q", id, at)
		}
	}
}
