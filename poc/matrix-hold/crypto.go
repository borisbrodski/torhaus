package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// cryptoClient talks to torhaus-e2ee (poc/matrix-e2ee), the process that owns
// the Matrix devices and the keys. The proxy keeps working on plain text: it
// hands text over to be encrypted and gets decrypted text back. No agent, and
// not the proxy either, ever holds a room key.
type cryptoClient struct {
	hc *http.Client
}

func newCrypto(sock string) *cryptoClient {
	return &cryptoClient{hc: unixHTTP(sock, 60*time.Second)}
}

func (c *cryptoClient) call(method, path string, body, out any) error {
	m := &mx{hc: c.hc} // same tiny HTTP helper, no token: a local socket
	return m.do(method, path, body, out)
}

// send encrypts the event for the room and sends it as the given account.
func (c *cryptoClient) send(account, room, evType string, content any) (string, error) {
	var out struct {
		EventID string `json:"event_id"`
	}
	err := c.call("POST", "/send", map[string]any{
		"account": account, "room": room, "type": evType, "content": content,
	}, &out)
	if err != nil {
		return "", err
	}
	if out.EventID == "" {
		return "", errors.New("crypto: no event id")
	}
	return out.EventID, nil
}

// events returns the decrypted events after the cursor, waiting up to timeout.
// The generation tells a caller whether the crypto process was restarted, in
// which case its log and the cursor start again.
func (c *cryptoClient) events(since, timeoutMS int) (int, string, []json.RawMessage, error) {
	var out struct {
		Next       int               `json:"next"`
		Generation string            `json:"generation"`
		Events     []json.RawMessage `json:"events"`
	}
	path := "/events?since=" + strconv.Itoa(since) + "&timeout=" + strconv.Itoa(timeoutMS)
	if err := c.call("GET", path, nil, &out); err != nil {
		return since, "", nil, err
	}
	return out.Next, out.Generation, out.Events, nil
}

// event looks one decrypted event up again, by id.
func (c *cryptoClient) event(id string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.call("GET", "/event?id="+id, nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// waitReady gives the crypto process time to come up: it logs in every account
// and syncs once before it answers, and both services start together.
func (c *cryptoClient) waitReady(d time.Duration) error {
	deadline := time.Now().Add(d)
	for {
		err := c.health()
		if err == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return err
		}
		logJSON("crypto_not_ready_yet", "error", err.Error())
		time.Sleep(2 * time.Second)
	}
}

func (c *cryptoClient) health() error {
	var out struct {
		Ready    bool     `json:"ready"`
		Accounts []string `json:"accounts"`
	}
	if err := c.call("GET", "/health", nil, &out); err != nil {
		return err
	}
	if !out.Ready {
		return errors.New("crypto: not ready")
	}
	logJSON("crypto_ready", "accounts", out.Accounts)
	return nil
}

// ---- the proxy's side ---------------------------------------------------------

// sendRoomMessage posts a message as the Torhaus account: encrypted when the
// crypto process is there, plain otherwise.
func (p *proxy) sendRoomMessage(room string, content map[string]any) (string, error) {
	if p.crypto != nil {
		return p.crypto.send("torhaus", room, "m.room.message", content)
	}
	return p.torhaus.sendEvent(room, "m.room.message", content)
}

func (p *proxy) sayInRoom(room, text string) {
	if _, err := p.sendRoomMessage(room, map[string]any{"msgtype": "m.text", "body": text}); err != nil {
		logJSON("room_message_failed", "room", room, "error", err.Error())
	}
}

// fetchEvent returns one event as the proxy needs to read it: through the
// crypto process when the room is encrypted, from the homeserver otherwise.
func (p *proxy) fetchEvent(room, id string) (json.RawMessage, error) {
	if p.crypto != nil {
		return p.crypto.event(id)
	}
	var raw json.RawMessage
	err := p.torhaus.do("GET", "/_matrix/client/v3/rooms/"+url.PathEscape(room)+"/event/"+url.PathEscape(id), nil, &raw)
	return raw, err
}

func (p *proxy) fetchEventBody(room, id string) (string, error) {
	raw, err := p.fetchEvent(room, id)
	if err != nil {
		return "", err
	}
	var ev struct {
		Content struct {
			Body string `json:"body"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return "", err
	}
	return ev.Content.Body, nil
}

// tailCrypto follows the decrypted log. It is the reading side of the hold:
// everything an agent is allowed to see comes from here, and the approvers'
// reactions are read here too, encrypted or not.
func (p *proxy) tailCrypto() {
	since, generation := 0, ""
	for {
		next, gen, evs, err := p.crypto.events(since, 25000)
		if err != nil {
			logJSON("crypto_tail_failed", "error", err.Error())
			time.Sleep(3 * time.Second)
			continue
		}
		if gen != generation {
			if generation != "" {
				// The crypto process was restarted: its log starts again, so
				// read it from the beginning. Events already seen are skipped
				// below by their id.
				logJSON("crypto_restarted", "generation", gen)
				since = 0
				generation = gen
				continue
			}
			generation = gen
		}
		type reaction struct{ room, sender, target, key string }
		type reply struct{ room, id, sender, target, body string }
		var acts []reaction
		var replies []reply
		p.mu.Lock()
		logLen := len(p.log)
		for _, raw := range evs {
			var ev struct {
				Type    string `json:"type"`
				Sender  string `json:"sender"`
				RoomID  string `json:"room_id"`
				EventID string `json:"event_id"`
				Content struct {
					Body    string `json:"body"`
					Relates struct {
						RelType string `json:"rel_type"`
						EventID string `json:"event_id"`
						Key     string `json:"key"`
						Reply   struct {
							EventID string `json:"event_id"`
						} `json:"m.in_reply_to"`
					} `json:"m.relates_to"`
				} `json:"content"`
			}
			if json.Unmarshal(raw, &ev) != nil || p.seen[ev.EventID] {
				continue // an event is logged and acted on once
			}
			p.seen[ev.EventID] = true
			p.log = append(p.log, raw)
			if ev.Type == "m.reaction" && ev.Content.Relates.RelType == "m.annotation" {
				acts = append(acts, reaction{ev.RoomID, ev.Sender, ev.Content.Relates.EventID, ev.Content.Relates.Key})
			}
			if ev.Type == "m.room.message" && ev.Content.Relates.Reply.EventID != "" {
				replies = append(replies, reply{ev.RoomID, ev.EventID, ev.Sender, ev.Content.Relates.Reply.EventID, ev.Content.Body})
			}
		}
		since = next
		if len(p.log) > logLen {
			close(p.logWait)
			p.logWait = make(chan struct{})
		}
		p.mu.Unlock()
		for _, a := range acts {
			p.onReaction(a.room, a.sender, a.target, a.key)
		}
		for _, r := range replies {
			p.onReply(r.room, r.id, r.sender, r.target, r.body)
		}
	}
}

// agentSyncE2EE answers an agent's sync from the decrypted log. The agent gets
// plain text and never a key; held messages are simply not in the answer.
func (p *proxy) agentSyncE2EE(w http.ResponseWriter, r *http.Request, agent string) {
	q := r.URL.Query()
	fresh := q.Get("since") == ""
	since, _ := strconv.Atoi(q.Get("since"))
	wait := 10 * time.Second
	if t, err := strconv.Atoi(q.Get("timeout")); err == nil && time.Duration(t)*time.Millisecond < wait {
		wait = time.Duration(t) * time.Millisecond
	}
	deadline := time.Now().Add(wait)
	for {
		p.mu.Lock()
		if since > len(p.log) {
			since = len(p.log) // the log is in memory: after a restart it starts again
		}
		ready := fresh || since < len(p.log) || len(p.st.Pending[agent]) > 0 || !time.Now().Before(deadline)
		if !ready {
			ch := p.logWait
			p.mu.Unlock()
			select {
			case <-ch:
			case <-time.After(time.Until(deadline)):
			}
			continue
		}
		join := map[string]any{}
		addEvent := func(roomID string, ev map[string]any) {
			delete(ev, "room_id")
			rm, _ := join[roomID].(map[string]any)
			if rm == nil {
				rm = map[string]any{"timeline": map[string]any{"events": []any{}}}
				join[roomID] = rm
			}
			tl := rm["timeline"].(map[string]any)
			tl["events"] = append(tl["events"].([]any), ev)
		}
		if !fresh {
			for _, raw := range p.log[since:] {
				var ev map[string]any
				if json.Unmarshal(raw, &ev) != nil {
					continue
				}
				roomID, _ := ev["room_id"].(string)
				if roomID == "" || !p.roomAllowed(agent, roomID) || !p.visibleToAgent(ev, agent) {
					continue
				}
				addEvent(roomID, ev)
			}
			for roomID, raws := range p.st.Pending[agent] {
				if !p.roomAllowed(agent, roomID) {
					continue
				}
				for _, raw := range raws {
					var ev map[string]any
					if json.Unmarshal(raw, &ev) != nil {
						continue
					}
					addEvent(roomID, ev)
					logJSON("message_delivered_after_approval", "agent", agent, "event_id", ev["event_id"])
				}
			}
			if len(p.st.Pending[agent]) > 0 {
				delete(p.st.Pending, agent)
				p.save()
			}
		}
		doc := map[string]any{
			"next_batch": strconv.Itoa(len(p.log)),
			"rooms":      map[string]any{"join": join},
		}
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(doc); err != nil {
			logJSON("agent_sync_write_failed", "agent", agent, "error", err.Error())
		}
		return
	}
}
