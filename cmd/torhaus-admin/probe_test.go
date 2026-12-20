package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Each inference service is a block of its own in the picture, and a block
// says whether the service answers and what it says it serves. That is asked
// of the service itself, not taken from our configuration.
func TestAModelServiceIsAskedWhatItServes(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"object":"list","data":[{"id":"general","root":"/models/qwen4","max_model_len":131072}]}`))
	}))
	defer srv.Close()
	p := newProber(time.Minute)
	got := p.of(srv.URL + "/v1")
	if got.State != "up" || got.Serves != "general" || got.Root != "/models/qwen4" || got.Context != 131072 {
		t.Errorf("got %+v", got)
	}
	p.of(srv.URL + "/v1")
	if calls != 1 {
		t.Errorf("a snapshot every few seconds must not ask every time: %d calls", calls)
	}
}

func TestAModelServiceThatDoesNotAnswerIsDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if got := newProber(time.Minute).of(url + "/v1"); got.State != "down" {
		t.Errorf("closed port: %+v", got)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	if got := newProber(time.Minute).of(bad.URL + "/v1"); got.State != "down" {
		t.Errorf("error answer: %+v", got)
	}
	if got := newProber(time.Minute).of(""); got.State != "unknown" {
		t.Errorf("no address: %+v", got)
	}
}
