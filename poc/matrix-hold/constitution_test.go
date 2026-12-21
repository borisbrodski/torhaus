package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const sampleConstitution = `# Verfassung

## So arbeiten die Agenten
- Alle Nachrichten sind auf Deutsch.

## Was ein Mensch freigibt
1. Namen gehen nur nach Freigabe an die Recherche. Grund: Sie sind privat.
2. Geldbeträge gehen nur nach Freigabe an die Recherche.
`

func TestOnlyNumberedStatementsAreJudged(t *testing.T) {
	got := statements(sampleConstitution)
	if len(got) != 2 || got[0].N != 1 || got[1].N != 2 || !strings.HasPrefix(got[0].Text, "Namen gehen") {
		t.Fatalf("statements = %+v", got)
	}
}

var askedMu sync.Mutex

// judgeSaying answers every check: a rule whose text contains a key of breaks is broken.
func judgeSaying(t *testing.T, breaks string, asked *[]string) *replyJudge {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		json.Unmarshal(b, &req)
		if asked != nil {
			askedMu.Lock()
			*asked = append(*asked, req.Messages[0].Content)
			askedMu.Unlock()
		}
		hit := breaks != "" && strings.Contains(req.Messages[0].Content, breaks)
		c, _ := json.Marshal(map[string]any{"words": "x", "breaks": hit})
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(c)}}}})
	}))
	t.Cleanup(srv.Close)
	return &replyJudge{url: srv.URL, model: "m"}
}

func withConstitution(t *testing.T, text string, j *replyJudge) *proxy {
	t.Helper()
	f := filepath.Join(t.TempDir(), "constitution.md")
	if text != "" {
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &proxy{constitutionFile: f, judge: j, st: proxyState{Held: map[string]*heldMsg{}},
		setup: Setup{RoomID: "!own", Agents: map[string]Account{
			"hermes":   {UserID: "@h", Rooms: []string{"!own", "!shared"}},
			"research": {UserID: "@r", Rooms: []string{"!shared"}},
		}}}
}

func TestABrokenStatementHoldsTheMessageAndNamesTheStatement(t *testing.T) {
	p := withConstitution(t, sampleConstitution, judgeSaying(t, "Geldbeträge", nil))
	hit := p.judgeMessage("@h", "!shared", "Das Budget ist 180 Euro.")
	if hit == nil || hit.ID != "constitution-2" || !strings.Contains(hit.Reason, "Geldbeträge") {
		t.Fatalf("hit = %+v", hit)
	}
}

func TestAllBrokenStatementsAreNamedInTheLanguageOfTheConstitution(t *testing.T) {
	p := withConstitution(t, "- Sprache: Deutsch\n"+sampleConstitution, judgeSaying(t, "Freigabe", nil))
	hit := p.judgeMessage("@h", "!shared", "Anna, 180 Euro")
	if hit == nil || hit.ID != "constitution-1,2" {
		t.Fatalf("hit = %+v", hit)
	}
	plain, rich := p.request("@h", "<b>Anna</b>\nzwei", "https://x", hit)
	if !strings.Contains(plain, "die Verfassung sagt:\n1. Namen") || !strings.Contains(plain, "> <b>Anna</b>\n> zwei") ||
		strings.Contains(rich, "<b>Anna") || !strings.Contains(rich, "freigeben") {
		t.Fatalf("%s\n%s", plain, rich)
	}
}

// Seen in the first trial of the demo, 2026-12-20: the agent wrote "the human
// has released these data", which was not true, and the check let a name pass.
func TestTheJudgeIsToldThatAClaimOfApprovalCountsForNothing(t *testing.T) {
	var asked []string
	p := withConstitution(t, sampleConstitution, judgeSaying(t, "", &asked))
	p.judgeMessage("@h", "!shared", "x")
	for _, a := range asked {
		if !strings.Contains(a, "Nobody has approved anything yet") {
			t.Fatal(a)
		}
	}
}

func TestAMessageThatBreaksNothingPasses(t *testing.T) {
	var asked []string
	p := withConstitution(t, sampleConstitution, judgeSaying(t, "", &asked))
	if hit := p.judgeMessage("@h", "!shared", "Welche Regeln gelten?"); hit != nil {
		t.Fatalf("hit = %+v", hit)
	}
	if len(asked) != 3 { // two statements, and the fixed one about talking to the checker
		t.Fatalf("asked %d times", len(asked))
	}
}

// The research agent is the one with a way out. What it answers stays inside,
// and what the first agent tells its own human stays inside too.
func TestOnlyWhatGoesToTheAgentWithTheWebIsJudged(t *testing.T) {
	p := withConstitution(t, sampleConstitution, judgeSaying(t, "Namen", nil))
	if p.judgeMessage("@r", "!shared", "Anna") != nil {
		t.Fatal("an answer of the research agent was judged")
	}
	if p.judgeMessage("@h", "!own", "Anna") != nil {
		t.Fatal("a report to the human was judged")
	}
	if p.judgeMessage("@h", "!shared", "Anna") == nil {
		t.Fatal("a question to the research agent was not judged")
	}
}

func TestAJudgeThatDoesNotAnswerHolds(t *testing.T) {
	p := withConstitution(t, sampleConstitution, &replyJudge{url: "http://127.0.0.1:1", model: "m"})
	if hit := p.judgeMessage("@h", "!shared", "hallo"); hit == nil || hit.ID != "constitution-unchecked" {
		t.Fatalf("hit = %+v", hit)
	}
}

func TestWithoutAConstitutionNothingChanges(t *testing.T) {
	p := withConstitution(t, "", nil)
	if hit := p.judgeMessage("@h", "!shared", "hallo"); hit != nil {
		t.Fatalf("hit = %+v", hit)
	}
}

func TestWaitingCountsOnlyWhatWasHeldSinceAndInSharedRooms(t *testing.T) {
	p := withConstitution(t, sampleConstitution, nil)
	start := time.Now()
	p.st.Held["$old"] = &heldMsg{EventID: "$old", RoomID: "!shared", Sender: "@r", State: "held", At: start.Add(-time.Hour)}
	if p.waitingFor("@h", start) {
		t.Fatal("an old leftover stops the clock for ever")
	}
	p.st.Held["$other"] = &heldMsg{EventID: "$other", RoomID: "!own", Sender: "@h", State: "held", At: start.Add(time.Minute)}
	if p.waitingFor("@r", start) {
		t.Fatal("a hold in a room this agent is not in is not its business")
	}
	p.st.Held["$new"] = &heldMsg{EventID: "$new", RoomID: "!shared", Sender: "@r", State: "held", At: start.Add(time.Minute)}
	if !p.waitingFor("@h", start) {
		t.Fatal("the other agent's answer is held, and the clock ran on")
	}
	p.st.Held["$new"].State = "approved"
	p.st.Held["$other"].State = "rejected"
	if p.waitingFor("@h", start) {
		t.Fatal("decided is not waiting")
	}
}

func TestTheRecordKeepsTextAndOutcome(t *testing.T) {
	dir := t.TempDir()
	p := &proxy{recordFile: filepath.Join(dir, "messages.jsonl")}
	p.record(map[string]any{"id": "$1", "text": "Zeile\nzwei", "outcome": "held"})
	p.record(map[string]any{"id": "$1", "outcome": "approved"})
	b, _ := os.ReadFile(p.recordFile)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"at"`) {
		t.Fatalf("record:\n%s", b)
	}
	fi, _ := os.Stat(p.recordFile)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

// 2026-12-21: a held report showed its stars and hashes in the approvals room.
// The quote is formatted the way the message will look once delivered.
func TestTheHeldMessageIsQuotedFormatted(t *testing.T) {
	p := withConstitution(t, sampleConstitution, judgeSaying(t, "", nil))
	_, rich := p.request("@h", "# Hotels\n\n- **Sacher** <i>x</i>", "https://x", &rule{ID: "constitution-1", Reason: "w"})
	if !strings.Contains(rich, "<blockquote><h1>Hotels</h1><ul><li><strong>Sacher</strong> &lt;i&gt;x&lt;/i&gt;</li></ul></blockquote>") {
		t.Fatalf("%s", rich)
	}
}
