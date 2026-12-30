package main

import "net/url"

// Decided 2026-12-30: what only its reviewers can read is not held. A human
// who approves a message has to read it first, so holding it back from the
// same human protects nobody, and the wait costs a decision each time.

// onlyReviewersRead says whether nobody but the approvers (and Torhaus itself)
// can read what this agent writes in the room. Asked for every message: an
// invitation counts from the next one on. No answer means no.
func (p *proxy) onlyReviewersRead(agent, room string) bool {
	if p.checkHumanRooms || p.torhaus == nil {
		return false
	}
	for id := range p.agentIDs {
		if id != agent && p.roomAllowed(id, room) {
			return false
		}
	}
	var res struct {
		Chunk []struct {
			Who     string `json:"state_key"`
			Content struct {
				Membership string `json:"membership"`
			} `json:"content"`
		} `json:"chunk"`
	}
	if err := p.torhaus.do("GET", "/_matrix/client/v3/rooms/"+url.PathEscape(room)+"/members", nil, &res); err != nil {
		logJSON("members_unknown", "room", room, "error", err.Error())
		return false
	}
	reviewer := false
	for _, m := range res.Chunk {
		if m.Content.Membership != "join" && m.Content.Membership != "invite" {
			continue
		}
		switch {
		case p.approvers[m.Who]:
			reviewer = true
		case m.Who == agent || m.Who == p.setup.Torhaus.UserID:
		default:
			return false // somebody reads along who may not decide
		}
	}
	return reviewer
}

// releaseReviewed ends the wait of messages held before the rule above, or
// before a room had only its reviewers left. Runs once at start.
func (p *proxy) releaseReviewed() {
	p.mu.Lock()
	var waiting []*heldMsg
	for _, h := range p.st.Held {
		if h.State == "held" {
			waiting = append(waiting, h)
		}
	}
	p.mu.Unlock()
	for _, h := range waiting {
		if !p.onlyReviewersRead(h.Sender, h.RoomID) {
			continue
		}
		p.mu.Lock()
		if h.State != "held" {
			p.mu.Unlock()
			continue
		}
		h.State, h.DecidedBy = "approved", p.setup.Torhaus.UserID
		warn := h.WarnReaction
		p.save()
		p.wakeWaiters()
		p.mu.Unlock()
		logJSON("message_approved", "event_id", h.EventID, "by", "torhaus", "reason", "only its reviewers read the room")
		p.record(map[string]any{"id": h.EventID, "outcome": "approved", "by": "torhaus"})
		if warn != "" {
			_ = p.torhaus.do("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(h.RoomID)+"/redact/"+url.PathEscape(warn)+"/"+randHex(8), map[string]any{}, nil)
		}
		p.report(h.ApprovalID, p.in("✅ This one no longer waits: nobody but the reviewers reads that room, and messages there are not checked any more.",
			"✅ Diese Nachricht wartet nicht mehr: Diesen Raum lesen nur die, die entscheiden, und Nachrichten dort werden nicht mehr geprüft."))
	}
}

// offerAnswers puts both answers under a request, so that a tap decides.
// They are Torhaus's own reactions, which decide nothing (onReaction).
func (p *proxy) offerAnswers(request string) {
	if request == "" {
		return
	}
	for _, key := range []string{"✅", "❌"} {
		if _, err := p.torhaus.sendEvent(p.setup.ApprovalsRoomID, "m.reaction", map[string]any{
			"m.relates_to": map[string]any{"rel_type": "m.annotation", "event_id": request, "key": key},
		}); err != nil {
			logJSON("offer_answers_failed", "error", err.Error())
			return
		}
	}
}
