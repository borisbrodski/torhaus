package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"torhaus/internal/holds"
)

// reviews is the page's view of what waits for a human outside the rooms:
// pushes the git gateway holds, and packages the mirror holds. Looking needs
// nothing more than the page itself; deciding needs an approver's login every
// time, also on a showroom installation.
type reviews struct {
	open       bool // an open installation asks nobody who they are
	forge      *forgeDoor
	who        func(*http.Request) string
	gitControl string // the git gateway's control socket; "" = no git gateway
	packages   string // the mirror's folder; "" = no mirror
	verify     func(user, password string) (string, error)
	approvers  func() map[string]bool
}

func (rv *reviews) routes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc(prefix+"/api/reviews", rv.list)
	mux.HandleFunc(prefix+"/api/reviews/push", rv.push)
	mux.HandleFunc(prefix+"/api/reviews/decide", rv.decide)
	mux.HandleFunc(prefix+"/api/reviews/package", rv.pkg)
	mux.HandleFunc(prefix+"/api/reviews/summary", rv.summary)
	if rv.forge != nil {
		mux.HandleFunc(prefix+"/api/reviews/open", rv.forge.enter)
	}
}

// summary passes on what the trusted model says about a commit or a push.
func (rv *reviews) summary(w http.ResponseWriter, r *http.Request) {
	if !rv.open && (rv.who == nil || rv.who(r) == "") {
		refuseJSON(w, http.StatusUnauthorized, "log in on the admin page first")
		return
	}
	if rv.gitControl == "" {
		refuseJSON(w, http.StatusNotFound, "there is no git gateway")
		return
	}
	q := url.Values{}
	for _, k := range []string{"id", "remote", "sha"} {
		if v := r.URL.Query().Get(k); v != "" {
			q.Set(k, v)
		}
	}
	res, err := rv.git().Get("http://git/summary?" + q.Encode())
	if err != nil {
		refuseJSON(w, http.StatusBadGateway, "the git gateway does not answer")
		return
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		refuseJSON(w, res.StatusCode, strings.TrimSpace(string(b)))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (rv *reviews) git() *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", rv.gitControl)
		},
	}}
}

func (rv *reviews) list(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"open": rv.open, "server": rv.forge != nil && rv.forge.there(), "git": rv.gitControl != "", "mirror": rv.packages != "", "pushes": []any{}, "packages": []any{}}
	if rv.gitControl != "" {
		res, err := rv.git().Get("http://git/pushes")
		if err != nil {
			out["git_error"] = "the git gateway does not answer"
		} else {
			var v struct {
				Pushes  []json.RawMessage `json:"pushes"`
				Remotes []json.RawMessage `json:"remotes"`
			}
			_ = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&v)
			res.Body.Close()
			if v.Pushes != nil {
				out["pushes"] = v.Pushes
			}
			out["remotes"] = v.Remotes
		}
	}
	if rv.packages != "" {
		if hs, err := holds.List(filepath.Join(rv.packages, "held")); err == nil && hs != nil {
			out["packages"] = hs
		}
	}
	writeJSON(w, out)
}

func (rv *reviews) push(w http.ResponseWriter, r *http.Request) {
	if rv.gitControl == "" {
		refuseJSON(w, http.StatusNotFound, "there is no git gateway")
		return
	}
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		refuseJSON(w, http.StatusBadRequest, "no such push")
		return
	}
	res, err := rv.git().Get("http://git/push?id=" + strconv.Itoa(id))
	if err != nil {
		refuseJSON(w, http.StatusBadGateway, "the git gateway does not answer")
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, 8<<20))
}

// login checks an approver's name and password and returns the account.
func (rv *reviews) login(w http.ResponseWriter, r *http.Request, user, password, what string) (string, bool) {
	if rv.open {
		if !sameOrigin(r) {
			refuseJSON(w, http.StatusForbidden, "this request does not come from the admin page")
			return "", false
		}
		return openUser, true
	}
	if user == "" || password == "" || rv.verify == nil {
		refuseJSON(w, http.StatusForbidden, what+" needs your Matrix name and password")
		return "", false
	}
	id, err := rv.verify(user, password)
	if err != nil {
		logEvent("admin_review_login_refused", "user", user)
		refuseJSON(w, http.StatusForbidden, "that name and password were not accepted")
		return "", false
	}
	if !rv.approvers()[id] {
		logEvent("admin_review_not_approver", "user", id)
		refuseJSON(w, http.StatusForbidden, "this account may not decide")
		return "", false
	}
	return id, true
}

func (rv *reviews) decide(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		refuseJSON(w, http.StatusMethodNotAllowed, "POST")
		return
	}
	var in struct {
		ID       int    `json:"id"`
		Allow    bool   `json:"allow"`
		Comment  string `json:"comment"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		refuseJSON(w, http.StatusBadRequest, "not JSON")
		return
	}
	id, ok := rv.login(w, r, in.User, in.Password, "deciding a push")
	if !ok {
		return
	}
	if rv.gitControl == "" {
		refuseJSON(w, http.StatusNotFound, "there is no git gateway")
		return
	}
	body, _ := json.Marshal(map[string]any{"id": in.ID, "allow": in.Allow, "by": id, "comment": strings.TrimSpace(in.Comment)})
	res, err := rv.git().Post("http://git/decide", "application/json", bytes.NewReader(body))
	if err != nil {
		refuseJSON(w, http.StatusBadGateway, "the git gateway does not answer")
		return
	}
	defer res.Body.Close()
	logEvent("admin_push_decided", "id", strconv.Itoa(in.ID), "by", id, "allow", strconv.FormatBool(in.Allow))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, 1<<20))
}

func (rv *reviews) pkg(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		refuseJSON(w, http.StatusMethodNotAllowed, "POST")
		return
	}
	var in struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
		Version   string `json:"version"`
		Allow     bool   `json:"allow"`
		User      string `json:"user"`
		Password  string `json:"password"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		refuseJSON(w, http.StatusBadRequest, "not JSON")
		return
	}
	id, ok := rv.login(w, r, in.User, in.Password, "deciding a package")
	if !ok {
		return
	}
	if rv.packages == "" {
		refuseJSON(w, http.StatusNotFound, "there is no package mirror")
		return
	}
	verdict := "refuse"
	if in.Allow {
		verdict = "allow"
	}
	if err := holds.Decide(filepath.Join(rv.packages, "allowed.txt"), filepath.Join(rv.packages, "held"), verdict, in.Ecosystem, in.Name, in.Version); err != nil {
		refuseJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	logEvent("admin_package_decided", "by", id, "verdict", verdict, "ecosystem", in.Ecosystem, "name", in.Name, "version", in.Version)
	writeJSON(w, map[string]any{"ok": true, "verdict": verdict})
}
