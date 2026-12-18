package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"time"
)

// actions is the only part of the admin service that changes anything, and it
// changes nothing by itself: it checks who is asking and passes the request to
// the watchman.
type actions struct {
	verify    func(user, password string) (userID string, err error)
	approvers func() map[string]bool
	forward   func(path string) (int, []byte)
	// open is the showroom setting: the buttons work without a login. Whoever
	// reaches the page can then stop and start parts, and the record cannot
	// say who it was.
	open bool
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9@._-]{1,80}$`)

func (a *actions) handle(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	if r.Method != http.MethodPost {
		reply(http.StatusMethodNotAllowed, "POST")
		return
	}
	var req struct {
		Kind, Name, Verb, User, Password string
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil {
		reply(http.StatusBadRequest, "the request is not JSON")
		return
	}
	if (req.Kind != "agents" && req.Kind != "units") || (req.Verb != "stop" && req.Verb != "start") || !safeName.MatchString(req.Name) {
		reply(http.StatusBadRequest, "unknown action")
		return
	}
	if a.open {
		const by = "the admin page (no login)"
		code, body := a.forward("/" + req.Kind + "/" + req.Name + "/" + req.Verb + "?by=" + url.QueryEscape(by))
		logEvent("admin_action", "user", by, "action", req.Kind+"/"+req.Name+"/"+req.Verb, "status", http.StatusText(code))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		w.Write(body)
		return
	}
	if req.User == "" || req.Password == "" {
		reply(http.StatusForbidden, "an action needs your Matrix name and password")
		return
	}
	id, err := a.verify(req.User, req.Password)
	if err != nil {
		logEvent("admin_action_refused", "user", req.User, "reason", "login failed", "action", req.Kind+"/"+req.Name+"/"+req.Verb)
		reply(http.StatusForbidden, "that name and password were not accepted")
		return
	}
	if !a.approvers()[id] {
		logEvent("admin_action_refused", "user", id, "reason", "not an approver", "action", req.Kind+"/"+req.Name+"/"+req.Verb)
		reply(http.StatusForbidden, "this account may not act here")
		return
	}
	code, body := a.forward("/" + req.Kind + "/" + req.Name + "/" + req.Verb + "?by=" + url.QueryEscape(id))
	logEvent("admin_action", "user", id, "action", req.Kind+"/"+req.Name+"/"+req.Verb, "status", http.StatusText(code))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(body)
}

func unixClient(sock string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
}

// watchCall asks the watchman over its socket.
func watchCall(sock, method, path string) (int, []byte) {
	if sock == "" {
		return http.StatusServiceUnavailable, []byte(`{"error":"no watchman is configured"}`)
	}
	req, _ := http.NewRequest(method, "http://watch"+path, nil)
	resp, err := unixClient(sock, 60*time.Second).Do(req)
	if err != nil {
		return http.StatusBadGateway, []byte(`{"error":"the watchman does not answer"}`)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, b
}

// matrixLogin checks a name and password against the homeserver and gives
// the session straight back: the admin service keeps no login of anyone.
func matrixLogin(sock string) func(user, password string) (string, error) {
	return func(user, password string) (string, error) {
		hc := unixClient(sock, 20*time.Second)
		call := func(path, token string, body any) (map[string]any, error) {
			data, _ := json.Marshal(body)
			req, _ := http.NewRequest("POST", "http://hs"+path, bytes.NewReader(data))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", "127.0.0.1")
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			resp, err := hc.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				return nil, errors.New(resp.Status)
			}
			var out map[string]any
			json.NewDecoder(resp.Body).Decode(&out)
			return out, nil
		}
		res, err := call("/_matrix/client/v3/login", "", map[string]any{
			"type": "m.login.password", "password": password,
			"identifier":                  map[string]string{"type": "m.id.user", "user": user},
			"initial_device_display_name": "Torhaus admin action",
		})
		if err != nil {
			return "", err
		}
		id, _ := res["user_id"].(string)
		if tok, _ := res["access_token"].(string); tok != "" {
			call("/_matrix/client/v3/logout", tok, map[string]any{})
		}
		if id == "" {
			return "", errors.New("no user id")
		}
		return id, nil
	}
}

func approversFrom(setupFile string) func() map[string]bool {
	return func() map[string]bool {
		out := map[string]bool{}
		var s struct {
			Approvers []string `json:"approvers"`
		}
		if b, err := os.ReadFile(setupFile); err == nil && json.Unmarshal(b, &s) == nil {
			for _, u := range s.Approvers {
				out[u] = true
			}
		}
		return out
	}
}
