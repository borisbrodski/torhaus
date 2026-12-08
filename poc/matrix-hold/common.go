package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Setup is what "setup" writes and the proxy reads. It holds access tokens: mode 0600.
type Setup struct {
	ServerName string             `json:"server_name"`
	Torhaus    Account            `json:"torhaus"`
	Approvers  []string           `json:"approvers"`
	Agents     map[string]Account `json:"agents"`
	RoomID     string             `json:"room_id"`
	// ApprovalsRoomID is the private room of the approvers and the Torhaus
	// account. Agents are not in it. Created by the proxy when missing.
	ApprovalsRoomID string `json:"approvals_room_id,omitempty"`
}

type Account struct {
	UserID string `json:"user_id"`
	Token  string `json:"token"`
	// Rooms this account may read and write through the proxy. Empty means the
	// proxy's own room and nothing else, which is how every account worked
	// before one agent also spoke in a room shared with a second sandbox.
	Rooms []string `json:"rooms,omitempty"`
}

// AgentFile is what one bot gets: its own token and nothing else.
type AgentFile struct {
	Name   string `json:"name"`
	UserID string `json:"user_id"`
	Token  string `json:"token"`
	RoomID string `json:"room_id"`
	Peer   string `json:"peer"`
}

func unixHTTP(sock string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
	}
}

// mx is a tiny Matrix client bound to one access token.
type mx struct {
	hc    *http.Client
	token string
}

type mxError struct {
	Status  int
	Errcode string `json:"errcode"`
	Message string `json:"error"`
}

func (e *mxError) Error() string {
	return fmt.Sprintf("matrix %d %s: %s", e.Status, e.Errcode, e.Message)
}

func (c *mx) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://homeserver"+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("X-Forwarded-For", "127.0.0.1") // see humanHandler in proxy.go
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		me := &mxError{Status: resp.StatusCode}
		_ = json.Unmarshal(data, me)
		return me
	}
	if out != nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		return dec.Decode(out)
	}
	return nil
}

func (c *mx) sendEvent(room, evType string, content any) (string, error) {
	var out struct {
		EventID string `json:"event_id"`
	}
	p := "/_matrix/client/v3/rooms/" + url.PathEscape(room) + "/send/" + url.PathEscape(evType) + "/" + randHex(8)
	err := c.do("PUT", p, content, &out)
	return out.EventID, err
}

func (c *mx) sendText(room, text string) (string, error) {
	return c.sendEvent(room, "m.room.message", map[string]any{"msgtype": "m.text", "body": text})
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically with mode 0600.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[len("Bearer "):])
	}
	return ""
}

// logJSON writes one audit line to stdout.
func logJSON(event string, kv ...any) {
	m := map[string]any{"time": time.Now().Format(time.RFC3339), "event": event}
	for i := 0; i+1 < len(kv); i += 2 {
		m[fmt.Sprint(kv[i])] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	fmt.Println(string(b))
}

func listenUnix(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}
