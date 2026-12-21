package main

import (
	"html"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The status message in the approvals room: what waits for a human, oldest
// first, with a link to each request and to the message in its room. It is
// brought up to date after every change. While it is the last message in the
// room it is edited; when something was said after it, a new one is posted
// and the old one says that it was replaced. Decided 2026-12-21: held
// messages were hard to find in Matrix.

type openHold struct {
	ID       string `json:"id"`
	Agent    string `json:"agent"` // the agent's name in the installation
	To       string `json:"to"`    // the other agent's name, or "human"
	Room     string `json:"room"`
	Rule     string `json:"rule"`
	Reason   string `json:"reason"`
	At       string `json:"at"`
	Text     string `json:"text,omitempty"`
	Request  string `json:"request_link,omitempty"`
	Message  string `json:"message_link"`
	approval string
	at       time.Time
}

func (p *proxy) agentName(uid string) string {
	for name, a := range p.setup.Agents {
		if a.UserID == uid {
			return name
		}
	}
	return uid
}

// openHolds lists what waits, oldest first. The caller does not hold p.mu.
func (p *proxy) openHolds() []openHold {
	p.mu.Lock()
	var out []openHold
	for _, h := range p.st.Held {
		if h.State != "held" {
			continue
		}
		o := openHold{ID: h.EventID, Agent: p.agentName(h.Sender), To: "human", Room: h.RoomID, Rule: h.Rule, Reason: h.Reason,
			At: h.At.Format(time.RFC3339), Message: p.permalink(h.RoomID, h.EventID), approval: h.ApprovalID, at: h.At}
		if h.ApprovalID != "" {
			o.Request = p.permalink(p.setup.ApprovalsRoomID, h.ApprovalID)
		}
		out = append(out, o)
	}
	p.mu.Unlock()
	// Whom it was meant for: a room the sender shares with another agent.
	for i := range out {
		for name, a := range p.setup.Agents {
			if a.UserID != "" && name != out[i].Agent && p.roomsFor(a.UserID)[out[i].Room] {
				out[i].To = name
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

func (p *proxy) statusWords(list []openHold) (plain, rich string) {
	if len(list) == 0 {
		s := p.in("✅ Status: 0 messages wait for a decision.", "✅ Stand: 0 Nachrichten warten auf eine Entscheidung.")
		return s, html.EscapeString(s)
	}
	head := p.in("⏳ Status: "+strconv.Itoa(len(list))+" messages wait for a decision, the oldest first.",
		"⏳ Stand: "+strconv.Itoa(len(list))+" Nachrichten warten auf eine Entscheidung, die älteste zuerst.")
	if len(list) == 1 {
		head = p.in("⏳ Status: 1 message waits for a decision.", "⏳ Stand: 1 Nachricht wartet auf eine Entscheidung.")
	}
	req, msg := p.in("request", "Anfrage"), p.in("message", "Nachricht")
	var b, r strings.Builder
	b.WriteString(head + "\n")
	r.WriteString("<b>" + html.EscapeString(head) + "</b><ol>")
	for _, o := range list {
		when := o.at.Local().Format("02.01. 15:04")
		why := strings.SplitN(p.reasonWords(&rule{ID: o.Rule, Reason: o.Reason}), "\n", 2)
		reason := why[len(why)-1]
		if len([]rune(reason)) > 90 {
			reason = string([]rune(reason)[:90]) + "…"
		}
		line := when + " · " + o.Agent + " → " + o.To + " · " + reason
		b.WriteString("- " + line)
		r.WriteString("<li>" + html.EscapeString(line) + " · ")
		if o.Request != "" {
			b.WriteString(" · " + req + ": " + o.Request)
			r.WriteString(`<a href="` + html.EscapeString(o.Request) + `">` + req + "</a> · ")
		}
		b.WriteString(" · " + msg + ": " + o.Message + "\n")
		r.WriteString(`<a href="` + html.EscapeString(o.Message) + `">` + msg + "</a></li>")
	}
	r.WriteString("</ol>")
	return strings.TrimRight(b.String(), "\n"), r.String()
}

// lastMessageID is the newest message of the approvals room; edits,
// reactions and redactions do not count as messages.
func (p *proxy) lastMessageID() string {
	var res struct {
		Chunk []struct {
			EventID string `json:"event_id"`
			Type    string `json:"type"`
			Content struct {
				Relates struct {
					RelType string `json:"rel_type"`
				} `json:"m.relates_to"`
			} `json:"content"`
		} `json:"chunk"`
	}
	path := "/_matrix/client/v3/rooms/" + url.PathEscape(p.setup.ApprovalsRoomID) + "/messages?dir=b&limit=30"
	if err := p.torhaus.do("GET", path, nil, &res); err != nil {
		return ""
	}
	for _, ev := range res.Chunk {
		if (ev.Type == "m.room.message" || ev.Type == "m.room.encrypted") && ev.Content.Relates.RelType != "m.replace" {
			return ev.EventID
		}
	}
	return ""
}

func (p *proxy) editMessage(id, plain, rich string) error {
	_, err := p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
		"msgtype": "m.notice", "body": "* " + plain,
		"m.new_content": map[string]any{"msgtype": "m.notice", "body": plain, "format": "org.matrix.custom.html", "formatted_body": rich},
		"m.relates_to":  map[string]any{"rel_type": "m.replace", "event_id": id},
	})
	return err
}

// postStatus brings the status message up to date.
func (p *proxy) postStatus() {
	if !p.statusOn || p.setup.ApprovalsRoomID == "" || p.torhaus == nil {
		return
	}
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	plain, rich := p.statusWords(p.openHolds())
	p.mu.Lock()
	old := p.st.StatusID
	p.mu.Unlock()
	if old != "" && p.lastMessageID() == old {
		if err := p.editMessage(old, plain, rich); err != nil {
			logJSON("status_edit_failed", "error", err.Error())
		}
		return
	}
	id, err := p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
		"msgtype": "m.notice", "body": plain, "format": "org.matrix.custom.html", "formatted_body": rich,
	})
	if err != nil {
		logJSON("status_post_failed", "error", err.Error())
		return
	}
	p.mu.Lock()
	p.st.StatusID = id
	p.save()
	p.mu.Unlock()
	if old != "" {
		gone := p.in("⏩ Replaced: the current status is further down.", "⏩ Ersetzt: der aktuelle Stand steht weiter unten.")
		_ = p.editMessage(old, gone, html.EscapeString(gone))
	}
}
