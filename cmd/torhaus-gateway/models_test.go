package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression, 2026-12-28 on t1: Hermes reads the context length from
// max_model_len in /v1/models. The gateway answered without it, so Hermes
// assumed 256 000 tokens for a model of 131 072, compressed at 128 000 at the
// earliest, and the tester's Qwen ran into a nearly full context and repeated
// itself. The gateway now gives the length of its one model, and nothing about
// any other model the upstream serves.
func TestTheModelListCarriesTheContextLength(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("asked upstream for %s", r.URL.Path)
		}
		w.Write([]byte(`{"object":"list","data":[{"id":"other-secret-model","max_model_len":9999},{"id":"m","root":"/models/x","max_model_len":131072}]}`))
	}))
	defer up.Close()
	list := func(g *gateway) map[string]any {
		w := httptest.NewRecorder()
		g.handle(w, httptest.NewRequest("GET", "/v1/models", nil))
		if strings.Contains(w.Body.String(), "other-secret-model") || strings.Contains(w.Body.String(), "/models/x") {
			t.Fatalf("the list tells more than the one model: %s", w.Body)
		}
		var out struct{ Data []map[string]any }
		json.Unmarshal(w.Body.Bytes(), &out)
		if len(out.Data) != 1 || out.Data[0]["id"] != "m" {
			t.Fatalf("%s", w.Body)
		}
		return out.Data[0]
	}
	g := &gateway{upstream: up.URL + "/v1", model: "m", hc: up.Client()}
	if got := list(g)["max_model_len"]; got != 131072.0 {
		t.Fatalf("max_model_len from upstream: %v", got)
	}
	g = &gateway{upstream: up.URL + "/v1", model: "m", hc: up.Client(), contextLength: 65536}
	if got := list(g)["max_model_len"]; got != 65536.0 {
		t.Fatalf("max_model_len from the flag: %v", got)
	}
	down := &gateway{upstream: "http://127.0.0.1:1/v1", model: "m", hc: up.Client()}
	if _, ok := list(down)["max_model_len"]; ok {
		t.Fatal("a length was invented while the upstream could not be asked")
	}
}
