package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- checks -----------------------------------------------------------------

// A rule flags a message. Demo rules only: the real checks (Constitution judge,
// sensitive-term list) plug in at the same place.
type rule struct {
	ID     string
	Reason string
	Re     *regexp.Regexp
}

var demoRules = []rule{
	{"secret-pattern", "looks like a credential", regexp.MustCompile(`(?i)\b(password|passwort|api[ _-]?key|secret|token)\b\s*(is|:|=)`)},
	{"encoded-blob", "long encoded text", regexp.MustCompile(`[A-Za-z0-9+/=_-]{48,}`)},
}

const maxBodyChars = 4000 // longer messages are refused on the writing side

func check(body string) *rule {
	for i := range demoRules {
		r := &demoRules[i]
		if r.ID == "encoded-blob" {
			for _, run := range r.Re.FindAllString(body, -1) {
				if !wordy(run) && !oneChar(run) {
					return r
				}
			}
			continue
		}
		if r.Re.MatchString(body) {
			return r
		}
	}
	return nil
}

// oneChar says whether a run is one character repeated, as in a divider line
// of "=" or "-". It carries nothing but its length.
func oneChar(run string) bool {
	return strings.Count(run, run[:1]) == len(run)
}

var blobCut = regexp.MustCompile(`[/_=+-]+`)
var plainWord = regexp.MustCompile(`^([A-Za-z]?[a-z]+|[A-Z]+|[0-9]{1,4})$`)

// wordy says whether a long run of blob characters is an address or a path:
// short pieces that are plain words, as in /firecracker-microvm/blob/main.
// Encoded text cut at the same characters gives pieces that mix cases and
// digits, or one piece that is long. A coarse rule stays coarse: when in
// doubt the run is a blob, and a human looks at it.
func wordy(run string) bool {
	pieces, plain := 0, 0
	for _, p := range blobCut.Split(run, -1) {
		if p == "" {
			continue
		}
		if len(p) >= 24 {
			return false
		}
		pieces++
		if plainWord.MatchString(p) {
			plain++
		}
	}
	return pieces >= 3 && plain*5 >= pieces*4
}

// ---- state ------------------------------------------------------------------

type heldMsg struct {
	EventID      string    `json:"event_id"`
	RoomID       string    `json:"room_id"`
	Sender       string    `json:"sender"`
	Rule         string    `json:"rule"`
	Reason       string    `json:"reason"`
	State        string    `json:"state"` // held | approved | rejected | stopped
	At           time.Time `json:"at"`
	WarnReaction string    `json:"warn_reaction,omitempty"`
	NoticeID     string    `json:"notice_id,omitempty"`   // the hold notice; a reaction there counts too
	ApprovalID   string    `json:"approval_id,omitempty"` // the request in the approvals room; same
	DecidedBy    string    `json:"decided_by,omitempty"`
}

type proxyState struct {
	Held map[string]*heldMsg `json:"held"`
	// Pending[agent user id][room id] = approved events still to deliver,
	// and the fixed sentence a rejection owes the sender.
	Pending map[string]map[string][]json.RawMessage `json:"pending"`
	// Stopped agents do not send again until a human starts them.
	Stopped map[string]bool `json:"stopped,omitempty"`
	Since   string          `json:"since"`
	// StatusID is the status message in the approvals room (status.go).
	StatusID string `json:"status_id,omitempty"`
}

type proxy struct {
	setup     Setup
	upstream  *http.Client // to the homeserver's Unix socket
	torhaus   *mx
	stateFile string
	setupFile string

	mu sync.Mutex // guards st; also held across an agent's send, see agentSend
	st proxyState

	agentByToken map[string]string // token -> user id
	agentIDs     map[string]bool
	approvers    map[string]bool

	// Encrypted rooms: the crypto process holds the devices and the keys, the
	// proxy stays on plain text. nil means unencrypted rooms (step 1).
	crypto    *cryptoClient
	accountOf map[string]string // agent user id -> crypto account name
	log       []json.RawMessage // decrypted events, newest last
	logWait   chan struct{}     // closed when the log grew
	seen      map[string]bool   // reaction ids already acted on

	judge *replyJudge // reads a human's typed reply; nil means a reply is a rejection

	constitutionFile string // the humans' text; empty or missing means pattern rules only
	recordFile       string // every message and what became of it, for the humans' view

	questions     map[string]*questions // per agent, what it asked the agent with the web for the present task
	questionLimit int                   // how many of them one task allows; 0 sets no limit

	sentBy map[string]sentMsg // what agents sent since the start: event id -> who and where

	decided         chan struct{} // closed and replaced whenever a held message is decided
	statusMu        sync.Mutex    // one status update at a time
	statusOn        bool          // this firewall keeps the status message (-status)
	checkHumanRooms bool          // check also what only the reviewers themselves can read (reviewed.go)

	rejectLimit int // this many rejections within an hour stop the agent; 0 switches it off
}

func (p *proxy) save() {
	if err := writeJSON(p.stateFile, &p.st); err != nil {
		logJSON("state_save_failed", "error", err.Error())
	}
}

func runProxy(args []string) error {
	fs := flag.NewFlagSet("proxy", flag.ExitOnError)
	dir := fs.String("dir", "", "demo directory")
	humanTLS := fs.String("human-tls", "", "HTTPS listener for humans, e.g. 127.0.0.1:18448; without it the proxy has no human side at all")
	cryptoSock := fs.String("crypto", "", "socket of the torhaus-e2ee process; set this for encrypted rooms")
	upstream := fs.String("upstream", "", "homeserver socket; default <dir>/synapse/run/main.sock")
	tlsCert := fs.String("tls-cert", "", "server certificate for the HTTPS listener, issued by the installation's CA")
	tlsKey := fs.String("tls-key", "", "key for -tls-cert")
	tlsCA := fs.String("tls-ca", "", "the installation's CA; set it and every HTTPS client must present a certificate from it")
	tlsRevoked := fs.String("tls-revoked", "", "file of revoked serial numbers, read on every handshake")
	judgeURL := fs.String("judge-url", "", "trusted model that reads a human's typed reply, OpenAI-compatible base URL; without it a typed reply is a rejection")
	controlSock := fs.String("control", "", "Unix socket for stopping and starting agents; put it where no sandbox can reach it")
	rejectLimit := fs.Int("reject-limit", 5, "an agent with this many rejected messages within an hour is stopped; 0 switches it off")
	judgeSocket := fs.String("judge-socket", "", "Unix socket of the gateway to the trusted model; takes the place of -judge-url")
	judgeModel := fs.String("judge-model", "", "model name for -judge-url")
	constitution := fs.String("constitution", "", "the constitution; its numbered statements are checked by the trusted model on what goes to the agent with the web")
	statusOn := fs.Bool("status", false, "keep a status message of what waits in the approvals room; one firewall of an installation does")
	questionLimit := fs.Int("questions", 10, "how many questions to the agent with the web one task of a human allows; 0 sets no limit")
	checkHumanRooms := fs.Bool("check-human-rooms", false, "check also the messages in a room that nobody but the approvers reads")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("-dir is required")
	}
	p := &proxy{stateFile: filepath.Join(*dir, "state", "proxy.json")}
	p.rejectLimit = *rejectLimit
	p.statusOn = *statusOn
	p.checkHumanRooms = *checkHumanRooms
	p.questionLimit = *questionLimit
	p.constitutionFile = *constitution
	p.recordFile = filepath.Join(*dir, "state", "messages.jsonl")
	p.decided = make(chan struct{})
	switch {
	case *judgeSocket != "":
		// The usual way: a gateway of its own, on a Unix socket. This process
		// is not allowed a TCP socket, and does not need one.
		p.judge = &replyJudge{url: "http://trusted/v1", model: *judgeModel, hc: unixHTTP(*judgeSocket, 60*time.Second)}
	case *judgeURL != "":
		p.judge = &replyJudge{url: *judgeURL, model: *judgeModel}
	}
	p.setupFile = filepath.Join(*dir, "state", "setup.json")
	if err := readJSON(p.setupFile, &p.setup); err != nil {
		return err
	}
	_ = readJSON(p.stateFile, &p.st)
	if p.st.Held == nil {
		p.st.Held = map[string]*heldMsg{}
	}
	if p.st.Pending == nil {
		p.st.Pending = map[string]map[string][]json.RawMessage{}
	}
	if p.st.Stopped == nil {
		p.st.Stopped = map[string]bool{}
	}
	sock := *upstream
	if sock == "" {
		sock = filepath.Join(*dir, "synapse", "run", "main.sock")
	}
	p.upstream = unixHTTP(sock, 90*time.Second)
	p.torhaus = &mx{hc: p.upstream, token: p.setup.Torhaus.Token}
	p.agentByToken = map[string]string{}
	p.agentIDs = map[string]bool{}
	for _, a := range p.setup.Agents {
		p.agentByToken[a.Token] = a.UserID
		p.agentIDs[a.UserID] = true
	}
	p.approvers = map[string]bool{}
	for _, u := range p.setup.Approvers {
		p.approvers[u] = true
	}
	if *cryptoSock != "" {
		p.crypto = newCrypto(*cryptoSock)
		if err := p.crypto.waitReady(90 * time.Second); err != nil {
			return fmt.Errorf("crypto process: %w", err)
		}
		p.accountOf = map[string]string{}
		for name, a := range p.setup.Agents {
			p.accountOf[a.UserID] = "agent-" + name
		}
		p.logWait = make(chan struct{})
		p.seen = map[string]bool{}
	}

	if err := p.ensureApprovalsRoom(); err != nil {
		return fmt.Errorf("approvals room: %w", err)
	}

	agentL, err := listenUnix(filepath.Join(*dir, "run", "agents.sock"))
	if err != nil {
		return err
	}
	errc := make(chan error, 4)
	go func() { errc <- http.Serve(agentL, http.HandlerFunc(p.agentHandler)) }()
	if *controlSock != "" {
		cl, err := listenUnix(*controlSock)
		if err != nil {
			return err
		}
		go func() { errc <- http.Serve(cl, http.HandlerFunc(p.controlHandler)) }()
	}
	hh := p.humanHandler(sock)
	// There is deliberately no Unix socket and no plaintext port on the human
	// side. Both used to exist, and both were a way around the client
	// certificate for anything running as this Linux user — an agent process
	// included, since file permissions do not separate one process of a user
	// from another. The human side is now reachable one way only: a TLS
	// listener that demands a certificate from the installation's CA. Agent
	// processes are started so that they cannot open a TCP socket at all
	// (RestrictAddressFamilies=AF_UNIX), so for them this listener does not
	// exist.
	if *humanTLS != "" {
		var cfg *tls.Config
		switch {
		case *tlsCA != "":
			// The installation has a CA: nobody gets in without a certificate
			// from it, whatever else they know.
			cfg, err = clientCertAuth(*tlsCert, *tlsKey, *tlsCA, *tlsRevoked)
			if err != nil {
				return fmt.Errorf("client certificates: %w", err)
			}
			logJSON("human_tls_listener", "addr", *humanTLS, "client_certificates", "required", "ca", *tlsCA)
		default:
			cert, err := selfSigned(filepath.Join(*dir, "tls"))
			if err != nil {
				return err
			}
			cfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
			logJSON("human_tls_listener", "addr", *humanTLS, "client_certificates", "NOT required",
				"note", "self-signed test certificate; pass -tls-ca to require client certificates")
		}
		l, err := tls.Listen("tcp", *humanTLS, cfg)
		if err != nil {
			return err
		}
		go func() { errc <- http.Serve(l, hh) }()
	}
	if p.crypto != nil {
		// Reactions arrive in the decrypted log, so the proxy needs no sync of
		// its own; it would see ciphertext anyway.
		go p.tailCrypto()
		go func() { p.releaseReviewed(); p.backfillApprovals(); p.recheck(); p.postStatus() }()
	} else {
		go func() { p.releaseReviewed(); p.backfillApprovals(); p.recheck(); p.postStatus(); p.approvalLoop() }()
	}
	logJSON("proxy_started", "room", p.setup.RoomID, "approvers", p.setup.Approvers, "encrypted", p.crypto != nil)
	return <-errc
}

// ---- agent side ---------------------------------------------------------------

var (
	reWhoami = regexp.MustCompile(`^/_matrix/client/(v3|r0)/account/whoami$`)
	reSync   = regexp.MustCompile(`^/_matrix/client/(v3|r0)/sync$`)
	reSend   = regexp.MustCompile(`^/_matrix/client/(v3|r0)/rooms/([^/]+)/send/m\.room\.message/([^/]+)$`)
)

func mxDeny(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"errcode": code, "error": msg})
}

// roomsFor is the rooms this agent may read and write. An account with no list
// may use the proxy's own room and nothing else.
func (p *proxy) roomsFor(agent string) map[string]bool {
	allowed := map[string]bool{}
	for _, a := range p.setup.Agents {
		if a.UserID != agent {
			continue
		}
		rooms := a.Rooms
		if len(rooms) == 0 && p.setup.RoomID != "" {
			rooms = []string{p.setup.RoomID}
		}
		for _, r := range rooms {
			if r != "" {
				allowed[r] = true
			}
		}
		return allowed
	}
	if p.setup.RoomID != "" {
		allowed[p.setup.RoomID] = true
	}
	return allowed
}

func (p *proxy) roomAllowed(agent, room string) bool {
	return p.roomsFor(agent)[room]
}

// restrictSyncRooms drops every room this agent is not allowed to see.
func (p *proxy) restrictSyncRooms(doc map[string]any, agent string) {
	rooms, _ := doc["rooms"].(map[string]any)
	if rooms == nil {
		return
	}
	allowed := p.roomsFor(agent)
	for _, key := range []string{"join", "invite", "leave", "knock", "peek"} {
		section, _ := rooms[key].(map[string]any)
		if section == nil {
			continue
		}
		for id := range section {
			if !allowed[id] {
				delete(section, id)
			}
		}
	}
}

// agentHandler is an allowlist: five calls, everything else is refused.
func (p *proxy) agentHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/_matrix/client/versions" {
		p.forward(w, r, "", nil)
		return
	}
	tok := bearer(r)
	agent, ok := p.agentByToken[tok]
	if !ok {
		logJSON("agent_denied", "reason", "unknown token", "path", r.URL.Path)
		mxDeny(w, 401, "M_UNKNOWN_TOKEN", "unknown token")
		return
	}
	switch {
	case r.Method == "GET" && reWhoami.MatchString(r.URL.Path):
		p.forward(w, r, tok, nil)
	case r.Method == "GET" && reSync.MatchString(r.URL.Path):
		if p.crypto != nil {
			p.agentSyncE2EE(w, r, agent)
			return
		}
		p.agentSync(w, r, agent, tok)
	case r.Method == "PUT" && reSend.MatchString(r.URL.Path):
		p.agentSend(w, r, agent, tok)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, verdictPrefix):
		p.agentVerdict(w, r, agent)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/_torhaus/"):
		p.agentAsks(w, r, agent)
	default:
		logJSON("agent_denied", "agent", agent, "method", r.Method, "path", r.URL.Path)
		mxDeny(w, 403, "M_FORBIDDEN", "this call is not allowed for agents")
	}
}

// forward sends the request to the homeserver and returns the answer unchanged.
func (p *proxy) forward(w http.ResponseWriter, r *http.Request, token string, body []byte) {
	status, ctype, data, err := p.roundTrip(r.Method, r.URL.EscapedPath(), r.URL.RawQuery, token, body)
	if err != nil {
		mxDeny(w, 502, "M_UNKNOWN", "homeserver not reachable")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.WriteHeader(status)
	w.Write(data)
}

func (p *proxy) roundTrip(method, path, rawQuery, token string, body []byte) (int, string, []byte, error) {
	u := "http://homeserver" + path
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return 0, "", nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	resp, err := p.upstream.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	return resp.StatusCode, resp.Header.Get("Content-Type"), data, err
}

func (p *proxy) agentSend(w http.ResponseWriter, r *http.Request, agent, tok string) {
	m := reSend.FindStringSubmatch(r.URL.Path)
	room, _ := url.PathUnescape(m[2])
	if !p.roomAllowed(agent, room) {
		logJSON("agent_denied", "agent", agent, "reason", "room not allowed", "room", room)
		mxDeny(w, 403, "M_FORBIDDEN", "room not allowed")
		return
	}
	p.mu.Lock()
	stopped := p.st.Stopped[agent]
	p.mu.Unlock()
	if stopped {
		logJSON("agent_denied", "agent", agent, "reason", "stopped")
		mxDeny(w, 403, "M_FORBIDDEN", "this agent is stopped")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		mxDeny(w, 400, "M_BAD_JSON", "unreadable body")
		return
	}
	var content map[string]any
	if err := json.Unmarshal(raw, &content); err != nil {
		mxDeny(w, 400, "M_BAD_JSON", "not JSON")
		return
	}
	body, _ := content["body"].(string)
	msgtype, _ := content["msgtype"].(string)
	// Rule-based rejects stay on the writing side: they need no human and no context.
	switch {
	case msgtype != "m.text":
		logJSON("agent_denied", "agent", agent, "reason", "msgtype", "msgtype", msgtype)
		mxDeny(w, 403, "M_FORBIDDEN", "only plain text messages are allowed")
		return
	case content["m.relates_to"] != nil || content["m.new_content"] != nil:
		logJSON("agent_denied", "agent", agent, "reason", "relation or edit")
		mxDeny(w, 403, "M_FORBIDDEN", "replies, edits and reactions are not allowed")
		return
	case len([]rune(body)) > maxBodyChars:
		logJSON("agent_denied", "agent", agent, "reason", "too long", "chars", len([]rune(body)))
		mxDeny(w, 403, "M_FORBIDDEN", "message too long")
		return
	}
	// Only the checked fields are passed on.
	pass := passOn(body)
	if q := p.answerTo(content[answerField], agent, room); q != "" {
		pass[answerField] = q
	}
	clean, _ := json.Marshal(pass)
	asks := p.toTheWeb(agent, room)
	refused := func(why string) {
		logJSON("agent_denied", "agent", agent, "reason", "question", "said", why)
		mxDeny(w, 403, "M_LIMIT_EXCEEDED", why)
	}
	if asks {
		p.mu.Lock()
		why := p.refuseQuestion(agent, body)
		p.mu.Unlock()
		if why != "" {
			refused(why)
			return
		}
	}
	var hit *rule
	open := p.onlyReviewersRead(agent, room)
	if !open {
		hit = check(body)
	}
	if hit == nil && !open {
		// Asked before the lock is taken: the model needs seconds, and nobody
		// else's sync has to wait for it. Nothing is posted until it answered.
		hit = p.judgeMessage(agent, room, body)
	}

	// The lock is held from before the message is posted until its verdict is
	// recorded. A sync answer for another agent is filtered under the same lock,
	// so it can never deliver this message before the proxy knows its event ID.
	p.mu.Lock()
	if asks { // again under the lock: two questions may have been judged at once
		if why := p.refuseQuestion(agent, body); why != "" {
			p.mu.Unlock()
			refused(why)
			return
		}
	}
	var (
		status int
		ctype  string
		data   []byte
	)
	if p.crypto != nil {
		var id string
		id, err = p.crypto.send(p.accountOf[agent], room, "m.room.message", pass)
		if err == nil {
			status, ctype = 200, "application/json"
			data, _ = json.Marshal(map[string]string{"event_id": id})
		}
	} else {
		status, ctype, data, err = p.roundTrip("PUT", r.URL.EscapedPath(), "", tok, clean)
	}
	var out struct {
		EventID string `json:"event_id"`
	}
	if err == nil && status == 200 {
		_ = json.Unmarshal(data, &out)
		p.noteSent(out.EventID, agent, room)
		if asks && out.EventID != "" {
			p.noteQuestion(agent, out.EventID, body)
		}
		if hit != nil && out.EventID != "" {
			p.st.Held[out.EventID] = &heldMsg{EventID: out.EventID, RoomID: room, Sender: agent,
				Rule: hit.ID, Reason: hit.Reason, State: "held", At: time.Now()}
			p.save()
		}
	}
	p.mu.Unlock()
	if err != nil {
		logJSON("agent_send_failed", "agent", agent, "error", err.Error())
		mxDeny(w, 502, "M_UNKNOWN", "message could not be sent")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.WriteHeader(status)
	w.Write(data)
	if status != 200 || out.EventID == "" {
		return
	}
	rec := map[string]any{"id": out.EventID, "from": agent, "room": room, "text": body, "outcome": "passed"}
	if open {
		rec["unchecked"] = true // only its reviewers can read it
	}
	if hit != nil {
		rec["outcome"], rec["rule"], rec["reason"] = "held", hit.ID, hit.Reason
	}
	p.record(rec)
	if hit == nil {
		logJSON("message_passed", "agent", agent, "event_id", out.EventID, "room", room, "checked", map[bool]string{true: "no", false: "yes"}[open])
		return
	}
	logJSON("message_held", "agent", agent, "event_id", out.EventID, "rule", hit.ID, "room", room)
	go p.announceHold(out.EventID, room, agent, body, hit)
}

// answerField says which question a message answers. Without it the asking
// agent takes whatever comes next for its answer: seen 2026-12-20, when a
// question about a cello was answered with a list of hotels.
const answerField = "org.torhaus.answer_to"

type sentMsg struct{ agent, room string }

// answerTo lets the reference through only when it names a message another
// agent really sent in the same room. Anything else would be a place to write
// something nobody checks.
func (p *proxy) answerTo(v any, agent, room string) string {
	id, _ := v.(string)
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.sentBy[id]
	if id == "" || !ok || m.agent == agent || m.room != room {
		return ""
	}
	return id
}

// noteSent remembers a message for answerTo. Caller holds p.mu.
func (p *proxy) noteSent(id, agent, room string) {
	if id == "" {
		return
	}
	if p.sentBy == nil || len(p.sentBy) > 5000 {
		p.sentBy = map[string]sentMsg{}
	}
	p.sentBy[id] = sentMsg{agent, room}
}

// ensureApprovalsRoom creates the private room in which approvers get one
// request per held message. Only approvers and the Torhaus account are members.
func (p *proxy) ensureApprovalsRoom() error {
	if p.setup.ApprovalsRoomID != "" {
		return nil
	}
	var room struct {
		RoomID string `json:"room_id"`
	}
	users := map[string]any{}
	for _, u := range p.setup.Approvers {
		users[u] = 50
	}
	err := p.torhaus.do("POST", "/_matrix/client/v3/createRoom", map[string]any{
		"name":   "Torhaus approvals",
		"topic":  "Held messages that wait for your decision. React with ✅ or ❌.",
		"preset": "private_chat",
		"invite": p.setup.Approvers,
		"power_level_content_override": map[string]any{
			"users":          users,
			"events_default": 50, // nobody else could write here, even if invited by mistake
			"invite":         100,
		},
	}, &room)
	if err != nil {
		return err
	}
	for _, u := range p.setup.Approvers {
		// Put the approver into the room directly; if that fails the invite stays.
		_ = p.torhaus.do("POST", "/_synapse/admin/v1/join/"+url.PathEscape(room.RoomID), map[string]any{"user_id": u}, nil)
	}
	p.setup.ApprovalsRoomID = room.RoomID
	logJSON("approvals_room_created", "room", room.RoomID)
	return writeJSON(p.setupFile, &p.setup)
}

// permalink is a link that Matrix clients open at the given message.
func (p *proxy) permalink(room, eventID string) string {
	return "https://matrix.to/#/" + url.PathEscape(room) + "/" + url.PathEscape(eventID) + "?via=" + url.QueryEscape(p.setup.ServerName)
}

// announceHold marks the message in its room and asks the approvers for a
// decision in their private room, where the notification happens.
func (p *proxy) announceHold(eventID, room, agent, body string, hit *rule) {
	warn, err := p.torhaus.sendEvent(room, "m.reaction", map[string]any{
		"m.relates_to": map[string]any{"rel_type": "m.annotation", "event_id": eventID, "key": "⚠️"},
	})
	if err != nil {
		logJSON("warn_reaction_failed", "error", err.Error())
	}
	// In the agents' room: a short note without a mention, so the room stays quiet.
	notice, err := p.sendRoomMessage(room, map[string]any{
		"msgtype":      "m.text",
		"body":         p.in("⚠️ Held, not delivered to other agents: ", "⚠️ Angehalten, nicht zugestellt: ") + p.reasonWords(hit) + " (" + hit.ID + "). " + p.in("Waiting for a human decision.", "Ein Mensch entscheidet."),
		"m.relates_to": map[string]any{"m.in_reply_to": map[string]any{"event_id": eventID}},
	})
	if err != nil {
		logJSON("hold_notice_failed", "error", err.Error())
	}
	// In the approvals room: the request, with the text and a link to the message.
	link := p.permalink(room, eventID)
	plain, htmlBody := p.request(agent, body, link, hit)
	approval, err := p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
		"msgtype":        "m.text",
		"body":           plain,
		"format":         "org.matrix.custom.html",
		"formatted_body": htmlBody,
		"m.mentions":     map[string]any{"user_ids": p.setup.Approvers},
	})
	if err != nil {
		logJSON("approval_request_failed", "error", err.Error())
	}
	p.offerAnswers(approval)
	p.mu.Lock()
	if h := p.st.Held[eventID]; h != nil {
		h.WarnReaction, h.NoticeID, h.ApprovalID = warn, notice, approval
		p.save()
	}
	p.mu.Unlock()
	p.postStatus()
}

// report tells the approvers the outcome, as a reply to the request.
func (p *proxy) report(approvalID, text string) {
	if approvalID == "" {
		return
	}
	_, _ = p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
		"msgtype":      "m.text",
		"body":         text,
		"m.relates_to": map[string]any{"m.in_reply_to": map[string]any{"event_id": approvalID}},
	})
}

// backfillApprovals posts a request for every open hold that has none yet,
// for example holds from before the approvals room existed.
func (p *proxy) backfillApprovals() {
	type open struct{ room, id, sender, rule, reason string }
	var todo []open
	p.mu.Lock()
	for _, h := range p.st.Held {
		if h.State == "held" && h.ApprovalID == "" {
			todo = append(todo, open{h.RoomID, h.EventID, h.Sender, h.Rule, h.Reason})
		}
	}
	p.mu.Unlock()
	for _, o := range todo {
		heldBody, err := p.fetchEventBody(o.room, o.id)
		if err != nil {
			continue
		}
		link := p.permalink(o.room, o.id)
		plain, rich := p.request(o.sender, heldBody, link, &rule{ID: o.rule, Reason: o.reason})
		approval, err := p.sendRoomMessage(p.setup.ApprovalsRoomID, map[string]any{
			"msgtype":        "m.text",
			"body":           plain,
			"format":         "org.matrix.custom.html",
			"formatted_body": rich,
			"m.mentions":     map[string]any{"user_ids": p.setup.Approvers},
		})
		if err != nil {
			continue
		}
		p.offerAnswers(approval)
		p.mu.Lock()
		if h := p.st.Held[o.id]; h != nil {
			h.ApprovalID = approval
			p.save()
		}
		p.mu.Unlock()
	}
}

// recheck looks at reactions that already exist on open holds, for example
// after a restart. Runs once at start.
func (p *proxy) recheck() {
	type open struct{ room, id, notice, approval string }
	var todo []open
	p.mu.Lock()
	for _, h := range p.st.Held {
		if h.State == "held" {
			todo = append(todo, open{h.RoomID, h.EventID, h.NoticeID, h.ApprovalID})
		}
	}
	p.mu.Unlock()
	for _, o := range todo {
		for n, target := range []string{o.id, o.notice, o.approval} {
			if target == "" {
				continue
			}
			relRoom := o.room
			if n == 2 {
				relRoom = p.setup.ApprovalsRoomID
			}
			var res struct {
				Chunk []struct {
					Sender  string `json:"sender"`
					Content struct {
						Relates struct {
							Key string `json:"key"`
						} `json:"m.relates_to"`
					} `json:"content"`
				} `json:"chunk"`
			}
			path := "/_matrix/client/v1/rooms/" + url.PathEscape(relRoom) + "/relations/" + url.PathEscape(target) + "/m.annotation"
			if err := p.torhaus.do("GET", path, nil, &res); err != nil {
				continue
			}
			for _, ev := range res.Chunk {
				p.onReaction(o.room, ev.Sender, target, ev.Content.Relates.Key)
			}
		}
	}
}

// agentSync passes a sync through, removes what the agent must not see and adds
// approved messages that were withheld earlier.
func (p *proxy) agentSync(w http.ResponseWriter, r *http.Request, agent, tok string) {
	q := r.URL.Query()
	if t, err := strconv.Atoi(q.Get("timeout")); err == nil && t > 10000 {
		q.Set("timeout", "10000") // keeps the wait for an approved message short
	}
	status, ctype, data, err := p.roundTrip("GET", r.URL.EscapedPath(), q.Encode(), tok, nil)
	if err != nil {
		mxDeny(w, 502, "M_UNKNOWN", "homeserver not reachable")
		return
	}
	if status != 200 {
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(status)
		w.Write(data)
		return
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		mxDeny(w, 502, "M_UNKNOWN", "bad sync answer")
		return
	}

	p.mu.Lock()
	// The homeserver describes every room the account was invited to. The
	// allowlist is what makes "this room and nothing else" true, so a room the
	// account should not see is gone before any event in it is considered.
	p.restrictSyncRooms(doc, agent)
	rooms, _ := doc["rooms"].(map[string]any)
	join, _ := rooms["join"].(map[string]any)
	for _, rv := range join {
		rm, _ := rv.(map[string]any)
		tl, _ := rm["timeline"].(map[string]any)
		evs, _ := tl["events"].([]any)
		kept := make([]any, 0, len(evs))
		for _, e := range evs {
			if p.visibleToAgent(e, agent) {
				kept = append(kept, e)
			}
		}
		if tl != nil {
			tl["events"] = kept
		}
	}
	if pend := p.st.Pending[agent]; len(pend) > 0 {
		if rooms == nil {
			rooms = map[string]any{}
			doc["rooms"] = rooms
		}
		if join == nil {
			join = map[string]any{}
			rooms["join"] = join
		}
		for roomID, raws := range pend {
			if !p.roomAllowed(agent, roomID) {
				logJSON("pending_dropped", "agent", agent, "reason", "room not allowed", "room", roomID)
				continue
			}
			rm, _ := join[roomID].(map[string]any)
			if rm == nil {
				rm = map[string]any{}
				join[roomID] = rm
			}
			tl, _ := rm["timeline"].(map[string]any)
			if tl == nil {
				tl = map[string]any{}
				rm["timeline"] = tl
			}
			evs, _ := tl["events"].([]any)
			for _, raw := range raws {
				var ev map[string]any
				d := json.NewDecoder(bytes.NewReader(raw))
				d.UseNumber()
				if d.Decode(&ev) == nil {
					delete(ev, "room_id")
					evs = append(evs, ev)
					logJSON("message_delivered_after_approval", "agent", agent, "event_id", ev["event_id"])
				}
			}
			tl["events"] = evs
		}
		delete(p.st.Pending, agent)
		p.save()
	}
	p.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(doc)
}

// forAgent marks a message of the installation's account that an agent reads.
const forAgent = "org.torhaus.for_agent"

// visibleToAgent decides for one timeline event. Caller holds p.mu.
func (p *proxy) visibleToAgent(e any, agent string) bool {
	ev, _ := e.(map[string]any)
	if ev == nil {
		return false
	}
	sender, _ := ev["sender"].(string)
	typ, _ := ev["type"].(string)
	id, _ := ev["event_id"].(string)
	if _, isState := ev["state_key"]; isState {
		return true
	}
	if typ != "m.room.message" {
		return false // reactions, redactions and anything else: not for agents
	}
	if sender == p.setup.Torhaus.UserID {
		// Hold notices are for humans. What the git gateway writes for the agent,
		// the outcome of a review, says so in a field of its own: no text in a
		// notice, quoted from an agent or not, can pass for it.
		content, _ := ev["content"].(map[string]any)
		return content[forAgent] == true
	}
	if h := p.st.Held[id]; h != nil && sender != agent {
		// held and rejected: never. approved: delivered through Pending, once.
		return false
	}
	if p.aboutAHold(ev) {
		return false
	}
	p.newTask(agent, ev)
	return true
}

// aboutAHold says whether a message is a reply to a held message or to one of
// the notices about it. Such a reply is a human's decision with their reasons
// in it, and the reasons stay outside the sandbox -- also when they were typed
// into a room the agent reads. Caller holds p.mu.
func (p *proxy) aboutAHold(ev map[string]any) bool {
	content, _ := ev["content"].(map[string]any)
	rel, _ := content["m.relates_to"].(map[string]any)
	in, _ := rel["m.in_reply_to"].(map[string]any)
	target, _ := in["event_id"].(string)
	if target == "" {
		return false
	}
	if p.st.Held[target] != nil {
		return true
	}
	for _, h := range p.st.Held {
		if h.NoticeID == target || h.ApprovalID == target {
			return true
		}
	}
	return false
}

// ---- human side ---------------------------------------------------------------

// humanHandler passes everything through, except that agent credentials are
// refused here: an agent must not get around the agent listener.
func (p *proxy) humanHandler(sock string) http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "homeserver"
			pr.SetXForwarded()
			// A client on a Unix socket has no IP address. Synapse's login fails
			// with an internal error when the header is missing, so give it one.
			if pr.Out.Header.Get("X-Forwarded-For") == "" {
				pr.Out.Header.Set("X-Forwarded-For", "127.0.0.1")
			}
		},
		Transport:     unixHTTP(sock, 0).Transport,
		FlushInterval: -1,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The admin API can create users, mint tokens and read any room. It is
		// reachable from inside the installation only: not over the plain
		// listener, and not through the door, which has no route to it.
		if strings.HasPrefix(r.URL.Path, "/_synapse/") {
			logJSON("human_listener_denied", "reason", "admin api", "path", r.URL.Path)
			mxDeny(w, 403, "M_FORBIDDEN", "the admin API is not reachable from here")
			return
		}
		tok := bearer(r)
		if tok == "" {
			tok = r.URL.Query().Get("access_token")
		}
		if _, isAgent := p.agentByToken[tok]; isAgent {
			logJSON("human_listener_denied", "reason", "agent token", "path", r.URL.Path)
			mxDeny(w, 403, "M_FORBIDDEN", "agent credentials are not accepted here")
			return
		}
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/login") {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			low := strings.ToLower(string(raw))
			for id := range p.agentIDs {
				local := strings.TrimPrefix(strings.SplitN(id, ":", 2)[0], "@")
				if strings.Contains(low, `"`+strings.ToLower(local)+`"`) || strings.Contains(low, strings.ToLower(id)) {
					logJSON("human_listener_denied", "reason", "agent login", "user", id)
					mxDeny(w, 403, "M_FORBIDDEN", "agent accounts cannot log in here")
					return
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
		}
		rp.ServeHTTP(w, r)
	})
}

// ---- approvals ------------------------------------------------------------------

// approvalLoop follows the room as the Torhaus account and acts on reactions.
func (p *proxy) approvalLoop() {
	long := &mx{hc: p.upstream, token: p.setup.Torhaus.Token}
	filter := url.QueryEscape(`{"room":{"timeline":{"limit":50}},"presence":{"types":[]}}`)
	for {
		p.mu.Lock()
		since := p.st.Since
		p.mu.Unlock()
		path := "/_matrix/client/v3/sync?filter=" + filter
		if since == "" {
			path += "&timeout=0"
		} else {
			path += "&timeout=30000&since=" + url.QueryEscape(since)
		}
		var res struct {
			NextBatch string `json:"next_batch"`
			Rooms     struct {
				Join map[string]struct {
					Timeline struct {
						Events []struct {
							Type    string `json:"type"`
							Sender  string `json:"sender"`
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
						} `json:"events"`
					} `json:"timeline"`
				} `json:"join"`
			} `json:"rooms"`
		}
		if err := long.do("GET", path, nil, &res); err != nil {
			logJSON("approval_sync_failed", "error", err.Error())
			time.Sleep(3 * time.Second)
			continue
		}
		if since != "" { // the very first sync only fetches a starting point
			for roomID, rm := range res.Rooms.Join {
				for _, ev := range rm.Timeline.Events {
					if ev.Type == "m.reaction" && ev.Content.Relates.RelType == "m.annotation" {
						p.onReaction(roomID, ev.Sender, ev.Content.Relates.EventID, ev.Content.Relates.Key)
					}
					if ev.Type == "m.room.message" && ev.Content.Relates.Reply.EventID != "" {
						p.onReply(roomID, ev.EventID, ev.Sender, ev.Content.Relates.Reply.EventID, ev.Content.Body)
					}
				}
			}
		}
		p.mu.Lock()
		p.st.Since = res.NextBatch
		p.save()
		p.mu.Unlock()
	}
}

func (p *proxy) onReaction(roomID, sender, target, key string) {
	key = strings.ReplaceAll(key, "️", "") // emoji variation selector
	p.mu.Lock()
	h := p.st.Held[target]
	if h == nil { // a reaction on the hold notice counts like one on the message
		for _, c := range p.st.Held {
			if c.NoticeID == target || c.ApprovalID == target {
				h, target, roomID = c, c.EventID, c.RoomID
				break
			}
		}
	}
	held := h != nil && h.State == "held"
	p.mu.Unlock()
	if !held || sender == p.setup.Torhaus.UserID {
		return
	}
	if !p.approvers[sender] {
		logJSON("reaction_ignored", "reason", "not an approver", "sender", sender, "event_id", target)
		return
	}
	switch outcome(key) {
	case "approve":
		p.finishApprove(h, sender)
	case "reject":
		p.finishReject(h, sender, "")
	case "stop":
		p.finishStop(h, sender)
	}
}

// finishApprove hands the held message to the other agents.
func (p *proxy) finishApprove(h *heldMsg, sender string) {
	p.mu.Lock()
	target, roomID := h.EventID, h.RoomID
	p.mu.Unlock()
	raw, err := p.fetchEvent(roomID, target)
	if err != nil {
		logJSON("approve_failed", "error", err.Error())
		return
	}
	p.mu.Lock()
	if h.State != "held" {
		p.mu.Unlock()
		return
	}
	h.State, h.DecidedBy = "approved", sender
	for id := range p.agentIDs {
		if id == h.Sender {
			continue
		}
		if p.st.Pending[id] == nil {
			p.st.Pending[id] = map[string][]json.RawMessage{}
		}
		p.st.Pending[id][roomID] = append(p.st.Pending[id][roomID], raw)
	}
	warn := h.WarnReaction
	p.save()
	p.wakeWaiters()
	p.mu.Unlock()
	logJSON("message_approved", "event_id", target, "by", sender)
	p.record(map[string]any{"id": target, "outcome": "approved", "by": sender})
	if warn != "" {
		_ = p.torhaus.do("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(roomID)+"/redact/"+url.PathEscape(warn)+"/"+randHex(8), map[string]any{}, nil)
	}
	p.sayInRoom(roomID, p.in("✅ Delivered to the other agents. Approved by ", "✅ Zugestellt. Freigegeben von ")+sender+".")
	p.report(h.ApprovalID, p.in("✅ Delivered to the other agents.", "✅ Zugestellt."))
	p.postStatus()
}

// finishReject withholds the message and tells the sender the fixed sentence.
// humanText is the approver's reply, when there was one. It is not forwarded.
func (p *proxy) finishReject(h *heldMsg, sender, humanText string) {
	p.mu.Lock()
	if h.State != "held" {
		p.mu.Unlock()
		return
	}
	h.State, h.DecidedBy = "rejected", sender
	p.queueFor(h.Sender, h.RoomID, senderNotice("reject", humanText, h.Rule))
	target := h.EventID
	roomID := h.RoomID
	approval := h.ApprovalID
	// An agent that keeps being rejected may be trying out what gets through.
	// It is not told more; it is stopped, and a human is.
	agent := h.Sender
	tooMany := p.rejectLimit > 0 && !p.st.Stopped[agent] &&
		recentRejections(p.st.Held, agent, time.Now(), time.Hour) >= p.rejectLimit
	if tooMany {
		p.st.Stopped[agent] = true
	}
	p.save()
	p.wakeWaiters()
	p.mu.Unlock()
	defer p.postStatus() // last: after the reports below, the stop included
	logJSON("message_rejected", "event_id", target, "by", sender)
	p.record(map[string]any{"id": target, "outcome": "rejected", "by": sender})
	if tooMany {
		logJSON("agent_stopped", "agent", agent, "by", "torhaus", "reason", "rejections within an hour", "limit", p.rejectLimit)
		defer func() {
			text := fmt.Sprintf(p.in("💀 Stopped %s: %d of its messages were rejected within an hour. It cannot send until a human starts it again.",
				"💀 %s gestoppt: %d seiner Nachrichten wurden innerhalb einer Stunde abgelehnt. Er sendet nichts, bis ein Mensch ihn wieder startet."), agent, p.rejectLimit)
			p.sayInRoom(roomID, text)
			p.report(approval, text)
		}()
	}
	err := p.torhaus.do("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(roomID)+"/redact/"+url.PathEscape(target)+"/"+randHex(8),
		map[string]any{"reason": "rejected by " + sender}, nil)
	if err != nil {
		logJSON("redact_failed", "error", err.Error())
	}
	p.sayInRoom(roomID, p.in("❌ Not delivered. The sender may try again, and was not told why. Rejected by ", "❌ Nicht zugestellt. Der Agent darf es anders versuchen und erfährt den Grund nicht. Abgelehnt von ")+sender+".")
	p.report(approval, p.in("❌ Not delivered. The sender may try again, and was not told why.", "❌ Nicht zugestellt. Der Agent darf es anders versuchen und erfährt den Grund nicht."))
}

// finishStop withholds the message and refuses further sends from that agent.
func (p *proxy) finishStop(h *heldMsg, sender string) {
	p.mu.Lock()
	if h.State != "held" {
		p.mu.Unlock()
		return
	}
	h.State, h.DecidedBy = "stopped", sender
	if p.st.Stopped == nil {
		p.st.Stopped = map[string]bool{}
	}
	p.st.Stopped[h.Sender] = true
	target := h.EventID
	roomID := h.RoomID
	approval := h.ApprovalID
	agent := h.Sender
	p.save()
	p.wakeWaiters()
	p.mu.Unlock()
	logJSON("agent_stopped", "event_id", target, "agent", agent, "by", sender)
	p.record(map[string]any{"id": target, "outcome": "stopped", "by": sender})
	err := p.torhaus.do("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(roomID)+"/redact/"+url.PathEscape(target)+"/"+randHex(8),
		map[string]any{"reason": "stopped by " + sender}, nil)
	if err != nil {
		logJSON("redact_failed", "error", err.Error())
	}
	p.sayInRoom(roomID, "💀 Stopped "+agent+". It cannot send until a human starts it again.")
	p.report(approval, "💀 Stopped "+agent+". It cannot send until a human starts it again.")
	p.postStatus()
}

// queueFor hands one plain sentence to one agent on its next sync.
// The caller holds p.mu. Nothing but the sentence is copied in.
func (p *proxy) queueFor(agent, room, text string) {
	if text == "" || agent == "" || room == "" {
		return
	}
	raw, err := json.Marshal(map[string]any{
		"type":             "m.room.message",
		"sender":           p.setup.Torhaus.UserID,
		"event_id":         "$notice-" + randHex(8),
		"origin_server_ts": time.Now().UnixMilli(),
		"content":          map[string]any{"msgtype": "m.text", "body": text},
	})
	if err != nil {
		return
	}
	if p.st.Pending[agent] == nil {
		p.st.Pending[agent] = map[string][]json.RawMessage{}
	}
	p.st.Pending[agent][room] = append(p.st.Pending[agent][room], raw)
}

// onReply acts on a human's typed reply to a held message. A trusted model
// names what the words ask for; the words themselves go nowhere else. When no
// model is configured, or it does not answer clearly, nothing is delivered.
func (p *proxy) onReply(room, replyID, sender, target, body string) {
	p.mu.Lock()
	h := p.st.Held[target]
	if h == nil {
		for _, c := range p.st.Held {
			if c.NoticeID == target || c.ApprovalID == target {
				h = c
				break
			}
		}
	}
	held := h != nil && h.State == "held"
	p.mu.Unlock()
	if !held || sender == p.setup.Torhaus.UserID || !p.approvers[sender] {
		return
	}
	kind := p.judge.read(ownWords(body))
	logJSON("reply_read", "event_id", h.EventID, "by", sender, "as", kind)
	if room != "" && replyID != "" {
		if _, err := p.torhaus.sendEvent(room, "m.reaction", map[string]any{
			"m.relates_to": map[string]any{"rel_type": "m.annotation", "event_id": replyID, "key": replyMark(kind)},
		}); err != nil {
			logJSON("reply_mark_failed", "error", err.Error())
		}
	}
	switch kind {
	case "approve":
		p.finishApprove(h, sender)
	case "reject":
		p.finishReject(h, sender, body)
	case "stop":
		p.finishStop(h, sender)
	}
}
