package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Whether an agent is working right now. The harness in the sandbox writes it
// down; the view reads it. It is the sandbox's own word, so it is shown and
// nothing is decided by it.
func TestActivityIsReadFromWhatTheHarnessWrote(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "activity.json")
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	if a, _ := activityOf(p, "up", now); a != "" {
		t.Errorf("no file: %q", a)
	}
	os.WriteFile(p, []byte(`{"busy":true,"since":"2026-12-18T08:58:00Z"}`), 0o600)
	if a, since := activityOf(p, "up", now); a != "busy" || since != "2026-12-18T08:58:00Z" {
		t.Errorf("busy: %q %q", a, since)
	}
	if a, _ := activityOf(p, "down", now); a != "" {
		t.Errorf("a sandbox that is not running is not busy: %q", a)
	}
	os.WriteFile(p, []byte(`{"busy":false,"since":"2026-12-18T08:59:00Z"}`), 0o600)
	if a, _ := activityOf(p, "up", now); a != "idle" {
		t.Errorf("idle: %q", a)
	}
	os.WriteFile(p, []byte(`{"busy":true,"since":"2026-12-17T08:00:00Z"}`), 0o600)
	if a, _ := activityOf(p, "up", now); a != "idle" {
		t.Errorf("a day-old 'busy' is a leftover: %q", a)
	}
	os.WriteFile(p, []byte(`not json`), 0o600)
	if a, _ := activityOf(p, "up", now); a != "" {
		t.Errorf("garbage: %q", a)
	}
}
