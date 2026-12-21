package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func insideAt(t *testing.T, open bool) (*inside, http.Handler) {
	t.Helper()
	d := t.TempDir()
	for _, p := range []string{"h/state", "r/state", "rec/fetch", "rec/model", "conf"} {
		if err := os.MkdirAll(filepath.Join(d, p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	put := func(p, s string) {
		if err := os.WriteFile(filepath.Join(d, p), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("h/state/harness.json", `{"room_id":"!own"}`)
	put("r/state/harness.json", `{"room_id":"!shared"}`)
	put("h/state/messages.jsonl", `{"id":"$1","at":"2026-12-20T10:00:00Z","from":"@agent-hermes:t","room":"!shared","text":"Anna","outcome":"held","rule":"constitution-1","reason":"Namen"}
{"id":"$1","at":"2026-12-20T10:01:00Z","outcome":"rejected","by":"@boris:t"}
{"id":"$2","at":"2026-12-20T10:02:00Z","from":"@agent-research:t","room":"!shared","text":"drei Hotels","outcome":"passed"}
{"id":"$0","at":"2026-12-20T10:03:00Z","outcome":"approved"}
`)
	put("rec/fetch/1797776428000-0001.json", `{"id":"1797776428000-0001","url":"https://de.wikivoyage.org/w/api.php?action=query&srsearch=Hotel+Salzburg","status":200,"text":"geheim"}`)
	put("conf/constitution.md", "1. Alt.\n")
	in := &inside{open: open, harness: filepath.Join(d, "h"), research: filepath.Join(d, "r"), record: filepath.Join(d, "rec"), conf: filepath.Join(d, "conf"),
		verify: func(u, p string) (string, error) {
			if p == "right" {
				return "@" + u + ":t", nil
			}
			return "", errors.New("no")
		}, approvers: func() map[string]bool { return map[string]bool{"@boris:t": true} }}
	mux := http.NewServeMux()
	in.routes(mux, "/admin")
	return in, mux
}

func do(h http.Handler, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://x/admin/api/"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestContentNeedsALoginUnlessItIsAShowroom(t *testing.T) {
	_, h := insideAt(t, false)
	for _, p := range []string{"messages", "requests", "request?id=1797776428000-0001", "agent?name=harness", "settings"} {
		if w := do(h, "GET", p, ""); w.Code != 401 || strings.Contains(w.Body.String(), "Anna") {
			t.Errorf("%s answered %d without a login", p, w.Code)
		}
	}
	if w := do(h, "POST", "login", `{"user":"boris","password":"wrong"}`); w.Code != 403 {
		t.Fatalf("a wrong password got %d", w.Code)
	}
	if w := do(h, "POST", "login", `{"user":"eve","password":"right"}`); w.Code != 403 {
		t.Fatalf("somebody who is no approver got %d", w.Code)
	}
	w := do(h, "POST", "login", `{"user":"boris","password":"right"}`)
	c := w.Header().Get("Set-Cookie")
	if w.Code != 200 || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "Secure") || !strings.Contains(c, "SameSite=Strict") {
		t.Fatalf("%d %s", w.Code, c)
	}
	if w := do(h, "GET", "messages", "", "Cookie", strings.SplitN(c, ";", 2)[0]); w.Code != 200 {
		t.Fatalf("with the login: %d", w.Code)
	}
}

func TestMessagesCarryTheirDecision(t *testing.T) {
	_, h := insideAt(t, true)
	var out struct{ Messages []messageView }
	json.Unmarshal(do(h, "GET", "messages", "").Body.Bytes(), &out)
	if len(out.Messages) != 2 {
		t.Fatalf("%+v", out.Messages)
	}
	m := out.Messages[1]
	if m.From != "harness" || m.To != "research" || m.Outcome != "rejected" || m.By != "@boris:t" || m.Rule != "constitution-1" || m.Text != "Anna" {
		t.Fatalf("%+v", m)
	}
}

func TestARequestIsListedInWordsAndReadInFull(t *testing.T) {
	_, h := insideAt(t, true)
	list := do(h, "GET", "requests", "").Body.String()
	if !strings.Contains(list, "search: Hotel Salzburg") || strings.Contains(list, "geheim") {
		t.Fatal(list)
	}
	if one := do(h, "GET", "request?id=1797776428000-0001", "").Body.String(); !strings.Contains(one, "geheim") {
		t.Fatal(one)
	}
	if w := do(h, "GET", "request?id=../../h/state/harness", ""); w.Code != 400 {
		t.Fatalf("a path as an id got %d", w.Code)
	}
}

func TestTheConstitutionIsChangedWithACopyKept(t *testing.T) {
	in, h := insideAt(t, true)
	body := func(c, was string) string {
		b, _ := json.Marshal(map[string]string{"constitution": c, "prompt": "kurz", "was": was})
		return string(b)
	}
	if w := do(h, "POST", "settings", body("ohne Nummern", "1. Alt.\n")); w.Code != 400 {
		t.Fatalf("a text that checks nothing got %d", w.Code)
	}
	if w := do(h, "POST", "settings", body("1. Neu.", "something else")); w.Code != 409 {
		t.Fatalf("a change over somebody else's got %d", w.Code)
	}
	if w := do(h, "POST", "settings", body("1. Neu.", "1. Alt.\n"), "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Fatalf("another site's page got %d", w.Code)
	}
	if w := do(h, "POST", "settings", body("1. Neu.", "1. Alt.\n")); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	b, _ := os.ReadFile(filepath.Join(in.conf, "constitution.md"))
	kept, _ := filepath.Glob(filepath.Join(in.conf, "constitution.2*.md"))
	if string(b) != "1. Neu." || len(kept) != 1 {
		t.Fatalf("%q, copies %v", b, kept)
	}
}

func TestThePromptIsCutWhereItsPartsBegin(t *testing.T) {
	var rec gatewayRecord
	json.Unmarshal([]byte(`{"messages":[
	 {"role":"system","text":"You are Hermes.\n\nYou run on Hermes Agent (x).\n\n# Finishing the job\nfoo\n\nHost: Linux"},
	 {"role":"user","text":"## Torhaus briefing\nhere\n\n## The constitution (written by the humans)\n1. A.\n\n## The task\nSuche."}]}`), &rec)
	var got []string
	for _, p := range promptParts(rec) {
		got = append(got, p.Title)
	}
	want := "Who the agent is|Help about the harness|Finishing the job|The machine|Where the agent is|Constitution|The task"
	if strings.Join(got, "|") != want {
		t.Fatalf("%v", got)
	}
}

// A summary is a reading of what happened, not a story: a low temperature.
// (Pinned to 0 for the presentation on 2026-12-21, back to 0.2 after it.)
func TestTheTrustedModelIsAskedAtALowTemperature(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "m.sock")
	got := make(chan map[string]any, 1)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		got <- b
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	if _, err := askTrusted(sock, "m")("say", "it", 10); err != nil {
		t.Fatal(err)
	}
	if b := <-got; b["temperature"] != 0.2 {
		t.Fatalf("temperature %v, want 0.2", b["temperature"])
	}
}

// 2026-12-21: what waits for a human can be decided in the show view. The
// admin hands it to the firewall's control socket and says who decided.
func TestADecisionGoesToTheFirewallWithTheNameOfWhoDecided(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "p.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/held" {
			w.Write([]byte(`{"held":[{"id":"$1","agent":"hermes"}]}`))
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"outcome":"reject"}`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	in, h := insideAt(t, false)
	in.hold = sock
	if w := do(h, "GET", "held", ""); w.Code != 401 {
		t.Fatalf("without a login: %d", w.Code)
	}
	login := do(h, "POST", "login", `{"user":"boris","password":"right"}`)
	cookie := login.Result().Cookies()[0]
	c := "Cookie"
	cv := cookie.Name + "=" + cookie.Value
	if w := do(h, "GET", "held", "", c, cv); w.Code != 200 || !strings.Contains(w.Body.String(), "hermes") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "decide", `{"id":"$1","verdict":"reject","by":"@someone:else"}`, c, cv, "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Fatalf("from another site: %d", w.Code)
	}
	w := do(h, "POST", "decide", `{"id":"$1","verdict":"reject","text":"nein","by":"@someone:else"}`, c, cv)
	if w.Code != 200 || got["by"] != "@boris:t" || got["verdict"] != "reject" || got["text"] != "nein" || got["id"] != "$1" {
		t.Fatalf("%d %v", w.Code, got)
	}
}
