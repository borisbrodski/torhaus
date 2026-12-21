package main

import (
	"encoding/json"
	"io"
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
//	GET  /held                   -> {"held": [...]} what waits for a human, oldest first
//	POST /held/decide            -> {"id", "verdict": approve|reject|stop, or "text", "by"}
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
	if parts[0] == "held" {
		p.heldCalls(w, r, parts, reply)
		return
	}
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

// heldCalls let the humans' view do what a human can do in the approvals room:
// press a button, or type a reply that the trusted model reads. "by" names the
// human; the caller has checked who it is. The socket is out of every
// sandbox's reach.
func (p *proxy) heldCalls(w http.ResponseWriter, r *http.Request, parts []string, reply func(int, any)) {
	switch {
	case len(parts) == 1 && r.Method == "GET":
		list := p.openHolds()
		for i := range list {
			list[i].Text, _ = p.fetchEventBody(list[i].Room, list[i].ID)
		}
		if list == nil {
			list = []openHold{}
		}
		reply(200, map[string]any{"held": list})
	case len(parts) == 2 && parts[1] == "decide" && r.Method == "POST":
		var req struct{ ID, Verdict, Text, By string }
		if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req) != nil || req.By == "" {
			reply(400, map[string]string{"error": "id, verdict or text, and by"})
			return
		}
		p.mu.Lock()
		h := p.st.Held[req.ID]
		held := h != nil && h.State == "held"
		p.mu.Unlock()
		if !held {
			reply(409, map[string]string{"error": "this message waits for nobody any more"})
			return
		}
		kind := req.Verdict
		text := strings.TrimSpace(req.Text)
		if kind == "" && text == "" {
			reply(400, map[string]string{"error": "press a button or write a reply"})
			return
		}
		if kind == "" {
			kind = p.judge.read(ownWords(text))
			logJSON("reply_read", "event_id", h.EventID, "by", req.By, "as", kind)
		}
		if text != "" { // the approvers see what was typed, as with a reply in the room
			_, _ = p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
				"msgtype": "m.text", "body": "💬 " + req.By + ": " + text + " " + replyMark(kind),
				"m.relates_to": map[string]any{"m.in_reply_to": map[string]any{"event_id": h.ApprovalID}},
			})
		}
		switch kind {
		case "approve":
			p.finishApprove(h, req.By)
		case "reject":
			p.finishReject(h, req.By, text)
		case "stop":
			p.finishStop(h, req.By)
		default:
			reply(422, map[string]string{"error": "the reply was not clear: nothing was decided", "outcome": "unclear"})
			return
		}
		reply(200, map[string]string{"outcome": kind})
	default:
		reply(404, map[string]string{"error": "GET /held or POST /held/decide"})
	}
}
