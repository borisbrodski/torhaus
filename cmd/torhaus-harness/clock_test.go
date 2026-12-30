package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Found 2026-12-20 on the showroom installation: the other agent's answer was
// held, nobody had decided yet, and after twenty minutes the harness killed
// the task that was waiting for it. Waiting for a human is not work.
type fakeProxy struct {
	mu      sync.Mutex
	said    []string
	waiting atomic.Bool
	text    string
	prompt  string
	open    string // the room whose messages nobody checks
}

func (f *fakeProxy) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/_torhaus/waiting"):
			json.NewEncoder(w).Encode(map[string]bool{"waiting": f.waiting.Load()})
		case strings.HasPrefix(r.URL.Path, "/_torhaus/constitution"):
			json.NewEncoder(w).Encode(map[string]any{"text": f.text, "prompt": f.prompt, "unchecked": f.open != "" && r.URL.Query().Get("room") == f.open})
		case strings.HasPrefix(r.URL.Path, "/_torhaus/verdict"):
			json.NewEncoder(w).Encode(map[string]string{"state": "delivered"})
		case strings.Contains(r.URL.Path, "/send/"):
			var m struct {
				Body  string
				About string `json:"org.torhaus.answer_to"`
			}
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &m)
			f.mu.Lock()
			if m.About != "" {
				m.Body = m.About + "|" + m.Body
			}
			f.said = append(f.said, m.Body)
			f.mu.Unlock()
			w.Write([]byte(`{"event_id":"$x"}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type toServer struct{ host string }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Host = t.host
	return http.DefaultTransport.RoundTrip(r)
}

func harnessWith(t *testing.T, f *fakeProxy, script string, timeout time.Duration) *harness {
	t.Helper()
	u, _ := url.Parse(f.serve(t).URL)
	dir := t.TempDir()
	bin := filepath.Join(dir, "hermes")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &harness{st: state{Name: "hermes", Token: "t", RoomID: "!r", Model: "m"}, hermes: bin, home: dir, workspace: dir,
		timeout: timeout, tick: 20 * time.Millisecond, hc: &http.Client{Transport: toServer{u.Host}}}
}

func (f *fakeProxy) all() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.said, "\n")
}

func TestTheClockStandsStillWhileAHumanDecides(t *testing.T) {
	f := &fakeProxy{}
	f.waiting.Store(true)
	h := harnessWith(t, f, "exec sleep 1.2 && echo no", 300*time.Millisecond)
	h.hermes = writeScript(t, "sleep 1.2; echo finished")
	h.run("@boris:t", "task")
	if got := f.all(); !strings.Contains(got, "finished") || strings.Contains(got, "limit") {
		t.Fatalf("said:\n%s", got)
	}
}

func TestWorkStillHasALimit(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, "exec sleep 20", 300*time.Millisecond)
	start := time.Now()
	h.run("@boris:t", "task")
	if time.Since(start) > 10*time.Second || !strings.Contains(f.all(), "limit") {
		t.Fatalf("after %s:\n%s", time.Since(start), f.all())
	}
}

func writeScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hermes")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// Decided 2026-12-30: what only its reviewers read is not held. The agent is
// told which of the two is true, not the rule of yesterday.
func TestTheBriefingSaysTruthfullyWhatIsChecked(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, "true", time.Second)
	h.st.RoomID = "!tasks:test"
	const always, open = "every message you send is checked", "reaches them at once: nobody else reads it. What you send to another agent is checked"
	if b := h.briefing("x"); !strings.Contains(b, always) || strings.Contains(b, open) {
		t.Fatalf("checked, but the briefing says:\n%s", b)
	}
	f.open = "!tasks:test"
	if b := h.briefing("x"); strings.Contains(b, always) || !strings.Contains(b, open) {
		t.Fatalf("not checked, but the briefing says:\n%s", b)
	}
}

func TestTheBriefingCarriesTheConstitutionAndTheHumansInstructions(t *testing.T) {
	f := &fakeProxy{text: "- Sprache: Deutsch\n1. Namen bleiben hier.", prompt: "Sei kurz."}
	h := harnessWith(t, f, "true", time.Second)
	b := h.briefing("Suche ein Hotel.")
	at := func(s string) int { return strings.Index(b, s) }
	if at(partConstitution) < 0 || at("1. Namen bleiben hier.") < at(partConstitution) ||
		at("Sei kurz.") < at(partPrompt) || at("Suche ein Hotel.") < at(partTask) || at(partTask) < at(partPrompt) {
		t.Fatalf("briefing:\n%s", b)
	}
	f.text, f.prompt = "", ""
	if b := h.briefing("x"); strings.Contains(b, partConstitution) || strings.Contains(b, partPrompt) {
		t.Fatalf("an empty part is announced:\n%s", b)
	}
}

func TestTheLanguageIsALineInTheConstitution(t *testing.T) {
	for text, want := range map[string]string{
		"## Arbeit\n- Sprache: Deutsch": "de", "- Language: German": "de", "Language: English": "en", "": "en",
		"1. Die Nachricht ist auf Deutsch.": "en",
	} {
		if got := language(text); got != want {
			t.Errorf("%q -> %s", text, got)
		}
	}
}

// Refusing a question made the asking model repeat it every few seconds.
func TestAQuestionToABusyAgentWaitsItsTurnAndEachAnswerNamesItsQuestion(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, `for a in "$@"; do case "$a" in *"## The task"*) printf "re: "; echo "$a" | tail -1;; esac; done; sleep 0.3`, time.Minute)
	h.onMessage("@peer", "first", "$1")
	h.onMessage("@peer", "second", "$2")
	h.onMessage("@peer", "second", "$3")
	h.onMessage("@peer", "first", "$4")
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(f.all(), "second") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := f.all(); got != "$4|re: first\n$3|re: second" {
		t.Fatalf("%q", got)
	}
}

func TestAHumanIsToldThatTheAgentIsBusyInTheHousesLanguage(t *testing.T) {
	f := &fakeProxy{}
	h := harnessWith(t, f, "sleep 1", time.Minute)
	h.busy = true
	h.lang.Store("de")
	h.onMessage("@boris", "noch etwas", "")
	if f.all() != "Ich arbeite noch am vorigen Auftrag. !stop beendet ihn." {
		t.Fatal(f.all())
	}
}

// Seen 2026-12-20: 35 times the same address that does not exist.
func TestAModelThatRepeatsALookupIsToldSoAndTheNumberIsLimited(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; io.WriteString(w, "page") }))
	defer srv.Close()
	h := &harness{home: t.TempDir(), fetchListen: strings.TrimPrefix(srv.URL, "http://"), st: state{Role: "research", Token: "t", RoomID: "!r"}}
	if err := h.writeHarnessConfig("127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.home, ".torhaus"), 0o755); err != nil {
		t.Fatal(err)
	}
	get := func(u string) string {
		cmd := exec.Command("python3", filepath.Join(h.home, "bin", "torhaus-fetch"), u)
		cmd.Env = append(os.Environ(), "HOME="+h.home, "TORHAUS_LOOKUPS=2")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	a, again, b, over := get("https://a.org/"), get("https://a.org/"), get("https://b.org/"), get("https://c.org/")
	if !strings.Contains(a, "page") || !strings.Contains(again, "already asked") || !strings.Contains(b, "page") || !strings.Contains(over, "last look-up") || asked != 2 {
		t.Fatalf("%q %q %q %q, asked %d", a, again, b, over, asked)
	}
}

// Seen 2026-12-20: after a good answer of the other agent the work ended with
// "I have to write the report now", and no report came.
func TestAnAnnouncedReportIsAskedForOnce(t *testing.T) {
	for name, c := range map[string]struct{ script, want, not string }{
		"announced": {`mkdir -p .torhaus; case "$4" in *"ended your work"*) echo "The full report";; *) echo q > .torhaus/last-question; echo "I write it now.";; esac`,
			"The full report", "I write it now."},
		"nothing more comes": {`mkdir -p .torhaus; case "$4" in *"ended your work"*) ;; *) echo q > .torhaus/last-question; echo "Four.";; esac`, "Four.", "no output"},
		"no question asked":  {`case "$4" in *"ended your work"*) echo "asked again";; *) echo "Four.";; esac`, "Four.", "asked again"},
	} {
		f := &fakeProxy{}
		h := harnessWith(t, f, "", 5*time.Second)
		h.hermes = writeScript(t, c.script)
		h.busy = true
		h.run("@boris:t", "a task")
		for end := time.Now().Add(5 * time.Second); !strings.Contains(f.all(), c.want) && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if got := f.all(); strings.Count(got, c.want) != 1 || strings.Contains(got, c.not) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Seen 2026-12-20: with the language named only in the constitution, the
// research agent answered one of eight questions in English.
func TestTheLanguageStandsAtTheEndOfTheBriefing(t *testing.T) {
	german := &fakeProxy{text: "- Sprache: Deutsch\n1. Namen bleiben hier."}
	if b := harnessWith(t, german, "", time.Second).briefing("Wie komme ich hin?"); !strings.HasSuffix(b, "Wie komme ich hin?\n\n"+inGerman) {
		t.Errorf("%q", b[len(b)-120:])
	}
	if b := harnessWith(t, &fakeProxy{text: "1. Names stay here."}, "", time.Second).briefing("How?"); !strings.HasSuffix(b, "How?") {
		t.Errorf("%q", b[len(b)-120:])
	}
}

// Seen 2026-12-20: both agents took the numbered statements for their own to
// apply. The research agent refused a question a human had released, and the
// first agent left out what the human had told it to pass on.
func TestTheBriefingSaysWhoAppliesTheNumberedStatements(t *testing.T) {
	law := &fakeProxy{text: "1. Names stay here."}
	r := harnessWith(t, law, "", time.Second)
	r.st.Role = "research"
	if b := r.briefing("Which hotels?"); !strings.Contains(b, "has already passed this check or was released by a human") {
		t.Errorf("the research agent is not told that a question it sees was let through:\n%s", b)
	}
	a := harnessWith(t, law, "", time.Second)
	a.st.PeerRoomID = "!peer"
	b := a.briefing("Ask for hotels.")
	if strings.Contains(b, "already passed this check") {
		t.Error("the first agent is told something that is only true of the other")
	}
	if !strings.Contains(b, "put nothing private") || !strings.Contains(b, "unless the human's task tells you to pass it on") {
		t.Errorf("what to do with private details is not clear:\n%s", b)
	}
}

// 2026-12-21: the reports came as one block of plain text. Matrix shows
// Markdown as formatting now, so both agents are told to write it.
func TestTheBriefingAsksForMarkdown(t *testing.T) {
	h := harnessWith(t, &fakeProxy{}, "true", time.Second)
	for _, role := range []string{"", "research"} {
		h.st.Role = role
		if b := h.briefing("x"); !strings.Contains(b, "Write it in Markdown") {
			t.Fatalf("role %q:\n%s", role, b)
		}
	}
}
