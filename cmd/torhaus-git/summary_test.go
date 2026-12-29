package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// model answers with one text after the other, and keeps what it was asked.
func model(t *testing.T, answers ...string) (*reviewer, *[]map[string]any) {
	t.Helper()
	var asked []map[string]any
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]any
		json.NewDecoder(r.Body).Decode(&q)
		asked = append(asked, q)
		a := answers[min(len(asked), len(answers))-1]
		if a == "400" {
			w.WriteHeader(400)
			return
		}
		finish := "stop"
		if a == "cut" {
			finish = "length"
		}
		b, _ := json.Marshal(a)
		fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":{"content":%s}}]}`, finish, b)
	}))
	t.Cleanup(m.Close)
	return &reviewer{url: m.URL, model: "g", maxChars: 60000, hc: m.Client()}, &asked
}

const good = `{"does":"Adds one finding.","files":[{"file":"vault/findings/one.md","change":"A new note about \"x\"."}],"check":"none"}`

func summed(t *testing.T, rv *reviewer) (*world, int) {
	w := newWorld(t, findingsRules(), nil)
	w.g.rv = rv
	w.commit("vault/findings/one.md", "x\ny\n", "Finding: one")
	w.push("candidate")
	return w, w.newest().ID
}

func TestASummaryIsFactsFromGitAndSentencesOfTheModel(t *testing.T) {
	rv, asked := model(t, good)
	w, id := summed(t, rv)
	want := "Adds one finding.\n\n- `vault/findings/one.md` (+2 −0): A new note about \"x\"."
	for i := 0; i < 2; i++ {
		if s, err := w.g.summary("", "", id); err != nil || s != want {
			t.Fatalf("%q %v", s, err)
		}
	}
	if len(*asked) != 1 {
		t.Errorf("asked %d times", len(*asked))
	}
	q, _ := json.Marshal((*asked)[0])
	if !strings.Contains(string(q), `"enum":["vault/findings/one.md"]`) {
		t.Errorf("the model is not held to the real names: %s", q)
	}
	for _, bad := range [][2]string{{"proj", "--output=/tmp/x"}, {"other", "abcdef1"}, {"proj", "HEAD"}} {
		if _, err := w.g.summary(bad[0], bad[1], 0); err == nil {
			t.Errorf("%v was answered", bad)
		}
	}
}

// Regression, 2026-12-29 on t1: a form of the model's own, three files under
// one name, and a PDF that does not exist, all shown to a human as a summary.
func TestABadSummaryIsNeverShown(t *testing.T) {
	bad := map[string]string{
		"a form of its own":        "```json\n{\"action\":\"deliver\",\"result\":{\"title\":\"Update\"}}\n```",
		"no form":                  "Adds one finding.",
		"a file that is not there": strings.Replace(good, "vault/findings/one.md", "0000510.pdf", 1),
		"words about such a file":  strings.Replace(good, "Adds one finding.", "Adds 0000510.pdf.", 1),
		"a loop until it is cut":   "cut",
		"nothing":                  "",
		"a page instead of a line": strings.Replace(good, "Adds one finding.", strings.Repeat("Adds it. ", 200), 1),
		"nothing about any file":   `{"does":"Adds one finding.","files":[],"check":""}`,
	}
	for name, answer := range bad {
		rv, asked := model(t, answer)
		w, id := summed(t, rv)
		s, err := w.g.summary("", "", id)
		if err != nil || !strings.Contains(s, "gave no usable summary") || !strings.Contains(s, "- `vault/findings/one.md` (+2 −0)") || strings.Contains(s, "0000510") || strings.Contains(s, "deliver") {
			t.Errorf("%s: %q %v", name, s, err)
		}
		if len(*asked) != 2 {
			t.Errorf("%s: asked %d times", name, len(*asked))
		}
		// It is not kept: the next click asks again.
		w.g.summary("", "", id)
		if len(*asked) != 4 {
			t.Errorf("%s: a failure was remembered", name)
		}
	}
	rv, _ := model(t, "cut", "Here it is: "+good)
	w, id := summed(t, rv)
	if s, _ := w.g.summary("", "", id); !strings.HasPrefix(s, "Adds one finding.") {
		t.Errorf("the second answer was good: %q", s)
	}
}

func TestAServerWithoutFormsStillSummarises(t *testing.T) {
	rv, asked := model(t, "400", good)
	w, id := summed(t, rv)
	if s, _ := w.g.summary("", "", id); !strings.HasPrefix(s, "Adds one finding.") {
		t.Errorf("%q", s)
	}
	if _, held := (*asked)[1]["response_format"]; held {
		t.Error("asked for the form again")
	}
}

func TestAReviewRemarkOnAFileThatIsNotThere(t *testing.T) {
	rv, _ := model(t, `{"comments":[{"file":"core/none.ts","line":3,"severity":"high","text":"Reads a key."}]}`)
	cs, _ := rv.review("+++ b/one.md\n+x\n")
	if len(cs) != 1 || cs[0].File != "" || cs[0].Line != 0 || cs[0].Severity != "high" || !strings.Contains(cs[0].Text, "Reads a key.") {
		t.Errorf("%+v", cs)
	}
}

// Seen 2026-12-29 on t1: "none" as what changes in a file of 143 new lines.
func TestAFileWithoutWordsIsAskedForAgain(t *testing.T) {
	half := `{"does":"Adds notes.","files":[{"file":"vault/findings/one.md","change":"none"},{"file":"vault/findings/two.md","change":"A second note."}],"check":""}`
	whole := strings.Replace(half, `"none"`, `"A first note."`, 1)
	for _, c := range []struct{ second, want string }{{whole, "(+1 −0): A first note."}, {half, "`vault/findings/one.md` (+1 −0)\n"}} {
		rv, asked := model(t, half, c.second)
		w := newWorld(t, findingsRules(), nil)
		w.g.rv = rv
		w.commit("vault/findings/one.md", "x\n", "one")
		w.commit("vault/findings/two.md", "y\n", "two")
		w.push("candidate")
		s, _ := w.g.summary("", "", w.newest().ID)
		if !strings.Contains(s, c.want) || !strings.Contains(s, "A second note.") || strings.Contains(s, "none") || len(*asked) != 2 {
			t.Errorf("asked %d: %q", len(*asked), s)
		}
	}
}
