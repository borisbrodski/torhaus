package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// What an agent's model was really given, kept for the humans' view: the last
// request of each caller, and what the caller has used so far. It is taken
// here, on the way out, so it is what went and not what the agent says went.
type callRecord struct {
	Time     string         `json:"time"`
	Caller   string         `json:"caller"`
	Messages []message      `json:"messages"`
	Tools    []string       `json:"tools"`
	Settings map[string]any `json:"settings"`
}

type message struct {
	Role  string   `json:"role"`
	Text  string   `json:"text"`
	Calls []string `json:"calls,omitempty"`
}

type usageTotals struct {
	Since      string `json:"since"`
	Calls      int    `json:"calls"`
	Failed     int    `json:"failed"`
	Prompt     int64  `json:"prompt_tokens"`
	Completion int64  `json:"completion_tokens"`
	Ms         int64  `json:"ms"`
	LastPrompt int    `json:"last_prompt_tokens"`
	LastOut    int    `json:"last_completion_tokens"`
	LastMs     int64  `json:"last_ms"`
}

type recorder struct {
	dir string
	mu  sync.Mutex
}

const (
	keepTail = 14    // messages at the end of the conversation
	keepText = 20000 // characters of one message
)

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func textOf(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		out := ""
		for _, p := range c {
			if m, ok := p.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					out += t
				}
			}
		}
		return out
	}
	return ""
}

// digest keeps the system prompt, the first and the newest task, and the end
// of the conversation.
func digest(caller string, body map[string]any) callRecord {
	rec := callRecord{Time: time.Now().Format(time.RFC3339), Caller: caller, Messages: []message{}, Tools: []string{}, Settings: map[string]any{}}
	all, _ := body["messages"].([]any)
	lastUser := -1
	for i, raw := range all {
		if m, ok := raw.(map[string]any); ok && m["role"] == "user" {
			lastUser = i
		}
	}
	for i, raw := range all {
		m, _ := raw.(map[string]any)
		role, _ := m["role"].(string)
		if role != "system" && i != lastUser && i < len(all)-keepTail {
			continue
		}
		out := message{Role: role, Text: cut(textOf(m["content"]), keepText)}
		calls, _ := m["tool_calls"].([]any)
		for _, c := range calls {
			cm, _ := c.(map[string]any)
			fn, _ := cm["function"].(map[string]any)
			name, _ := fn["name"].(string)
			args, _ := fn["arguments"].(string)
			out.Calls = append(out.Calls, cut(name+" "+args, 1200))
		}
		rec.Messages = append(rec.Messages, out)
	}
	tools, _ := body["tools"].([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		fn, _ := tm["function"].(map[string]any)
		if n, _ := fn["name"].(string); n != "" {
			rec.Tools = append(rec.Tools, n)
		}
	}
	for _, k := range []string{"temperature", "top_k", "top_p", "max_tokens", "max_completion_tokens", "stream"} {
		if v, ok := body[k]; ok {
			rec.Settings[k] = v
		}
	}
	return rec
}

func (r *recorder) write(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil || os.MkdirAll(r.dir, 0o700) != nil {
		return
	}
	path := filepath.Join(r.dir, name)
	if os.WriteFile(path+".tmp", b, 0o600) == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

func (r *recorder) request(caller string, body map[string]any) {
	if r == nil || caller == "" {
		return
	}
	rec := digest(caller, body)
	// A short side question of the harness (a title, a summary) has no tools;
	// it must not take the place of the agent's own prompt.
	if len(rec.Tools) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.write(caller+".request.json", rec)
}

func (r *recorder) used(caller string, u *usageCount, ms int64, ok bool) {
	if r == nil || caller == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var t usageTotals
	if b, err := os.ReadFile(filepath.Join(r.dir, caller+".usage.json")); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	if t.Since == "" {
		t.Since = time.Now().Format(time.RFC3339)
	}
	t.Calls++
	if !ok {
		t.Failed++
	}
	if u != nil {
		t.Prompt += int64(u.Prompt)
		t.Completion += int64(u.Completion)
		t.Ms += ms
		t.LastPrompt, t.LastOut, t.LastMs = u.Prompt, u.Completion, ms
	}
	r.write(caller+".usage.json", t)
}
