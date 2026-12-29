package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"torhaus/internal/eventlog"
)

// events answers what every part of the installation has written to its log:
// /api/log?q=words&origin=git&origin=gateway&level=warn&from=…&to=…&before=ID
func (in *inside) events(w http.ResponseWriter, r *http.Request, _ string) {
	if in.log == nil {
		refuse(w, http.StatusNotFound, "this installation keeps no event log")
		return
	}
	v := r.URL.Query()
	q := eventlog.Query{Text: v.Get("q"), Origins: v["origin"], Levels: v["level"]}
	for name, to := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if s := v.Get(name); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				refuse(w, http.StatusBadRequest, name+" is not a time like 2026-12-29T12:00:00Z")
				return
			}
			*to = t
		}
	}
	q.Before, _ = strconv.ParseInt(v.Get("before"), 10, 64)
	q.After, _ = strconv.ParseInt(v.Get("after"), 10, 64)
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	es, err := in.log.Find(q)
	if err != nil {
		logEvent("log_query_failed", "error", err.Error())
		refuse(w, http.StatusInternalServerError, "the event log could not be searched")
		return
	}
	origins, _ := in.log.Origins()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"events": es, "origins": origins})
}

// settingsOf is where a part's settings stand in torhaus.yaml, for the button
// that opens them there. "" for a part that has none.
func settingsOf(id string) string {
	switch id {
	case "harness":
		return "agents.worker"
	case "research":
		return "agents.research"
	case "fetch", "web":
		return "agents.research.sites"
	case "gateway", "model":
		return "inference"
	case "trusted-gateway", "trusted-model":
		return "trusted"
	case "harness-proxy":
		return "firewall"
	case "review":
		return "git.review"
	case "git", "repositories":
		return "git"
	case "packages", "registries":
		return "packages"
	case "keystore", "admin", "watchman":
		return id
	}
	if strings.HasPrefix(id, "vm-") {
		return "agents"
	}
	return ""
}
