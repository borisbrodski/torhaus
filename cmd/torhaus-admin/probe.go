package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// served is what one inference service said about itself.
type served struct {
	State   string // up | down | unknown
	Serves  string // the name it answers to
	Root    string // what is behind that name, when the service says
	Context int    // the longest request it takes, when the service says
}

// prober asks an inference service for its list of models: one GET, no
// prompt, nothing of ours in it. The answer is kept for a while, because the
// page asks for a snapshot every few seconds and the service has work to do.
type prober struct {
	mu   sync.Mutex
	ttl  time.Duration
	hc   *http.Client
	at   map[string]time.Time
	seen map[string]served
}

func newProber(ttl time.Duration) *prober {
	return &prober{ttl: ttl, hc: &http.Client{Timeout: 2 * time.Second}, at: map[string]time.Time{}, seen: map[string]served{}}
}

func (p *prober) of(base string) served {
	if base == "" {
		return served{State: "unknown"}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if t, ok := p.at[base]; ok && time.Since(t) < p.ttl {
		return p.seen[base]
	}
	got := p.ask(base)
	p.at[base], p.seen[base] = time.Now(), got
	return got
}

func (p *prober) ask(base string) served {
	resp, err := p.hc.Get(strings.TrimRight(base, "/") + "/models")
	if err != nil {
		return served{State: "down"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return served{State: "down"}
	}
	var v struct {
		Data []struct {
			ID   string `json:"id"`
			Root string `json:"root"`
			Max  int    `json:"max_model_len"`
			Meta struct {
				Ctx int `json:"n_ctx_train"`
			} `json:"meta"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v) != nil || len(v.Data) == 0 {
		return served{State: "up"}
	}
	m := v.Data[0]
	ctx := m.Max
	if ctx == 0 {
		ctx = m.Meta.Ctx
	}
	return served{State: "up", Serves: m.ID, Root: m.Root, Context: ctx}
}

// into writes what the service said into a node's facts.
func (s served) into(facts map[string]string) {
	if s.Serves != "" {
		facts["the service says it serves"] = s.Serves
	}
	if s.Root != "" && s.Root != s.Serves {
		facts["behind that name"] = s.Root
	}
	if s.Context > 0 {
		facts["longest request"] = strconv.Itoa(s.Context) + " tokens"
	}
}

var models = newProber(30 * time.Second)
