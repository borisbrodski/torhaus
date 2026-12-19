package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Two sandboxes use one gateway. The record says which of them made a call,
// and it says so when the call starts, not only when the answer is complete:
// a view that shows who is thinking right now needs both. Which sandbox it
// was is known from the socket the call came in on, never from what the
// caller says about itself.
func TestTheRecordSaysWhoCalledAndWhenTheCallBegan(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`))
	}))
	defer up.Close()
	var buf bytes.Buffer
	logOut = &buf
	g := &gateway{upstream: up.URL, model: "m", maxBody: 1 << 20, hc: up.Client()}
	r := g.as("research")
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"x","messages":[]}`))
	req.Header.Set("X-Caller", "harness") // what the caller claims is not asked
	r.handle(w, req)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"event":"model_call_started"`) || !strings.Contains(lines[1], `"event":"model_call"`) {
		t.Fatalf("%q", lines)
	}
	for _, l := range lines {
		if !strings.Contains(l, `"caller":"research"`) {
			t.Errorf("no caller in %s", l)
		}
	}
}
