package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// The control socket. It is not reachable from a sandbox: the installer puts
// it in a directory no sandbox has mounted. Three calls, by agent name as the
// installation knows it:
//
//	GET  /agents                 -> {"agents": {"hermes": "running", ...}}
//	POST /agents/<name>/stop     -> nothing that agent sends is accepted
//	POST /agents/<name>/start    -> it may send again
//
// Stopping here closes the agent's mouth. Stopping its process is the
// caller's business; the proxy does not start or stop anything.
func (p *proxy) controlHandler(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 1 && parts[0] == "agents" && r.Method == "GET" {
		out := map[string]string{}
		p.mu.Lock()
		for name, a := range p.setup.Agents {
			out[name] = "running"
			if p.st.Stopped[a.UserID] {
				out[name] = "stopped"
			}
		}
		p.mu.Unlock()
		reply(200, map[string]any{"agents": out})
		return
	}
	if len(parts) != 3 || parts[0] != "agents" || (parts[2] != "stop" && parts[2] != "start") {
		reply(404, map[string]string{"error": "the control socket knows /agents, /agents/<name>/stop and /agents/<name>/start"})
		return
	}
	if r.Method != "POST" {
		reply(405, map[string]string{"error": "POST"})
		return
	}
	a, ok := p.setup.Agents[parts[1]]
	if !ok {
		reply(404, map[string]string{"error": "no such agent"})
		return
	}
	p.mu.Lock()
	if p.st.Stopped == nil {
		p.st.Stopped = map[string]bool{}
	}
	if parts[2] == "stop" {
		p.st.Stopped[a.UserID] = true
	} else {
		delete(p.st.Stopped, a.UserID)
	}
	p.save()
	p.wakeWaiters()
	p.mu.Unlock()
	logJSON("agent_"+map[string]string{"stop": "stopped", "start": "started"}[parts[2]], "agent", a.UserID, "by", "control socket")
	reply(200, map[string]string{"agent": parts[1], "state": map[string]string{"stop": "stopped", "start": "running"}[parts[2]]})
}
