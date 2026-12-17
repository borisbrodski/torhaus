package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The admin view draws the picture for anyone who can reach the door. Acting
// is something else: stopping an agent, and above all starting a stopped one,
// is a human's decision. Every action carries that human's own login, checked
// against the homeserver, and only a human who may approve messages may act.

func actor(forwarded *[]string) *actions {
	return &actions{
		verify: func(user, password string) (string, error) {
			if password != "right" {
				return "", errors.New("wrong password")
			}
			return "@" + user + ":test", nil
		},
		approvers: func() map[string]bool { return map[string]bool{"@boris:test": true} },
		forward: func(path string) (int, []byte) {
			*forwarded = append(*forwarded, path)
			return 200, []byte(`{"ok":true}`)
		},
	}
}

func act(a *actions, method, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, "/admin/api/act", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	a.handle(w, r)
	return w
}

func TestAnApproverWithTheirPasswordActs(t *testing.T) {
	var fw []string
	w := act(actor(&fw), "POST", `{"kind":"agents","name":"hermes","verb":"stop","user":"boris","password":"right"}`)
	if w.Code != 200 || len(fw) != 1 || fw[0] != "/agents/hermes/stop?by=%40boris%3Atest" {
		t.Fatalf("code %d, forwarded %v, body %s", w.Code, fw, w.Body)
	}
}

func TestNothingHappensWithoutTheRightLogin(t *testing.T) {
	for name, body := range map[string]string{
		"wrong password":  `{"kind":"agents","name":"hermes","verb":"start","user":"boris","password":"wrong"}`,
		"no password":     `{"kind":"agents","name":"hermes","verb":"start","user":"boris"}`,
		"not an approver": `{"kind":"agents","name":"hermes","verb":"start","user":"mallory","password":"right"}`,
	} {
		var fw []string
		w := act(actor(&fw), "POST", body)
		if w.Code != http.StatusForbidden || len(fw) != 0 {
			t.Errorf("%s: code %d, forwarded %v", name, w.Code, fw)
		}
	}
}

func TestOnlyTheKnownActionsAreForwarded(t *testing.T) {
	for name, body := range map[string]string{
		"unknown verb":       `{"kind":"agents","name":"hermes","verb":"promote","user":"boris","password":"right"}`,
		"unknown kind":       `{"kind":"secrets","name":"x","verb":"stop","user":"boris","password":"right"}`,
		"a path in the name": `{"kind":"units","name":"../status","verb":"stop","user":"boris","password":"right"}`,
		"not JSON":           `stop everything`,
	} {
		var fw []string
		w := act(actor(&fw), "POST", body)
		if w.Code != http.StatusBadRequest || len(fw) != 0 {
			t.Errorf("%s: code %d, forwarded %v", name, w.Code, fw)
		}
	}
	var fw []string
	if w := act(actor(&fw), "GET", ""); w.Code != http.StatusMethodNotAllowed || len(fw) != 0 {
		t.Errorf("a GET acted: %d %v", w.Code, fw)
	}
}

func TestThePasswordIsNotInTheAnswer(t *testing.T) {
	var fw []string
	w := act(actor(&fw), "POST", `{"kind":"units","name":"torhaus-edge.service","verb":"stop","user":"boris","password":"right"}`)
	if strings.Contains(w.Body.String(), "right") {
		t.Fatalf("the answer repeats the password: %s", w.Body)
	}
	if len(fw) != 1 || fw[0] != "/units/torhaus-edge.service/stop?by=%40boris%3Atest" {
		t.Fatalf("%v", fw)
	}
}
