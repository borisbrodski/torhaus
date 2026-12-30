package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// conversation builds a chat body: a task, then steps assistant turns that
// each call the tool with the given commands, each followed by its result.
func conversation(steps []string) []byte {
	msgs := []any{map[string]any{"role": "user", "content": "the task"}}
	for i, cmd := range steps {
		args, _ := json.Marshal(map[string]string{"command": cmd})
		msgs = append(msgs,
			map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				map[string]any{"id": fmt.Sprint("c", i), "type": "function",
					"function": map[string]any{"name": "terminal", "arguments": string(args)}}}},
			map[string]any{"role": "tool", "tool_call_id": fmt.Sprint("c", i), "content": "same output"})
	}
	b, _ := json.Marshal(map[string]any{"model": "x", "messages": msgs})
	return b
}

// Regression, 2026-12-28 on t1: the MIG-Ace tester sent the same two grep
// commands about 19 000 times in two hours, many in each answer, and nothing
// stopped it. Hermes removes duplicates within one answer only. The gateway
// sees the whole conversation with each request, so it ends such a run.
func TestTheSameToolCallOverAndOverEndsTheRun(t *testing.T) {
	var asked int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&asked, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer up.Close()
	var buf bytes.Buffer
	logOut = &buf
	g := &gateway{upstream: up.URL, model: "m", maxBody: 1 << 20, hc: up.Client(), loopLimit: 5, caller: "harness"}
	call := func(body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		g.handle(w, httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(body)))
		return w
	}
	same := []string{"grep a", "grep a", "grep a", "grep a", "grep a"}
	if w := call(conversation(same[:4])); w.Code != 200 {
		t.Fatalf("four repeats are still work: %d %s", w.Code, w.Body)
	}
	before := atomic.LoadInt64(&asked)
	w := call(conversation(same))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "same tool call") || !strings.Contains(w.Body.String(), "grep a") {
		t.Fatalf("five repeats: %d %s", w.Code, w.Body)
	}
	if atomic.LoadInt64(&asked) != before {
		t.Error("the model was asked again")
	}
	if !strings.Contains(buf.String(), `"event":"loop_stopped"`) {
		t.Errorf("not in the log: %s", buf.String())
	}
	// Work that changes is not a loop, nor is the same call far apart.
	for _, steps := range [][]string{
		{"grep a", "grep b", "grep a", "grep b", "grep a", "grep b"},
		{"grep a", "grep a", "grep a", "grep a", "sed -n 1,9p f", "grep a"},
	} {
		if w := call(conversation(steps)); w.Code != 200 {
			t.Errorf("%v stopped: %d", steps, w.Code)
		}
	}
	g.loopLimit = 0
	if w := call(conversation(append(same, same...))); w.Code != 200 {
		t.Errorf("limit 0 should leave it open: %d", w.Code)
	}
}

// Regression, 2026-12-30 on t1: three runs of the tester ended here in one day.
// A replay of their last requests showed why the model did not get out by
// itself: with a history of steps without thinking it did not think either, 0
// of 8 times, and sent the same call again. With one sentence from outside it
// thought and went on. So it gets that sentence before the run is ended.
func TestARepeatedCallGetsAWordBeforeTheRunEnds(t *testing.T) {
	var got map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer up.Close()
	var buf bytes.Buffer
	logOut = &buf
	g := &gateway{upstream: up.URL, model: "m", maxBody: 1 << 20, hc: up.Client(), loopLimit: 6, loopWord: 4, caller: "harness"}
	last := func(steps ...string) (string, string) {
		w := httptest.NewRecorder()
		g.handle(w, httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(conversation(steps))))
		if w.Code != 200 {
			t.Fatalf("%v: %d %s", steps, w.Code, w.Body)
		}
		msgs := got["messages"].([]any)
		m := msgs[len(msgs)-1].(map[string]any)
		return m["role"].(string), m["content"].(string)
	}
	if role, _ := last("a", "a", "a"); role != "tool" {
		t.Errorf("a word after three: %s", role)
	}
	for _, steps := range [][]string{{"a", "a", "a", "a"}, {"b", "a", "a", "a", "a", "a"}} {
		role, text := last(steps...)
		if role != "user" || !strings.Contains(text, "Torhaus") || !strings.Contains(text, "not from a human") || !strings.Contains(text, "same tool call") {
			t.Errorf("%v: no word: %s %q", steps, role, text)
		}
	}
	if _, text := last("b", "a", "a", "a", "a", "a"); !strings.Contains(text, "last 5 steps") {
		t.Errorf("the count is wrong: %q", text)
	}
	if !strings.Contains(buf.String(), `"event":"loop_warned"`) {
		t.Errorf("not in the log: %s", buf.String())
	}
	if role, _ := last("a", "a", "a", "a", "b"); role != "tool" {
		t.Error("the word goes on after the agent has moved on")
	}
	g.loopWord = 0
	if role, _ := last("a", "a", "a", "a"); role != "tool" {
		t.Error("0 should switch it off")
	}
}
