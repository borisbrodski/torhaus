package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSettings(t *testing.T) (*settings, *http.ServeMux, *[]string) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.env"), []byte("# mine\nTORHAUS_REJECT_LIMIT=9\nTORHAUS_MODEL_NAME=general\nTORHAUS_MODEL_BASE_URL=http://x/v1\nTORHAUS_MODEL_TEMPERATURE=0\nTORHAUS_GUEST_MODEL_BASE_URL=http://10.0.0.1:8080/v1\n"), 0o600)
	var ran []string
	s := &settings{
		conf: dir,
		verify: func(u, p string) (string, error) {
			if u == "boris" && p == "right" {
				return "@boris:t", nil
			}
			return "", errors.New("no")
		},
		approvers: func() map[string]bool { return map[string]bool{"@boris:t": true} },
		apply: func() (string, error) {
			ran = append(ran, "apply")
			return "applied", nil
		},
	}
	mux := http.NewServeMux()
	s.routes(mux, "/admin")
	return s, mux, &ran
}

func call(t *testing.T, mux *http.ServeMux, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestAFirstFileIsMadeFromConfigEnv(t *testing.T) {
	_, mux, _ := newSettings(t)
	code, out := call(t, mux, "GET", "/admin/api/config", nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	text, _ := out["text"].(string)
	if !strings.Contains(text, "reject_limit: 9") || !strings.Contains(text, "temperature: 0") {
		t.Fatalf("text = %q", text)
	}
	if out["new"] != true {
		t.Error("a file that does not exist yet must say so")
	}
	if s, _ := out["schema"].(map[string]any); s["title"] == nil {
		t.Error("the schema is not served with the file")
	}
}

func TestCheckNamesProblems(t *testing.T) {
	_, mux, _ := newSettings(t)
	code, out := call(t, mux, "POST", "/admin/api/config/check", map[string]string{"text": "firewall:\n  reject_limit: many\n"})
	if code != 200 {
		t.Fatal(code)
	}
	if p, _ := out["problems"].([]any); len(p) != 1 {
		t.Fatalf("problems = %v", out["problems"])
	}
}

func TestSavingAlwaysAsksForALogin(t *testing.T) {
	s, mux, _ := newSettings(t)
	for _, who := range []map[string]any{
		{"text": "firewall:\n  reject_limit: 4\n"},
		{"text": "firewall:\n  reject_limit: 4\n", "user": "boris", "password": "wrong"},
		{"text": "firewall:\n  reject_limit: 4\n", "user": "mallory", "password": "right"},
	} {
		if code, out := call(t, mux, "POST", "/admin/api/config/save", who); code != http.StatusForbidden {
			t.Errorf("%v: %d %v", who, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(s.conf, "torhaus.yaml")); err == nil {
		t.Fatal("a refused save wrote the file")
	}
}

func TestAFileWithProblemsIsNotSaved(t *testing.T) {
	s, mux, _ := newSettings(t)
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "firewall:\n  reject_limit: many\n", "user": "boris", "password": "right"})
	if code != http.StatusUnprocessableEntity || out["problems"] == nil {
		t.Fatal(code, out)
	}
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	if !strings.Contains(string(env), "TORHAUS_REJECT_LIMIT=9") {
		t.Fatal("config.env changed")
	}
}

func TestSavingWritesTheFileTheEnvAndHermes(t *testing.T) {
	s, mux, ran := newSettings(t)
	text := "inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.3\nagents:\n  worker:\n    inference: m\n    harness:\n      timezone: Europe/Berlin\n      extra:\n        some_new_option: true\n"
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": text, "user": "boris", "password": "right"})
	if code != 200 {
		t.Fatal(code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(s.conf, "torhaus.yaml")); string(b) != text {
		t.Fatalf("torhaus.yaml = %q", b)
	}
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	for _, want := range []string{"# mine", "TORHAUS_MODEL_TEMPERATURE=0.3", "TORHAUS_GUEST_MODEL_BASE_URL=http://10.0.0.1:8080/v1"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("config.env lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(string(env), "TORHAUS_REJECT_LIMIT") {
		t.Errorf("firewall.reject_limit is no longer in the file, so it must leave config.env:\n%s", env)
	}
	var h map[string]any
	b, _ := os.ReadFile(filepath.Join(s.conf, "hermes.json"))
	if json.Unmarshal(b, &h) != nil || h["timezone"] != "Europe/Berlin" || h["some_new_option"] != true {
		t.Fatalf("hermes.json = %s", b)
	}
	// What changed is said in the settings' own words.
	next, _ := out["next"].(map[string]any)
	got := fmt.Sprint(next["apply"])
	for _, want := range []string{"agents.worker: temperature", "firewall.reject_limit", "agents.worker: harness"} {
		if !strings.Contains(got, want) {
			t.Errorf("changed = %v, lacks %s", got, want)
		}
	}
	if strings.Contains(got, "agents.worker: model") {
		t.Errorf("the model's name did not change: %v", got)
	}
	if len(*ran) != 0 {
		t.Error("applied without being asked")
	}
}

func TestEverySaveKeepsThePreviousVersion(t *testing.T) {
	s, mux, _ := newSettings(t)
	for _, v := range []string{"firewall:\n  reject_limit: 2\n", "firewall:\n  reject_limit: 3\n", "firewall:\n  reject_limit: 4\n"} {
		if code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": v, "user": "boris", "password": "right"}); code != 200 {
			t.Fatal(code, out)
		}
	}
	_, out := call(t, mux, "GET", "/admin/api/config", nil)
	vs, _ := out["versions"].([]any)
	if len(vs) != 2 {
		t.Fatalf("versions = %v", vs)
	}
	name := vs[0].(map[string]any)["name"].(string)
	code, old := call(t, mux, "GET", "/admin/api/config/version?name="+name, nil)
	if code != 200 || old["text"] != "firewall:\n  reject_limit: 3\n" {
		t.Fatalf("newest old version: %d %v", code, old)
	}
	if code, _ := call(t, mux, "GET", "/admin/api/config/version?name=../config.env", nil); code != http.StatusBadRequest {
		t.Fatalf("a path outside the versions was served: %d", code)
	}
	_ = s
}

func TestApplyRunsOnlyWhenAsked(t *testing.T) {
	_, mux, ran := newSettings(t)
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.2\nagents:\n  worker:\n    inference: m\n", "user": "boris", "password": "right", "apply": true})
	if code != 200 || len(*ran) != 1 || out["applied"] != "applied" {
		t.Fatal(code, out, *ran)
	}
}

func TestDriftIsShown(t *testing.T) {
	s, mux, _ := newSettings(t)
	call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.3\nagents:\n  worker:\n    inference: m\n", "user": "boris", "password": "right"})
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	os.WriteFile(filepath.Join(s.conf, "config.env"), []byte(strings.Replace(string(env), "TEMPERATURE=0.3", "TEMPERATURE=0", 1)), 0o600)
	_, out := call(t, mux, "GET", "/admin/api/config", nil)
	if d, _ := out["drift"].([]any); len(d) != 1 || d[0] != "agents.worker: temperature" {
		t.Fatalf("drift = %v", out["drift"])
	}
}

func TestTheGitSectionIsWrittenToGitJSONAndRemovedWithIt(t *testing.T) {
	s, mux, _ := newSettings(t)
	text := "git:\n  remotes:\n    - name: proj\n      url: https://github.com/example/proj.git\n      fetch: true\n      push:\n        branches: [candidate]\n        hold: always\n"
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": text, "user": "boris", "password": "right"})
	if code != 200 {
		t.Fatal(code, out)
	}
	b, err := os.ReadFile(filepath.Join(s.conf, "git.json"))
	if err != nil || !strings.Contains(string(b), `"branches": [`) {
		t.Fatalf("git.json: %v %s", err, b)
	}
	if next, _ := out["next"].(map[string]any); !strings.Contains(fmt.Sprint(next["apply"]), "git") {
		t.Errorf("the change of git.json is not reported: %v", out["next"])
	}
	code, _ = call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.3\nagents:\n  worker:\n    inference: m\n", "user": "boris", "password": "right"})
	if code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(s.conf, "git.json")); err == nil {
		t.Error("git.json is still there without a git section")
	}
}

const oldForm = "model:\n  name: general\n  temperature: 0.3\nagent:\n  task_hours: 12\n"

func TestAnOldFileIsShownInTodaysFormAndSaidSo(t *testing.T) {
	s, mux, _ := newSettings(t)
	os.WriteFile(filepath.Join(s.conf, "torhaus.yaml"), []byte(oldForm), 0o600)
	_, out := call(t, mux, "GET", "/admin/api/config", nil)
	if text, _ := out["text"].(string); out["converted"] != true || !strings.Contains(text, "agents:") || out["problems"] != nil {
		t.Fatalf("%v", out)
	}
	if b, _ := os.ReadFile(filepath.Join(s.conf, "torhaus.yaml")); string(b) != oldForm {
		t.Error("looking at the settings changed the file")
	}
}

func TestAnOpenInstallationSavesWithoutALogin(t *testing.T) {
	s, mux, _ := newSettings(t)
	s.open = true
	if code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "firewall:\n  reject_limit: 4\n"}); code != 200 {
		t.Fatal(code, out)
	}
	r := httptest.NewRequest("POST", "/admin/api/config/save", strings.NewReader(`{"text":"firewall: {}"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("another site's page saved the settings: %d", w.Code)
	}
}

func TestTheInstallerWritesWhatTheFileSays(t *testing.T) {
	s, _, _ := newSettings(t)
	file := filepath.Join(s.conf, "torhaus.yaml")
	os.WriteFile(file, []byte(oldForm), 0o600)
	if code := configCommand([]string{"write", "-conf", s.conf}); code != 0 {
		t.Fatal(code)
	}
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	now, _ := os.ReadFile(file)
	if !strings.Contains(string(env), "TORHAUS_AGENT_TASK_HOURS=12") || !strings.Contains(string(now), "agents:") || len(s.list()) != 1 {
		t.Errorf("%s\n%s\nkept: %v", env, now, s.list())
	}
	rules := filepath.Join(t.TempDir(), "rules")
	os.WriteFile(rules, []byte("1. Nothing secret.\n"), 0o600)
	if code := configCommand([]string{"set", "-conf", s.conf, "constitution", rules}); code != 0 {
		t.Fatal(code)
	}
	if now, _ = os.ReadFile(file); !strings.Contains(string(now), "1. Nothing secret.") {
		t.Errorf("%s", now)
	}
	if code := configCommand([]string{"set", "-conf", s.conf, "admin.actions", "open"}); code != 0 {
		t.Fatal(code)
	}
	if code := configCommand([]string{"set", "-conf", s.conf, "admin.actions", "wide-open"}); code == 0 {
		t.Error("a word the settings do not know was taken")
	}
	if now, _ = os.ReadFile(file); !strings.Contains(string(now), "actions: open") {
		t.Errorf("%s", now)
	}
	os.WriteFile(file, []byte("firewall:\n  reject_limit: many\n"), 0o600)
	if code := configCommand([]string{"write", "-conf", s.conf}); code == 0 {
		t.Error("a file with a problem was applied")
	}
}
