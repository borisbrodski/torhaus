package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The conversation about a push. A human writes on the review server; the
// agent hears it in its room, in one message, after the human has been quiet
// for a while. It answers through this gateway with a command of three words.
// The agent never sees the review server itself: it holds no login there, and
// the gateway decides what it may read and write.

// thread is one pull request, as far as the agent has been told about it.
type thread struct {
	Remote  string    `json:"remote"`
	No      int       `json:"no"`
	Branch  string    `json:"branch"`
	Push    int       `json:"push"`    // the newest push shown there
	Seen    int64     `json:"seen"`    // the last event read
	SeenAt  time.Time `json:"seen_at"` // and when it happened
	Last    time.Time `json:"last"`    // when a human last did something there
	Waiting []comment `json:"waiting"` // written by a human, not told yet
	Outcome []string  `json:"outcome"` // decided, not told yet
}

func (t *thread) id() string { return fmt.Sprintf("%s#%d", t.Remote, t.No) }

// A thread is listened to for this long after the last thing that happened.
const listenFor = 14 * 24 * time.Hour

func (g *gateway) threadsFile() string { return filepath.Join(g.dir, "threads.json") }

// threads changes the list of threads under its lock, and keeps it.
func (g *gateway) threads(f func(all map[string]*thread)) {
	g.talkMu.Lock()
	defer g.talkMu.Unlock()
	all := map[string]*thread{}
	b, err := os.ReadFile(g.threadsFile())
	if err == nil {
		_ = json.Unmarshal(b, &all)
	}
	f(all)
	now, _ := json.MarshalIndent(all, "", "  ")
	if string(now) == string(b) {
		return
	}
	tmp := g.threadsFile() + ".tmp"
	err = os.WriteFile(tmp, now, 0o600)
	if err == nil {
		err = os.Rename(tmp, g.threadsFile())
	}
	if err != nil {
		logJSON("threads_not_kept", "error", err.Error())
	}
}

type event struct {
	ID     int64     `json:"id"`
	Type   string    `json:"type"`
	Body   string    `json:"body"`
	At     time.Time `json:"created_at"`
	Review int64     `json:"review_id"`
	User   struct {
		Login string `json:"login"`
	} `json:"user"`
}

type lineComment struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
	Line int    `json:"position"`
	Old  int    `json:"original_position"`
	Body string `json:"body"`
}

func (l *lineComment) line() int {
	if l.Line == 0 {
		return l.Old
	}
	return l.Line
}

// events is what happened on a pull request since a time, oldest first.
func (f *forge) events(remote string, no int, since time.Time) ([]event, error) {
	path := fmt.Sprintf("%s/issues/%d/timeline?limit=50", f.repo(remote), no)
	if !since.IsZero() {
		path += "&since=" + url.QueryEscape(since.UTC().Format(time.RFC3339))
	}
	var out []event
	for page := 1; page <= 20; page++ {
		var some []event
		if err := f.call("GET", path+"&page="+strconv.Itoa(page), nil, &some); err != nil {
			return nil, err
		}
		out = append(out, some...)
		if len(some) < 50 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *forge) linesOf(remote string, no int, review int64) ([]lineComment, error) {
	var out []lineComment
	err := f.call("GET", fmt.Sprintf("%s/pulls/%d/reviews/%d/comments", f.repo(remote), no, review), nil, &out)
	return out, err
}

// ours says whether an account there is the installation's own.
func (f *forge) ours(login string) bool { return login == f.owner || login == agentAccount }

// said turns an event into the words in it: a remark, or a review with its lines.
func (f *forge) said(remote string, no int, e event) ([]comment, error) {
	var out []comment
	switch e.Type {
	case "comment":
		if s := strings.TrimSpace(e.Body); s != "" {
			out = append(out, comment{ID: e.ID, By: e.User.Login, Text: s})
		}
	case "review":
		if s := strings.TrimSpace(e.Body); s != "" {
			out = append(out, comment{ID: e.ID, By: e.User.Login, Text: s})
		}
		ls, err := f.linesOf(remote, no, e.Review)
		if err != nil {
			return nil, err
		}
		for _, l := range ls {
			out = append(out, comment{ID: l.ID, By: e.User.Login, File: l.Path, Line: l.line(), Text: strings.TrimSpace(l.Body)})
		}
	}
	return out, nil
}

// listen collects what humans did on the pull requests since the last look.
func (g *gateway) listen(all []*push) {
	f := g.forge
	g.threads(func(ts map[string]*thread) {
		for i := len(all) - 1; i >= 0; i-- { // oldest first, so the newest push wins
			p := all[i]
			if p.ReviewNo == 0 || !p.open() {
				continue
			}
			t := &thread{Remote: p.Remote, No: p.ReviewNo}
			if old := ts[t.id()]; old != nil {
				t = old
			} else {
				t.SeenAt = g.lastDecision(all, p)
				t.Last = p.Created
				ts[t.id()] = t
			}
			t.Branch, t.Push = p.Branch, p.ID
		}
		for id, t := range ts {
			quiet := t.Last
			if p, err := g.pushes.get(t.Push); err == nil && p.Updated.After(quiet) {
				quiet = p.Updated
			}
			if time.Since(quiet) > listenFor && len(t.Waiting)+len(t.Outcome) == 0 {
				continue
			}
			es, err := f.events(t.Remote, t.No, t.SeenAt)
			if err != nil {
				var fe *forgeError
				if errors.As(err, &fe) && fe.code == 404 {
					delete(ts, id) // the review server was set up again
				}
				continue
			}
			for _, e := range es {
				if e.ID <= t.Seen || (t.Seen == 0 && !e.At.After(t.SeenAt)) {
					continue
				}
				if !f.ours(e.User.Login) {
					words, err := f.said(t.Remote, t.No, e)
					if err != nil {
						break // the next look reads it
					}
					t.Waiting = append(t.Waiting, words...)
					switch e.Type {
					case "comment", "review", "close", "reopen", "merge_pull":
						t.Last = time.Now().UTC()
					}
				}
				t.Seen, t.SeenAt = e.ID, e.At
			}
		}
	})
}

// outcome keeps a decision for the agent, next to the words that belong to it.
// It is told at once when there is nothing to add; a refusal waits like a
// remark does, because the reason often follows it.
func (g *gateway) outcome(p *push, text string) {
	g.threads(func(ts map[string]*thread) {
		t := &thread{Remote: p.Remote, No: p.ReviewNo, Branch: p.Branch, Push: p.ID}
		if old := ts[t.id()]; old != nil {
			t = old
		} else {
			ts[t.id()] = t
		}
		if p.Status == "pushed" && len(t.Waiting) == 0 && len(t.Outcome) == 0 {
			// Nothing to do and nobody said a word: a message would be a task,
			// and its answer would bury the report the human is looking for.
			logJSON("agent_not_bothered", "review", t.id(), "push", strconv.Itoa(p.ID))
			return
		}
		t.Outcome = append(t.Outcome, text)
		if p.Status == "refused" {
			t.Last = time.Now().UTC()
		} else if len(t.Waiting) == 0 {
			t.Last = time.Time{}
		}
	})
}

// add puts words said elsewhere, on the admin page, to a push's conversation.
func (g *gateway) addWords(p *push, c comment) {
	g.threads(func(ts map[string]*thread) {
		if t := ts[fmt.Sprintf("%s#%d", p.Remote, p.ReviewNo)]; t != nil {
			t.Waiting = append(t.Waiting, c)
		}
	})
}

// deliver tells the agent what waited long enough.
func (g *gateway) deliver() {
	a := g.conf.Review.Agent
	g.threads(func(ts map[string]*thread) {
		for _, t := range ts {
			if len(t.Outcome) == 0 && (len(t.Waiting) == 0 || a.Notify == "decisions") {
				continue
			}
			if time.Since(t.Last) < a.wait() {
				continue
			}
			if err := g.notify(t.message(a)); err != nil {
				logJSON("agent_not_told", "review", t.id(), "error", err.Error())
				continue
			}
			logJSON("agent_told", "review", t.id(), "comments", strconv.Itoa(len(t.Waiting)), "decided", strconv.FormatBool(len(t.Outcome) > 0))
			if n := len(t.Waiting); n > 0 {
				g.tellHumans(news{Text: "The agent was told your " + count(n, "comment") + ".", Remote: t.Remote, No: t.No, Quiet: true})
			}
			t.Waiting, t.Outcome = nil, nil
		}
	})
}

// message is what the agent reads in its room, and its task.
func (t *thread) message(a agentConfig) string {
	var b strings.Builder
	b.WriteString("🔁 ")
	if len(t.Outcome) > 0 {
		b.WriteString(strings.Join(t.Outcome, "\n"))
	} else {
		fmt.Fprintf(&b, "Push #%d to %s %s got %s. It is still held; nothing is decided.", t.Push, t.Remote, t.Branch, count(len(t.Waiting), "comment"))
	}
	for _, c := range t.Waiting {
		b.WriteString("\n" + c.said())
	}
	if len(t.Waiting) > 0 {
		fmt.Fprintf(&b, "\n\nThis is review %s.", t.id())
		if a.reply() {
			fmt.Fprintf(&b, " Answer what asks for an answer: torhaus-review reply '%s' --to c<number> \"text\".", t.id())
		}
		b.WriteString(" If something has to change, commit it and push again; it comes into the same review.")
	}
	return b.String()
}

func (c comment) said() string {
	where := c.By
	if c.ID > 0 {
		where = fmt.Sprintf("[c%d] %s", c.ID, c.By)
	}
	if c.File != "" {
		where += " (" + c.File
		if c.Line > 0 {
			where += ":" + strconv.Itoa(c.Line)
		}
		where += ")"
	}
	return where + ": " + c.Text
}

// ---- the agent's side ---------------------------------------------------------

const agentAccount = "torhaus-agent"

const (
	longestReply  = 4000
	repliesAnHour = 30
)

var threadID = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)#([0-9]{1,9})$`)

func (g *gateway) thread(id string) *thread {
	var t *thread
	g.threads(func(ts map[string]*thread) {
		if x := ts[id]; x != nil && threadID.MatchString(id) {
			c := *x
			t = &c
		}
	})
	return t
}

func sayNo(w http.ResponseWriter, code int, why string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": why})
}

// agentReviews answers the sandbox: which reviews there are, what was said in
// one, and a reply. Nothing else of the review server can be reached from there.
func (g *gateway) agentReviews(w http.ResponseWriter, r *http.Request) {
	if g.forge == nil {
		sayNo(w, http.StatusNotFound, "this installation has no review server; what a reviewer says comes into your room")
		return
	}
	what := strings.TrimPrefix(r.URL.Path, "/torhaus/reviews")
	switch {
	case what == "" && r.Method == http.MethodGet:
		type view struct {
			ID     string `json:"id"`
			Branch string `json:"branch"`
			Push   int    `json:"push"`
			Status string `json:"status"`
		}
		out := []view{}
		g.threads(func(ts map[string]*thread) {
			for id, t := range ts {
				if p, err := g.pushes.get(t.Push); err == nil {
					out = append(out, view{id, t.Branch, t.Push, p.Status})
				}
			}
		})
		sort.Slice(out, func(i, j int) bool { return out[i].Push > out[j].Push })
		writeJSON(w, map[string]any{"reviews": out})
	case what == "/show" && r.Method == http.MethodGet:
		t := g.thread(r.URL.Query().Get("id"))
		if t == nil {
			sayNo(w, http.StatusNotFound, "no such review; torhaus-review lists them")
			return
		}
		text, err := g.conversation(t)
		if err != nil {
			sayNo(w, http.StatusBadGateway, "the review server does not answer")
			return
		}
		writeJSON(w, map[string]string{"text": text})
	case what == "/reply" && r.Method == http.MethodPost:
		var in struct {
			ID   string `json:"id"`
			To   int64  `json:"to"`
			Text string `json:"text"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in) != nil {
			sayNo(w, http.StatusBadRequest, "not JSON")
			return
		}
		if code, err := g.reply(in.ID, in.To, strings.TrimSpace(in.Text)); err != nil {
			sayNo(w, code, err.Error())
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	default:
		sayNo(w, http.StatusNotFound, "no such command")
	}
}

// conversation is a review as text. What the trusted model remarked is left
// out: that is advice for the human, who passes on what matters.
func (g *gateway) conversation(t *thread) (string, error) {
	es, err := g.forge.events(t.Remote, t.No, time.Time{})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	p, err := g.pushes.get(t.Push)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "Review %s: push #%d for %s, %s, %s\n", t.id(), p.ID, p.Branch, count(len(p.Commits), "commit"), p.Status)
	for _, c := range p.Commits {
		fmt.Fprintf(&b, "  %.10s %s\n", c.SHA, c.Subject)
	}
	b.WriteString("\n")
	n := 0
	for _, e := range es {
		at := e.At.Local().Format("2006-01-02 15:04")
		if e.User.Login == g.forge.owner && e.Type != "comment" {
			continue
		}
		words, err := g.forge.said(t.Remote, t.No, e)
		if err != nil {
			return "", err
		}
		for _, c := range words {
			if c.By == agentAccount {
				c.By = "you"
			}
			fmt.Fprintf(&b, "%s  %s\n", at, c.said())
			n++
		}
		if d := map[string]string{"close": "closed it", "reopen": "opened it again", "merge_pull": "merged it"}[e.Type]; d != "" {
			fmt.Fprintf(&b, "%s  %s %s\n", at, e.User.Login, d)
			n++
		}
	}
	if n == 0 {
		b.WriteString("Nobody has written anything yet.\n")
	}
	return b.String(), nil
}

// reply posts the agent's words, under the agent's own name.
func (g *gateway) reply(id string, to int64, text string) (int, error) {
	if !g.conf.Review.Agent.reply() {
		return http.StatusForbidden, errors.New("this installation does not let the agent write in a review; say it in your report")
	}
	t := g.thread(id)
	if t == nil {
		return http.StatusNotFound, errors.New("no such review; torhaus-review lists them")
	}
	switch {
	case text == "":
		return http.StatusBadRequest, errors.New("the reply is empty")
	case len(text) > longestReply:
		return http.StatusBadRequest, fmt.Errorf("the reply has %d characters; at most %d are taken. Say it shorter", len(text), longestReply)
	case len(findSecrets("+"+strings.ReplaceAll(text, "\n", "\n+"))) > 0:
		return http.StatusForbidden, errors.New("the reply contains something like a credential; it was not posted. Leave it out")
	}
	f := g.forge
	if err := f.ensure(t.Remote); err != nil {
		return http.StatusBadGateway, errors.New("the review server does not answer")
	}
	var at *lineComment
	quote := ""
	if to > 0 {
		es, err := f.events(t.Remote, t.No, time.Time{})
		if err != nil {
			return http.StatusBadGateway, errors.New("the review server does not answer")
		}
		found := false
		for _, e := range es {
			if e.ID == to && (e.Type == "comment" || e.Type == "review") {
				found, quote = true, e.Body
			}
			if e.Type == "review" && !found {
				ls, _ := f.linesOf(t.Remote, t.No, e.Review)
				for i := range ls {
					if ls[i].ID == to {
						found, at = true, &ls[i]
					}
				}
			}
		}
		if !found {
			return http.StatusNotFound, fmt.Errorf("there is no comment c%d in %s; torhaus-review show '%s' lists them", to, id, id)
		}
	}
	// Counted here and not before: a refused reply costs nothing.
	g.talkMu.Lock()
	kept := g.replied[:0]
	for _, x := range g.replied {
		if time.Since(x) < time.Hour {
			kept = append(kept, x)
		}
	}
	full := len(kept) >= repliesAnHour
	if !full {
		kept = append(kept, time.Now())
	}
	g.replied = kept
	g.talkMu.Unlock()
	if full {
		return http.StatusTooManyRequests, fmt.Errorf("%d replies in one hour are enough; go on working and say the rest in your report", repliesAnHour)
	}
	var err error
	posted := false
	if at != nil && at.line() > 0 {
		// At the line it answers. A newer push may not have that line any more.
		err = f.callAs(agentAccount, "POST", fmt.Sprintf("%s/pulls/%d/reviews", f.repo(t.Remote), t.No),
			map[string]any{"event": "COMMENT", "comments": []map[string]any{{"path": at.Path, "new_position": at.line(), "body": text}}}, nil)
		posted = err == nil
		quote = at.Path + ":" + strconv.Itoa(at.line()) + ": " + at.Body
	}
	if !posted {
		body := text
		if quote != "" {
			body = "> " + strings.ReplaceAll(cut(strings.TrimSpace(quote), 200), "\n", "\n> ") + "\n\n" + text
		}
		err = f.callAs(agentAccount, "POST", fmt.Sprintf("%s/issues/%d/comments", f.repo(t.Remote), t.No), map[string]string{"body": body}, nil)
	}
	if err != nil {
		logJSON("agent_reply_failed", "review", id, "error", err.Error())
		return http.StatusBadGateway, errors.New("the review server did not take the reply")
	}
	logJSON("agent_replied", "review", id, "chars", strconv.Itoa(len(text)))
	g.tellHumans(news{Text: "The agent wrote in push #" + strconv.Itoa(t.Push) + ":", Quote: []string{cut(text, 600)}, Remote: t.Remote, No: t.No})
	return http.StatusOK, nil
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + " …"
}
