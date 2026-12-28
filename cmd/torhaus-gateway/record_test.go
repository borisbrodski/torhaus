package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTheRecordHoldsThePromptTheTaskAndTheEnd(t *testing.T) {
	msgs := []any{map[string]any{"role": "system", "content": "SYS"}, map[string]any{"role": "user", "content": "TASK"}}
	for i := 0; i < 40; i++ {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
			map[string]any{"function": map[string]any{"name": "terminal", "arguments": `{"command":"ls"}`}}}})
	}
	rec := digest("harness", map[string]any{"messages": msgs, "temperature": 0.5, "api_key": "x",
		"tools": []any{map[string]any{"function": map[string]any{"name": "terminal"}}}})
	if len(rec.Messages) != 2+keepTail || rec.Messages[0].Text != "SYS" || rec.Messages[1].Text != "TASK" ||
		rec.Messages[5].Calls[0] != `terminal {"command":"ls"}` || rec.Tools[0] != "terminal" {
		t.Fatalf("%d %+v", len(rec.Messages), rec.Messages[:3])
	}
	if _, there := rec.Settings["api_key"]; there {
		t.Fatal("only known settings are kept")
	}
}

func TestUsageAddsUpAndASideQuestionKeepsThePrompt(t *testing.T) {
	r := &recorder{dir: t.TempDir()}
	r.used("harness", &usageCount{100, 10}, 500, true)
	r.used("harness", &usageCount{200, 30}, 500, true)
	r.used("harness", nil, 5, false)
	var u usageTotals
	b, _ := os.ReadFile(filepath.Join(r.dir, "harness.usage.json"))
	json.Unmarshal(b, &u)
	if u.Calls != 3 || u.Failed != 1 || u.Prompt != 300 || u.Completion != 40 || u.Ms != 1000 || u.LastPrompt != 200 {
		t.Fatalf("%+v", u)
	}
	r.request("harness", map[string]any{"messages": []any{map[string]any{"role": "system", "content": "title?"}}})
	if _, err := os.Stat(filepath.Join(r.dir, "harness.request.json")); err == nil {
		t.Fatal("a question without tools took the place of the agent's prompt")
	}
}

func TestThinkingAndTemperatureAreTheInstallationsChoice(t *testing.T) {
	body := map[string]any{"temperature": 1.5, "reasoning_effort": "high", "chat_template_kwargs": map[string]any{"enable_thinking": true, "x": 1}}
	(&gateway{thinking: "off", temp: 0.4}).pin(body)
	kw := body["chat_template_kwargs"].(map[string]any)
	if kw["enable_thinking"] != false || kw["x"] != 1 || body["temperature"] != 0.4 || body["reasoning_effort"] != nil {
		t.Fatalf("%+v", body)
	}
	left := map[string]any{"temperature": 1.5}
	(&gateway{temp: -1}).pin(left)
	if len(left) != 1 || left["temperature"] != 1.5 {
		t.Fatalf("%+v", left)
	}
}

// Seen 2026-12-28: at temperature 0.3 the tester's Qwen answered the same
// two tool calls word for word until stopped. Its own generation config says
// temperature 1.0, top_k 20, top_p 0.95; all three are the installation's.
func TestTopKAndTopPAreTheInstallationsChoice(t *testing.T) {
	body := map[string]any{"temperature": 0.1, "top_k": 1.0, "top_p": 0.1}
	(&gateway{temp: 1.0, topK: 20, topP: 0.95}).pin(body)
	if body["temperature"] != 1.0 || body["top_k"] != 20 || body["top_p"] != 0.95 {
		t.Fatalf("%+v", body)
	}
	left := map[string]any{"top_k": 5.0, "top_p": 0.5}
	(&gateway{temp: -1, topK: 0, topP: -1}).pin(left)
	if left["top_k"] != 5.0 || left["top_p"] != 0.5 {
		t.Fatalf("unpinned values were changed: %+v", left)
	}
}

// Seen 2026-12-20: one answer ran for eight minutes in a loop and took the
// graphics card from every other model on the machine.
func TestNoAnswerIsLongerThanTheInstallationAllows(t *testing.T) {
	g := &gateway{temp: -1, maxAnswer: 100}
	for _, c := range []struct {
		body map[string]any
		want any
	}{
		{map[string]any{}, 100},
		{map[string]any{"max_tokens": float64(50)}, float64(50)},
		{map[string]any{"max_tokens": float64(5000)}, 100},
		{map[string]any{"max_tokens": float64(-1)}, 100},
		{map[string]any{"max_tokens": "all"}, 100},
		{map[string]any{"max_completion_tokens": float64(5000)}, 100},
		{map[string]any{"max_completion_tokens": float64(40)}, float64(40)},
	} {
		g.pin(c.body)
		if c.body["max_tokens"] != c.want || c.body["max_completion_tokens"] != nil {
			t.Errorf("want %v, got %v", c.want, c.body)
		}
	}
	body := map[string]any{"n": float64(8), "best_of": float64(8)}
	g.pin(body)
	if body["n"] != nil || body["best_of"] != nil {
		t.Errorf("several answers at once get around the limit: %v", body)
	}
}

func TestThinkingMayBeLimited(t *testing.T) {
	g := &gateway{temp: -1, thinking: "on", thinkMost: 250}
	body := map[string]any{"thinking_token_budget": float64(9000)}
	g.pin(body)
	if body["thinking_token_budget"] != 250 {
		t.Errorf("the caller's budget stands: %v", body)
	}
	g.thinking = "off"
	g.pin(body)
	if body["thinking_token_budget"] != nil {
		t.Errorf("no thinking needs no budget: %v", body)
	}
}

// From the Greentech agents, which run Qwen well on the same server: the
// thinking of earlier steps stays in the prompt, and one tool call per answer.
// Without them the tester's thinking went empty after two answers, and each
// answer repeated the same two calls.
func TestThinkingIsKeptAndToolCallsComeOneByOne(t *testing.T) {
	body := map[string]any{"parallel_tool_calls": true}
	(&gateway{thinking: "on", temp: -1, preserveThinking: true, parallelTools: "false"}).pin(body)
	kw := body["chat_template_kwargs"].(map[string]any)
	if kw["preserve_thinking"] != true || kw["enable_thinking"] != true || body["parallel_tool_calls"] != false {
		t.Fatalf("%+v", body)
	}
	left := map[string]any{"parallel_tool_calls": true}
	(&gateway{temp: -1}).pin(left)
	if len(left) != 1 || left["parallel_tool_calls"] != true {
		t.Fatalf("unpinned values were changed: %+v", left)
	}
}
