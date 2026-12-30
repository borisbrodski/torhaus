// torhaus-gateway — the only way an agent reaches a model.
//
// The harness runs with no network of its own. The one thing it is given is a
// Unix socket, and this process is on the other end of it. Everything that
// makes the arrangement worth anything is here, outside the sandbox:
//
//  1. the model is pinned. Whatever the agent asks for in the request body is
//     replaced by the model this installation runs. An agent cannot talk
//     itself into a different model, a cheaper one, or one with other rules.
//  2. the credential is ours. If the upstream needs an API key, it is read
//     from a file the sandbox cannot see, and the Authorization header the
//     agent sent -- if it tried one -- is dropped before anything leaves.
//  3. four calls, nothing else. /v1/models is answered here, so the agent
//     cannot even learn what else this machine serves.
//  4. every call is logged: one JSON line, what was asked, what went, what
//     came back. The audit trail does not depend on the agent's goodwill,
//     because the agent is not the one writing it.
//
// It speaks plain HTTP over a Unix socket. There is no TLS and no token on
// that socket on purpose: the socket itself is the permission -- whoever can
// open it is inside the sandbox we handed it to, and nobody else has a path to
// it.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type gateway struct {
	upstream string       // e.g. http://127.0.0.1:27010/v1
	model    string       // the one model this installation serves
	auth     string       // Authorization for the upstream, or ""
	hc       *http.Client // to the upstream
	maxBody  int64
	rec      *recorder // what went to the model, for the humans' view; nil keeps none
	thinking string    // "off" or "on" pins whether the model thinks first; "" leaves it to the caller
	temp     float64   // pins the temperature when it is not negative
	topK     int       // pins top_k when above 0
	topP     float64   // pins top_p when above 0
	// keeps the thinking of earlier steps in the prompt (chat_template_kwargs.preserve_thinking)
	preserveThinking bool
	parallelTools    string // "true" or "false" pins parallel_tool_calls; "" leaves it to the caller
	thinkMost        int    // the most tokens one step may think; 0 leaves it open
	maxAnswer        int    // the longest answer in tokens; 0 sets no limit
	caller           string // which sandbox this socket belongs to; set by the gateway, never by the caller
	loopLimit        int    // ends a run whose last this-many steps made the same tool calls; 0 never
	loopWord         int    // from this many on the model is told so, before the run is ended; 0 never
	// the model's context in tokens, for /v1/models; 0 asks the upstream
	contextLength int
	known         *lengthCache // what the upstream said, shared by every socket's copy
}

type lengthCache struct {
	mu sync.Mutex
	n  int
}

var calls atomic.Uint64

func main() {
	var others socketList
	own := ownSettings{}
	flag.Var(own, "for", "CALLER.SETTING=VALUE: a caller's own model and settings, named like the flags here; with one of them, none of the shared model settings hold for it (repeatable)")
	flag.Var(&others, "socket-for", "NAME=PATH: one more socket, for another sandbox; the record names the caller by its socket (repeatable)")
	caller := flag.String("caller", "harness", "what the record calls whoever uses -socket")
	socket := flag.String("socket", "", "Unix socket to listen on; the sandbox gets this path and nothing else")
	upstream := flag.String("upstream", "", "where the model actually is, e.g. http://127.0.0.1:27010/v1")
	model := flag.String("model", "", "the model name every request is rewritten to")
	authFile := flag.String("auth-file", "", "file holding an upstream API key; the agent never sees it")
	timeout := flag.Duration("timeout", 15*time.Minute, "how long one model call may take")
	maxBody := flag.Int64("max-body", 32<<20, "largest request body accepted from the sandbox")
	thinking := flag.String("thinking", "", "off or on: pin whether the model thinks before it answers (chat_template_kwargs.enable_thinking)")
	temp := flag.Float64("temperature", -1, "pin the temperature; negative leaves it to the caller")
	topK := flag.Int("top-k", 0, "pin top_k; 0 leaves it to the caller")
	topP := flag.Float64("top-p", 0, "pin top_p; 0 leaves it to the caller")
	preserve := flag.Bool("preserve-thinking", false, "keep the thinking of earlier steps in the prompt (chat_template_kwargs.preserve_thinking)")
	parallel := flag.String("parallel-tool-calls", "", "true or false: pin whether one answer may make several tool calls; empty leaves it to the caller")
	thinkMost := flag.Int("thinking-budget", 0, "most tokens the model may think before one answer; 0 leaves it open")
	maxAnswer := flag.Int("max-answer", 8192, "longest answer in tokens, whatever the caller asks for; 0 sets no limit")
	ctxLen := flag.Int("context-length", 0, "the model's context in tokens, told to the sandbox in /v1/models; 0 asks the upstream")
	loopLimit := flag.Int("loop-limit", 12, "end a run whose last N steps all made the same tool calls; 0 never")
	loopWord := flag.Int("loop-word", 4, "tell the model from the Nth step on that all its last steps made the same tool calls; 0 never")
	record := flag.String("record", "", "directory for the last request and the usage of each caller, for the humans' view")
	flag.Parse()

	if *socket == "" || *upstream == "" || *model == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-gateway -socket PATH -upstream URL -model NAME [-auth-file PATH]")
		os.Exit(2)
	}
	g := &gateway{
		upstream:         strings.TrimRight(*upstream, "/"),
		model:            *model,
		maxBody:          *maxBody,
		thinking:         *thinking,
		temp:             *temp,
		topK:             *topK,
		topP:             *topP,
		preserveThinking: *preserve,
		parallelTools:    *parallel,
		maxAnswer:        *maxAnswer,
		thinkMost:        *thinkMost,
		loopLimit:        *loopLimit,
		loopWord:         *loopWord,
		contextLength:    *ctxLen,
		known:            &lengthCache{},
		hc: &http.Client{
			Timeout: *timeout,
			// The streaming answer must arrive as it is produced, so no
			// response buffering anywhere in this path.
			Transport: &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 4},
		},
	}
	if *record != "" {
		g.rec = &recorder{dir: *record}
	}
	if *authFile != "" {
		b, err := os.ReadFile(*authFile)
		if err != nil {
			log.Fatalf("gateway: -auth-file: %v", err)
		}
		key := strings.TrimSpace(string(b))
		if key == "" {
			log.Fatalf("gateway: -auth-file %s is empty", *authFile)
		}
		g.auth = "Bearer " + key
	}

	l, err := listenUnix(*socket)
	if err != nil {
		log.Fatalf("gateway: %v", err)
	}
	logJSON("gateway_started",
		"socket", *socket,
		"upstream", g.upstream,
		"model_pinned_to", g.model,
		"upstream_credential", map[bool]string{true: "ours, from a file the sandbox cannot read", false: "none needed"}[g.auth != ""],
		"allowed", "GET /v1/models, POST /v1/chat/completions, POST /v1/completions",
	)
	for _, o := range others {
		name, path, _ := strings.Cut(o, "=")
		ol, err := listenUnix(path)
		if err != nil {
			log.Fatalf("gateway: -socket-for %s: %v", o, err)
		}
		c, err := g.withOwn(name, own[name])
		if err != nil {
			log.Fatalf("gateway: -for %s: %v", name, err)
		}
		logJSON("gateway_socket", "caller", name, "socket", path, "upstream", c.upstream, "model_pinned_to", c.model)
		osrv := &http.Server{Handler: http.HandlerFunc(c.handle), ReadHeaderTimeout: 20 * time.Second}
		go func() { log.Fatal(osrv.Serve(ol)) }()
	}
	srv := &http.Server{Handler: http.HandlerFunc(g.as(*caller).handle), ReadHeaderTimeout: 20 * time.Second}
	log.Fatal(srv.Serve(l))
}

type socketList []string

func (s *socketList) String() string { return strings.Join(*s, ",") }
func (s *socketList) Set(v string) error {
	name, path, ok := strings.Cut(v, "=")
	if !ok || name == "" || path == "" {
		return errors.New("want NAME=PATH")
	}
	*s = append(*s, v)
	return nil
}

// as is the same gateway seen from one sandbox's socket.
func (g *gateway) as(caller string) *gateway {
	c := *g
	c.caller = caller
	return &c
}

// listenUnix replaces a stale socket and keeps the permissions tight: the
// socket lives in a 0700 directory, and only the sandbox has that directory
// mounted.
func listenUnix(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, errors.New(path + " exists and is not a socket")
		}
		_ = os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(path, 0o600)
}

func (g *gateway) handle(w http.ResponseWriter, r *http.Request) {
	n := calls.Add(1)
	start := time.Now()
	switch {
	case r.Method == "GET" && (r.URL.Path == "/v1/models" || r.URL.Path == "/models"):
		// Answered here, not forwarded: what else this machine runs is none of
		// the sandbox's business.
		// Only the length of the one model goes along: Hermes compresses the
		// conversation by it, and guesses far too long without it.
		m := map[string]any{"id": g.model, "object": "model", "owned_by": "torhaus"}
		if n := g.contextLen(); n > 0 {
			m["max_model_len"] = n
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{m}})
		logJSON("model_list", "n", fmt.Sprint(n), "answered_with", g.model)
	case r.Method == "POST" && (strings.HasSuffix(r.URL.Path, "/chat/completions") || strings.HasSuffix(r.URL.Path, "/completions")):
		g.completion(w, r, n, start)
	default:
		logJSON("call_refused", "n", fmt.Sprint(n), "method", r.Method, "path", r.URL.Path,
			"reason", "the gateway serves three calls; this is not one of them")
		deny(w, 403, "not_allowed", "the gateway serves /v1/models and the completion calls, nothing else")
	}
}

func (g *gateway) completion(w http.ResponseWriter, r *http.Request, n uint64, start time.Time) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, g.maxBody))
	if err != nil {
		deny(w, 400, "unreadable", "the request body could not be read")
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		logJSON("call_refused", "n", fmt.Sprint(n), "reason", "body is not JSON")
		deny(w, 400, "bad_json", "the request body is not JSON")
		return
	}
	same, what := repeatedCalls(body)
	if g.loopLimit > 0 && same >= g.loopLimit {
		// Asking again would bring the same call again: the run has stopped
		// moving. A 403 ends it; Hermes does not retry one.
		logJSON("loop_stopped", "n", fmt.Sprint(same), "caller", g.caller, "call", what)
		deny(w, 403, "loop", fmt.Sprintf("Torhaus ended this run: its last %d steps all made the same tool call (%s), so its result could not change.", same, what))
		return
	}
	if g.loopWord > 0 && same >= g.loopWord {
		g.tellRepeated(body, same)
		logJSON("loop_warned", "n", fmt.Sprint(same), "caller", g.caller, "call", what)
	}
	asked, _ := body["model"].(string)
	stream, _ := body["stream"].(bool)
	// The pin. Not a check that rejects a wrong model -- a rewrite, so there is
	// no error for the agent to probe and no second model to find.
	body["model"] = g.model
	g.pin(body)
	out, err := json.Marshal(body)
	if err != nil {
		deny(w, 400, "bad_json", "the request body could not be re-encoded")
		return
	}

	// A fresh request to the upstream. Nothing the agent sent in its headers
	// goes with it -- not an Authorization header, not a cookie, not a trace
	// header that could carry text out of the sandbox.
	path := r.URL.Path
	if i := strings.Index(path, "/v1/"); i >= 0 {
		path = path[i+len("/v1"):]
	}
	req, err := http.NewRequest("POST", g.upstream+path, bytes.NewReader(out))
	if err != nil {
		deny(w, 502, "upstream", "the request to the model could not be built")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if g.auth != "" {
		req.Header.Set("Authorization", g.auth)
	}
	g.rec.request(g.caller, body)
	logJSON("model_call_started", "n", fmt.Sprint(n), "caller", g.caller)
	resp, err := g.hc.Do(req)
	if err != nil {
		logJSON("model_call_failed", "n", fmt.Sprint(n), "caller", g.caller, "error", err.Error(),
			"ms", fmt.Sprint(time.Since(start).Milliseconds()))
		g.rec.used(g.caller, nil, 0, false)
		deny(w, 502, "upstream", "the model did not answer")
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	written, usage := copyAndWatch(w, resp.Body, stream)

	fields := []string{
		"n", fmt.Sprint(n),
		"caller", g.caller,
		"path", r.URL.Path,
		"model_asked_for", asked,
		"model_used", g.model,
		"stream", fmt.Sprint(stream),
		"request_bytes", fmt.Sprint(len(raw)),
		"response_bytes", fmt.Sprint(written),
		"status", fmt.Sprint(resp.StatusCode),
		"ms", fmt.Sprint(time.Since(start).Milliseconds()),
	}
	if usage != nil {
		fields = append(fields,
			"prompt_tokens", fmt.Sprint(usage.Prompt),
			"completion_tokens", fmt.Sprint(usage.Completion))
	}
	logJSON("model_call", fields...)
	g.rec.used(g.caller, usage, time.Since(start).Milliseconds(), resp.StatusCode == 200)
}

// tellRepeated says to the model what it does not see itself. A history of
// steps without thinking makes the model answer without thinking, too, and then
// it sends the same call again each time (tried on 2026-12-30 with the last
// requests of three ended runs). A sentence from outside breaks that. It
// stands in this request only; the agent's own history does not get it. It is
// true, and it says who speaks: a user message is the only form in which a
// chat has room for it, and the model must not take it for the human.
func (g *gateway) tellRepeated(body map[string]any, n int) {
	msgs, _ := body["messages"].([]any)
	text := fmt.Sprintf("Note from Torhaus, the sandbox you run in, not from a human: your last %d steps all made the same tool call. Read what it has answered, decide what is left of your task, and take the next step.", n)
	if g.loopLimit > n {
		text += fmt.Sprintf(" After %d such steps in a row the run is ended.", g.loopLimit)
	}
	body["messages"] = append(msgs, map[string]any{"role": "user", "content": text})
}

// repeatedCalls counts how many of the last assistant turns, one after the
// other, made exactly the same tool calls, and names that call. Tool results
// between them do not count; a turn with other calls, or without any, ends it.
func repeatedCalls(body map[string]any) (int, string) {
	msgs, _ := body["messages"].([]any)
	n, sig, first := 0, "", ""
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		switch m["role"] {
		case "tool":
			continue
		case "assistant":
		default:
			return n, first
		}
		calls, _ := m["tool_calls"].([]any)
		if len(calls) == 0 {
			return n, first
		}
		seen := map[string]bool{}
		var parts []string
		for _, c := range calls {
			cm, _ := c.(map[string]any)
			f, _ := cm["function"].(map[string]any)
			name, _ := f["name"].(string)
			args, _ := f["arguments"].(string)
			p := name + " " + args
			if !seen[p] {
				seen[p] = true
				parts = append(parts, p)
			}
		}
		sort.Strings(parts)
		s := strings.Join(parts, "; ")
		if n == 0 {
			sig = s
			first = s
			if len(first) > 200 {
				first = first[:200] + "…"
			}
		} else if s != sig {
			return n, first
		}
		n++
	}
	return n, first
}

// pin sets what the installation decided about how the model answers. Like
// the model's name it is a rewrite and not a check.
func (g *gateway) pin(body map[string]any) {
	if g.thinking == "on" || g.thinking == "off" {
		kw, _ := body["chat_template_kwargs"].(map[string]any)
		if kw == nil {
			kw = map[string]any{}
		}
		kw["enable_thinking"] = g.thinking == "on"
		body["chat_template_kwargs"] = kw
		delete(body, "reasoning_effort")
		delete(body, "thinking_token_budget")
		if g.thinking == "on" && g.thinkMost > 0 {
			body["thinking_token_budget"] = g.thinkMost
		}
	}
	if g.temp >= 0 {
		body["temperature"] = g.temp
	}
	if g.preserveThinking {
		kw, _ := body["chat_template_kwargs"].(map[string]any)
		if kw == nil {
			kw = map[string]any{}
		}
		kw["preserve_thinking"] = true
		body["chat_template_kwargs"] = kw
	}
	if g.parallelTools == "true" || g.parallelTools == "false" {
		body["parallel_tool_calls"] = g.parallelTools == "true"
	}
	if g.topK > 0 {
		body["top_k"] = g.topK
	}
	if g.topP > 0 {
		body["top_p"] = g.topP
	}
	// A model that falls into a loop writes until somebody stops it, and takes
	// the graphics card from every other model on the machine meanwhile.
	if g.maxAnswer > 0 {
		asked := body["max_tokens"]
		if asked == nil {
			asked = body["max_completion_tokens"]
		}
		if n, ok := asked.(float64); ok && n >= 1 && n <= float64(g.maxAnswer) {
			body["max_tokens"] = n
		} else {
			body["max_tokens"] = g.maxAnswer
		}
		delete(body, "max_completion_tokens")
		delete(body, "n") // several answers at once would get around the limit
		delete(body, "best_of")
	}
}

type usageCount struct{ Prompt, Completion int }

// copyAndWatch passes the answer through unchanged -- flushing as it goes, so a
// streamed answer stays streamed -- and reads the token counts out of it for
// the log. A non-stream answer is small enough to keep; a stream is not, so
// only its last usage block is looked at.
func copyAndWatch(w http.ResponseWriter, r io.Reader, stream bool) (int64, *usageCount) {
	flusher, _ := w.(http.Flusher)
	var (
		total int64
		tail  bytes.Buffer
	)
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return total, nil
			}
			total += int64(n)
			if tail.Len() < 1<<20 {
				tail.Write(buf[:n])
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			break
		}
	}
	var parsed struct {
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if !stream {
		if json.Unmarshal(tail.Bytes(), &parsed) == nil && parsed.Usage.PromptTokens > 0 {
			return total, &usageCount{parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens}
		}
		return total, nil
	}
	// Server-sent events: the usage block, when there is one, is in one of the
	// last data lines.
	lines := strings.Split(tail.String(), "\n")
	for i := len(lines) - 1; i >= 0 && i > len(lines)-40; i-- {
		s := strings.TrimPrefix(strings.TrimSpace(lines[i]), "data: ")
		if s == "" || s == "[DONE]" {
			continue
		}
		if json.Unmarshal([]byte(s), &parsed) == nil && parsed.Usage.PromptTokens > 0 {
			return total, &usageCount{parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens}
		}
	}
	return total, nil
}

func deny(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"type": code, "message": msg}})
}

func logJSON(event string, kv ...string) {
	var b strings.Builder
	fmt.Fprintf(&b, `{"event":%q,"time":%q`, event, time.Now().Format(time.RFC3339))
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, `,%q:%q`, kv[i], kv[i+1])
	}
	b.WriteString("}")
	fmt.Fprintln(logOut, b.String())
}

var logOut io.Writer = os.Stdout

// contextLen is the model's context in tokens: the -context-length flag, or
// max_model_len of this model in the upstream's /v1/models, asked once and
// kept. 0 when neither is known; then nothing is said rather than a guess.
func (g *gateway) contextLen() int {
	if g.contextLength > 0 {
		return g.contextLength
	}
	if g.known != nil {
		g.known.mu.Lock()
		defer g.known.mu.Unlock()
		if g.known.n > 0 {
			return g.known.n
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", g.upstream+"/models", nil)
	if err != nil {
		return 0
	}
	if g.auth != "" {
		req.Header.Set("Authorization", g.auth)
	}
	resp, err := g.hc.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	var list struct {
		Data []struct {
			ID          string `json:"id"`
			MaxModelLen int    `json:"max_model_len"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list) != nil {
		return 0
	}
	for _, m := range list.Data {
		if m.ID == g.model && m.MaxModelLen > 0 {
			if g.known != nil {
				g.known.n = m.MaxModelLen
			}
			return m.MaxModelLen
		}
	}
	return 0
}
