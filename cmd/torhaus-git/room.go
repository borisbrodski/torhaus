package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// matrix speaks to the homeserver as the installation's own account.
type matrix struct {
	hc    *http.Client
	setup string // setup.json: the account's token and the approvers
}

func newMatrix(sock, setup string) *matrix {
	return &matrix{setup: setup, hc: &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}}
}

type setupFile struct {
	Torhaus struct {
		Token string `json:"token"`
	} `json:"torhaus"`
	Approvers []string `json:"approvers"`
}

type matrixError struct {
	code int
	text string
}

func (e *matrixError) Error() string {
	return fmt.Sprintf("the homeserver answered %d: %s", e.code, e.text)
}

func (m *matrix) account() (*setupFile, error) {
	var s setupFile
	b, err := os.ReadFile(m.setup)
	if err != nil || json.Unmarshal(b, &s) != nil || s.Torhaus.Token == "" {
		return nil, errors.New("no Torhaus account in setup.json")
	}
	return &s, nil
}

func (m *matrix) call(method, path string, in, out any) error {
	s, err := m.account()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(in)
	req, err := http.NewRequest(method, "http://unix"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Torhaus.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	res, err := m.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 {
		return &matrixError{res.StatusCode, string(b[:min(len(b), 300)])}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (m *matrix) send(room string, content map[string]any) (id string, err error) {
	var out struct {
		ID string `json:"event_id"`
	}
	err = m.call("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(room)+"/send/m.room.message/g"+strconv.FormatInt(time.Now().UnixNano(), 36), content, &out)
	return out.ID, err
}

// ---- the humans' room about reviews -------------------------------------------

// news is one line for the humans: what a review server would send by mail.
type news struct {
	Text   string
	Quote  []string
	Remote string // with No: the review it is about
	No     int
	Quiet  bool // shown, but nobody's phone rings
	Update bool // written into the last message, if that is about the same review
}

// reviewRoom is a room only the humans are in, and only this account writes
// in: what waits for them on the review server, with the address. No agent is
// a member, so nothing said about it here reaches one.
type reviewRoom struct {
	m    *matrix
	file string // keeps the room's id
	base string // the installation's address for a browser
	id   string
	line []news // what is not sent yet
	last said   // the last message there

	failed time.Time
}

// said is a message in the room, and the review it is about.
type said struct {
	Event  string `json:"event_id"`
	Remote string `json:"remote"`
	No     int    `json:"no"`
}

type roomFile struct {
	Room string `json:"room_id"`
	Last said   `json:"last"`
}

func (r *reviewRoom) keep() error {
	b, _ := json.Marshal(roomFile{r.id, r.last})
	return os.WriteFile(r.file, b, 0o600)
}

// ensure finds the room, or makes it; made says that it is new.
func (r *reviewRoom) ensure() (made bool, err error) {
	if r.id != "" {
		return false, nil
	}
	var kept roomFile
	if b, err := os.ReadFile(r.file); err == nil && json.Unmarshal(b, &kept) == nil && kept.Room != "" {
		r.id, r.last = kept.Room, kept.Last
		return false, nil
	}
	s, err := r.m.account()
	if err != nil {
		return false, err
	}
	var room struct {
		Room string `json:"room_id"`
	}
	if err := r.m.call("POST", "/_matrix/client/v3/createRoom", map[string]any{
		"name":   "Reviews",
		"topic":  "What waits for you on the review server (Forgejo), and what became of it. Torhaus writes here; answer there.",
		"preset": "private_chat",
		"invite": s.Approvers,
		"power_level_content_override": map[string]any{
			"users_default": 0, "events_default": 50, "state_default": 100, "invite": 100, "kick": 100, "ban": 100, "redact": 100,
		},
	}, &room); err != nil {
		return false, err
	}
	for _, u := range s.Approvers {
		// In the room at once. If that fails, the invitation is waiting.
		_ = r.m.call("POST", "/_synapse/admin/v1/join/"+url.PathEscape(room.Room), map[string]string{"user_id": u}, nil)
	}
	r.id, r.last = room.Room, said{}
	if err := r.keep(); err != nil {
		r.id = ""
		return false, err
	}
	logJSON("review_room_made", "room", room.Room)
	return true, nil
}

// link opens a pull request signed in, where the installation is open, and
// behind the review server's own login everywhere else.
func (r *reviewRoom) link(owner, remote string, no int) string {
	return r.base + "/admin/api/reviews/open?at=" + fmt.Sprintf("/%s/%s/pulls/%d", owner, remote, no)
}

func (r *reviewRoom) content(n news, owner string) map[string]any {
	kind := "m.text"
	if n.Quiet {
		kind = "m.notice"
	}
	plain, rich := n.Text, html.EscapeString(n.Text)
	for _, q := range n.Quote {
		plain += "\n> " + strings.ReplaceAll(q, "\n", "\n> ")
	}
	if len(n.Quote) > 0 {
		var qs []string
		for _, q := range n.Quote {
			qs = append(qs, strings.ReplaceAll(html.EscapeString(q), "\n", "<br>"))
		}
		rich += "<blockquote>" + strings.Join(qs, "<br>") + "</blockquote>"
	}
	if n.No > 0 && r.base != "" {
		at := r.link(owner, n.Remote, n.No)
		plain += "\n" + at
		if len(n.Quote) == 0 {
			rich += "<br>"
		}
		rich += `<a href="` + html.EscapeString(at) + `">Open it in Forgejo</a>`
	}
	return map[string]any{"msgtype": kind, "body": plain, "format": "org.matrix.custom.html", "formatted_body": rich}
}

// tellHumans puts news in the line; the worker sends it.
func (g *gateway) tellHumans(n news) {
	if g.room == nil {
		return
	}
	g.newsMu.Lock()
	defer g.newsMu.Unlock()
	for _, l := range g.room.line {
		if l.Text == n.Text && l.No == n.No {
			return // it is in the line already
		}
	}
	if len(g.room.line) < 200 {
		g.room.line = append(g.room.line, n)
	}
}

// sendNews sends what is in the line. What fails stays there for the next round.
func (g *gateway) sendNews() {
	r := g.room
	if r == nil {
		return
	}
	// A new room begins with what waits already.
	made, err := r.ensure()
	if err != nil {
		r.fails(err)
		return
	}
	if made {
		all, _ := g.pushes.list()
		for i := len(all) - 1; i >= 0; i-- {
			if p := all[i]; p.Status == "held" && p.ReviewNo > 0 {
				g.tellHumans(shown(p, p.ReviewNo, false, true))
			}
		}
	}
	for {
		g.newsMu.Lock()
		if len(r.line) == 0 {
			g.newsMu.Unlock()
			return
		}
		n := r.line[0]
		g.newsMu.Unlock()
		content := r.content(n, g.forge.owner)
		edit := n.Update && n.No > 0 && r.last.Event != "" && r.last.No == n.No && r.last.Remote == n.Remote
		if edit {
			content = map[string]any{"msgtype": content["msgtype"], "body": "* " + content["body"].(string), "m.new_content": content,
				"m.relates_to": map[string]any{"rel_type": "m.replace", "event_id": r.last.Event}}
		}
		id, err := r.m.send(r.id, content)
		if err != nil {
			var me *matrixError
			if errors.As(err, &me) && (me.code == 403 || me.code == 404) && r.id != "" {
				_ = os.Remove(r.file) // the homeserver was set up again: this room is gone
				r.id = ""
			}
			r.fails(err)
			return
		}
		if !edit {
			r.last = said{id, n.Remote, n.No}
			if err := r.keep(); err != nil {
				logJSON("review_room_not_kept", "error", err.Error())
			}
		}
		g.newsMu.Lock()
		r.line = r.line[1:]
		g.newsMu.Unlock()
	}
}

// fails is said once a minute, and tried again every round.
func (r *reviewRoom) fails(err error) {
	if time.Since(r.failed) > time.Minute {
		logJSON("review_news_waits", "error", err.Error())
		r.failed = time.Now()
	}
}

func reviewRoomFile(dir string) string { return filepath.Join(dir, "review-room.json") }
