package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// A host name or an address, with an optional port. The Host header is
// written into what the client is told, so nothing else is let through.
var hostLike = regexp.MustCompile(`^([A-Za-z0-9.-]{1,253}|\[[0-9A-Fa-f:.]{2,45}\])(:[0-9]{1,5})?$`)

// webClient serves a Matrix web client's files from dir under prefix, to be
// read and never written. One file is not taken from disk: the client's
// configuration. The door writes it for each request, and it says that the
// homeserver is this door, at the address the browser came by. No other
// homeserver can be typed in, and there are no guests.
//
// This is for installations a human wants to try with nothing but a browser.
// The client is third-party code that runs in that browser, with whatever the
// human types into it.
func webClient(prefix, dir string) http.Handler {
	files := http.StripPrefix(prefix, http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "the client is read, not written", http.StatusMethodNotAllowed)
			return
		}
		if req.URL.Path == prefix {
			http.Redirect(w, req, prefix+"/", http.StatusFound)
			return
		}
		h := w.Header()
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
		rest := strings.TrimPrefix(req.URL.Path, prefix)
		if rest == "/config.json" {
			if !hostLike.MatchString(req.Host) {
				http.Error(w, "that is not a host name", http.StatusBadRequest)
				return
			}
			h.Set("Content-Type", "application/json")
			h.Set("Cache-Control", "no-cache")
			json.NewEncoder(w).Encode(map[string]any{
				"default_server_config": map[string]any{"m.homeserver": map[string]any{"base_url": "https://" + req.Host}},
				"disable_custom_urls":   true,
				"disable_guests":        true,
				"disable_3pid_login":    true,
				"default_federate":      false,
				"brand":                 "Torhaus",
				"room_directory":        map[string]any{"servers": []string{}},
				"show_labs_settings":    false,
			})
			return
		}
		if rest == "/" || rest == "/index.html" {
			h.Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, req)
	})
}
