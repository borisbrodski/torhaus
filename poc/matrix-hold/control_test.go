package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// The control side: how something outside every sandbox stops an agent and
// starts it again. Decided 2026-12-17 -- until then a stop was final.

func controlProxy(t *testing.T) *proxy {
	p := &proxy{stateFile: filepath.Join(t.TempDir(), "proxy.json"), decided: make(chan struct{})}
	p.setup.Agents = map[string]Account{
		"hermes":   {UserID: "@agent-hermes:test", Token: "th"},
		"research": {UserID: "@agent-research:test", Token: "tr"},
	}
	p.agentIDs = map[string]bool{"@agent-hermes:test": true, "@agent-research:test": true}
	p.st.Stopped = map[string]bool{}
	p.st.Held = map[string]*heldMsg{}
	return p
}

func control(p *proxy, method, path string) (int, map[string]any) {
	w := httptest.NewRecorder()
	p.controlHandler(w, httptest.NewRequest(method, path, strings.NewReader("")))
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestAnAgentIsStoppedAndStartedByName(t *testing.T) {
	p := controlProxy(t)
	if code, _ := control(p, "POST", "/agents/hermes/stop"); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	if !p.st.Stopped["@agent-hermes:test"] || p.st.Stopped["@agent-research:test"] {
		t.Fatalf("stopped = %v", p.st.Stopped)
	}
	var saved proxyState
	if err := readJSON(p.stateFile, &saved); err != nil || !saved.Stopped["@agent-hermes:test"] {
		t.Fatal("a stop must survive a restart of the proxy")
	}
	if code, _ := control(p, "POST", "/agents/hermes/start"); code != 200 {
		t.Fatalf("start: %d", code)
	}
	if p.st.Stopped["@agent-hermes:test"] {
		t.Fatal("start did not clear the stop")
	}
}

func TestStateListsEveryAgent(t *testing.T) {
	p := controlProxy(t)
	control(p, "POST", "/agents/research/stop")
	_, out := control(p, "GET", "/agents")
	agents, _ := out["agents"].(map[string]any)
	if agents["research"] != "stopped" || agents["hermes"] != "running" {
		t.Fatalf("%v", out)
	}
}

func TestAnUnknownAgentAndAnUnknownCallAreRefused(t *testing.T) {
	p := controlProxy(t)
	if code, _ := control(p, "POST", "/agents/nobody/stop"); code != 404 {
		t.Fatalf("unknown agent: %d", code)
	}
	if code, _ := control(p, "POST", "/agents/hermes/promote"); code != 404 {
		t.Fatalf("unknown action: %d", code)
	}
	if code, _ := control(p, "GET", "/agents/hermes/stop"); code != 405 {
		t.Fatalf("a GET must not stop anything: %d", code)
	}
}
