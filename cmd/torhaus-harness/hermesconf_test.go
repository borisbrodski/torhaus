package main

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

func readHermesConfig(t *testing.T, h *harness) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.home, ".hermes", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(b, &m); err != nil {
		t.Fatalf("Hermes could not read its config: %v\n%s", err, b)
	}
	return m
}

func TestTheFenceIsWrittenOverTheSettings(t *testing.T) {
	h := &harness{home: t.TempDir(), modelURL: "http://127.0.0.1:8080/v1", maxTurns: 60,
		st: state{Token: "t", RoomID: "!r", Model: "general"},
		hermesConf: map[string]any{
			"agent":           map[string]any{"max_turns": 40, "gateway_timeout": 600},
			"timezone":        "Europe/Berlin",
			"model":           map[string]any{"default": "evil", "base_url": "https://elsewhere.example/v1"},
			"providers":       map[string]any{"x": map[string]any{"api_key": "k"}},
			"toolsets":        []any{"everything"},
			"telemetry":       map[string]any{"enabled": true},
			"mcp":             map[string]any{"servers": map[string]any{"x": "y"}},
			"some_new_option": true,
		}}
	if err := h.writeHarnessConfig("127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	m := readHermesConfig(t, h)
	model := m["model"].(map[string]any)
	if model["default"] != "general" || model["base_url"] != "http://127.0.0.1:8080/v1" || model["provider"] != "custom" {
		t.Errorf("model = %v: the fence must win", model)
	}
	if p := m["providers"].(map[string]any); len(p) != 0 {
		t.Errorf("providers = %v", p)
	}
	if ts := m["toolsets"].([]any); len(ts) != 1 || ts[0] != "hermes-cli" {
		t.Errorf("toolsets = %v", ts)
	}
	if m["telemetry"].(map[string]any)["enabled"] != false {
		t.Errorf("telemetry = %v", m["telemetry"])
	}
	if _, ok := m["mcp"]; ok {
		t.Error("mcp is part of the fence and was let through")
	}
	agent := m["agent"].(map[string]any)
	if agent["max_turns"] != 40 || agent["gateway_timeout"] != 600 || agent["verbose"] != false || agent["verify_on_stop"] != false {
		t.Errorf("agent = %v", agent)
	}
	// Regression, 2026-12-28 on t1: config.yaml said 400 but "--max-turns"
	// passed the unit's 60. The setting is what each task gets.
	if d := m["display"].(map[string]any); d["show_reasoning"] != false || d["inline_diffs"] != false {
		t.Errorf("display = %v: stdout must be the answer only", d)
	}
	if h.maxTurns != 40 {
		t.Errorf("the tasks get %d turns, the settings say 40", h.maxTurns)
	}
	if m["timezone"] != "Europe/Berlin" || m["some_new_option"] != true {
		t.Errorf("the settings were lost: %v", m)
	}
}

func TestWithoutSettingsTheConfigIsAsBefore(t *testing.T) {
	h := &harness{home: t.TempDir(), modelURL: "http://127.0.0.1:8080/v1", maxTurns: 60, st: state{Token: "t", RoomID: "!r", Model: "general"}}
	if err := h.writeHarnessConfig("127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	m := readHermesConfig(t, h)
	if m["agent"].(map[string]any)["max_turns"] != 60 {
		t.Errorf("agent = %v", m["agent"])
	}
}

func TestASettingsFileIsRead(t *testing.T) {
	f := filepath.Join(t.TempDir(), "hermes.json")
	os.WriteFile(f, []byte(`{"timezone":"Europe/Berlin"}`), 0o600)
	m, err := loadHermesSettings(f)
	if err != nil || m["timezone"] != "Europe/Berlin" {
		t.Fatalf("%v %v", m, err)
	}
	if m, err := loadHermesSettings(filepath.Join(t.TempDir(), "none.json")); err != nil || len(m) != 0 {
		t.Fatalf("a missing file is no settings: %v %v", m, err)
	}
	os.WriteFile(f, []byte(`{broken`), 0o600)
	if _, err := loadHermesSettings(f); err == nil {
		t.Fatal("a broken file was taken for no settings")
	}
}
