package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"torhaus/internal/config"
)

// settings is the advanced view's file: torhaus.yaml, checked against the
// schema before a byte is written. Reading it needs only the page; saving it
// needs a Matrix login of an approver every time, unless the installation is
// open (admin.actions: open), which is for tests only.
type settings struct {
	conf      string // ~/.config/torhaus: torhaus.yaml, config.env, hermes.json
	verify    func(user, password string) (string, error)
	approvers func() map[string]bool
	apply     func() (string, error) // torhaus config apply; nil: not offered
	open      bool                   // an open installation asks nobody who they are
}

const keepVersions = 20

// openUser is who decided on an installation that asks nobody.
const openUser = "somebody at the open admin page"

var versionName = regexp.MustCompile(`^torhaus-[0-9]{8}-[0-9]{6}(-[0-9]+)?\.yaml$`)

func (s *settings) file() string     { return filepath.Join(s.conf, "torhaus.yaml") }
func (s *settings) env() string      { return filepath.Join(s.conf, "config.env") }
func (s *settings) versions() string { return filepath.Join(s.conf, "config-versions") }

func (s *settings) routes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc(prefix+"/api/config", s.get)
	mux.HandleFunc(prefix+"/api/config/check", s.check)
	mux.HandleFunc(prefix+"/api/config/save", s.save)
	mux.HandleFunc(prefix+"/api/config/version", s.version)
}

func (s *settings) get(w http.ResponseWriter, r *http.Request) {
	envText, _ := os.ReadFile(s.env())
	env := config.ReadEnv(string(envText))
	out := map[string]any{"schema": json.RawMessage(config.SchemaJSON), "versions": s.list(), "can_apply": s.apply != nil, "open": s.open}
	text, err := os.ReadFile(s.file())
	if err != nil {
		out["text"], out["new"] = config.First(env, config.ReadTexts(s.conf)), true
	} else {
		now, converted := config.Migrate(string(text), config.ReadTexts(s.conf))
		out["text"] = now
		if c, problems := config.Check([]byte(now)); c != nil {
			if converted {
				out["converted"] = true
			}
			out["drift"] = append(c.Drift(env), textDrift(c, s.conf)...)
		} else {
			out["problems"] = problems
		}
	}
	applies := map[string]string{}
	for _, st := range config.EnvSettings() {
		applies[st.Path] = st.Applies
	}
	out["applies"] = applies
	writeJSON(w, out)
}

// fileMeans says in the settings' words what a generated file holds.
var fileMeans = map[string]string{
	"constitution.md":          "constitution",
	"agent-prompt.md":          "agents.worker: prompt",
	"agent-prompt-research.md": "agents.research: prompt",
	"hermes.json":              "agents.worker: harness",
	"hermes-research.json":     "agents.research: harness",
	"git.json":                 "git",
}

// textDrift names the texts that were changed in their own file since the save.
func textDrift(c *config.Config, dir string) []string {
	var d []string
	files := c.Files()
	for _, f := range config.Texts {
		want, ok := files[f]
		b, err := os.ReadFile(filepath.Join(dir, f))
		if ok && err == nil && string(b) != want {
			d = append(d, fileMeans[f])
		}
	}
	sort.Strings(d)
	return d
}

func readText(r *http.Request) (map[string]any, string, bool) {
	var req map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req) != nil {
		return nil, "", false
	}
	text, ok := req["text"].(string)
	return req, text, ok
}

func (s *settings) check(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	_, text, ok := readText(r)
	if !ok {
		http.Error(w, "the request is not JSON with a text", http.StatusBadRequest)
		return
	}
	_, problems := config.Check([]byte(text))
	if problems == nil {
		problems = []config.Problem{}
	}
	writeJSON(w, map[string]any{"problems": problems})
}

func refuseJSON(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *settings) save(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		refuseJSON(w, http.StatusMethodNotAllowed, "POST")
		return
	}
	req, text, ok := readText(r)
	if !ok {
		refuseJSON(w, http.StatusBadRequest, "the request is not JSON with a text")
		return
	}
	id := openUser
	if !s.open {
		user, _ := req["user"].(string)
		password, _ := req["password"].(string)
		if user == "" || password == "" {
			refuseJSON(w, http.StatusForbidden, "saving the settings needs your Matrix name and password")
			return
		}
		var err error
		if id, err = s.verify(user, password); err != nil {
			logEvent("admin_config_refused", "user", user, "reason", "login failed")
			refuseJSON(w, http.StatusForbidden, "that name and password were not accepted")
			return
		}
		if !s.approvers()[id] {
			logEvent("admin_config_refused", "user", id, "reason", "not an approver")
			refuseJSON(w, http.StatusForbidden, "this account may not change the settings")
			return
		}
	} else if !sameOrigin(r) {
		refuseJSON(w, http.StatusForbidden, "this request does not come from the admin page")
		return
	}
	c, problems := config.Check([]byte(text))
	if c == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string]any{"error": "the file has problems; nothing was saved", "problems": problems})
		return
	}

	// What it was, to say what changed.
	envText, _ := os.ReadFile(s.env())
	before := config.ReadEnv(string(envText))
	if old, err := os.ReadFile(s.file()); err == nil && string(old) != text {
		if err := s.keep(old); err != nil {
			refuseJSON(w, http.StatusInternalServerError, "the previous version could not be kept: "+err.Error())
			return
		}
	}
	if err := config.WriteFile(s.file(), []byte(text)); err != nil {
		refuseJSON(w, http.StatusInternalServerError, "not saved: "+err.Error())
		return
	}
	files, err := c.Write(s.conf)
	if err != nil {
		refuseJSON(w, http.StatusInternalServerError, "saved, but not everything could be written from it: "+err.Error())
		return
	}
	after := c.Env()
	changed := []string{}
	for _, st := range config.EnvSettings() {
		a, inA := before[st.Env]
		b, inB := after[st.Env]
		if inA != inB || !config.Same(a, b) {
			changed = append(changed, st.Path)
		}
	}
	for _, f := range files {
		if f != "config.env" {
			changed = append(changed, fileMeans[f])
		}
	}
	next := map[string]any{"apply": changed}
	logEvent("admin_config_saved", "user", id, "changed", strings.Join(changed, ","))
	out := map[string]any{"saved": true, "next": next}
	if apply, _ := req["apply"].(bool); apply && s.apply != nil {
		res, err := s.apply()
		out["applied"] = res
		if err != nil {
			out["apply_error"] = err.Error()
		}
		logEvent("admin_config_applied", "user", id, "ok", strconv.FormatBool(err == nil))
	}
	writeJSON(w, out)
}

// keep puts the file as it was into config-versions, and drops the oldest
// beyond keepVersions.
func (s *settings) keep(old []byte) error {
	if err := os.MkdirAll(s.versions(), 0o700); err != nil {
		return err
	}
	base := "torhaus-" + time.Now().Format("20060102-150405")
	name := base + ".yaml"
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(s.versions(), name)); os.IsNotExist(err) {
			break
		}
		name = base + "-" + strconv.Itoa(i) + ".yaml"
	}
	if err := os.WriteFile(filepath.Join(s.versions(), name), old, 0o600); err != nil {
		return err
	}
	all := s.list()
	for _, v := range all[min(len(all), keepVersions):] {
		os.Remove(filepath.Join(s.versions(), v["name"]))
	}
	return nil
}

// list is the kept versions, newest first.
func (s *settings) list() []map[string]string {
	entries, _ := os.ReadDir(s.versions())
	type v struct {
		name string
		at   time.Time
	}
	var vs []v
	for _, e := range entries {
		if !versionName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		vs = append(vs, v{e.Name(), info.ModTime()})
	}
	sort.Slice(vs, func(i, j int) bool {
		if !vs[i].at.Equal(vs[j].at) {
			return vs[i].at.After(vs[j].at)
		}
		return vs[i].name > vs[j].name
	})
	out := []map[string]string{}
	for _, x := range vs {
		out = append(out, map[string]string{"name": x.name, "at": x.at.Format(time.RFC3339)})
	}
	return out
}

func (s *settings) version(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !versionName.MatchString(name) {
		refuseJSON(w, http.StatusBadRequest, "no such version")
		return
	}
	b, err := os.ReadFile(filepath.Join(s.versions(), name))
	if err != nil {
		refuseJSON(w, http.StatusNotFound, "no such version")
		return
	}
	writeJSON(w, map[string]any{"name": name, "text": string(b)})
}
