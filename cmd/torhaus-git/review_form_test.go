package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func answers(t *testing.T, list ...string) (*reviewer, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		a := list[min(len(asked), len(list))-1]
		if a == "400" {
			http.Error(w, "response_format is not known", 400)
			return
		}
		c, _ := json.Marshal(a)
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%s}}]}`, c)
	}))
	t.Cleanup(srv.Close)
	return &reviewer{url: srv.URL, model: "g", maxChars: 1000, hc: srv.Client()}, &asked
}

// 2026-12-29: the model had no concerns and said {"breaks": []}. The review was
// missing, and the human was told so for a push that had been read.
func TestTheServerIsToldTheFormOfTheAnswer(t *testing.T) {
	rv, asked := answers(t, `{"comments":[]}`)
	if cs, _ := rv.review("+x a"); len(cs) != 0 {
		t.Fatalf("%v", cs)
	}
	if !strings.Contains((*asked)[0], `"json_schema"`) || !strings.Contains((*asked)[0], `"required":["comments"]`) {
		t.Errorf("%s", (*asked)[0])
	}
}

func TestAWrongFormIsAskedAgainOnce(t *testing.T) {
	rv, asked := answers(t, `{"breaks":[]}`, `{"comments":[{"file":"a","line":2,"severity":"high","text":"bad"}]}`)
	if cs, _ := rv.review("+x a"); len(cs) != 1 || cs[0].Text != "bad" || len(*asked) != 2 {
		t.Errorf("%v after %d", cs, len(*asked))
	}
	rv, asked = answers(t, `{"breaks":[]}`)
	if cs, _ := rv.review("+x a"); len(cs) != 1 || !strings.Contains(cs[0].Text, "review is missing") || len(*asked) != 2 {
		t.Errorf("a form that stays wrong is no review: %v after %d", cs, len(*asked))
	}
}

func TestAServerThatCannotEnforceTheFormIsAskedWithoutIt(t *testing.T) {
	rv, asked := answers(t, "400", `{"comments":[]}`)
	if cs, _ := rv.review("+x a"); len(cs) != 0 || len(*asked) != 2 || strings.Contains((*asked)[1], "json_schema") {
		t.Errorf("%v after %d", cs, len(*asked))
	}
}
