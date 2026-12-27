package main

import (
	"bytes"
	"encoding/json"
	"errors"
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
	os.WriteFile(filepath.Join(dir, "config.env"), []byte("# mine\nTORHAUS_VM_MEM_MB=2048\nTORHAUS_MODEL_TEMPERATURE=0\nTORHAUS_GUEST_MODEL_BASE_URL=http://10.0.0.1:8080/v1\n"), 0o600)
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
	if !strings.Contains(text, "memory_mb: 2048") || !strings.Contains(text, "temperature: 0") {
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
	code, out := call(t, mux, "POST", "/admin/api/config/check", map[string]string{"text": "vm:\n  vcpus: many\n"})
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
		{"text": "vm:\n  vcpus: 4\n"},
		{"text": "vm:\n  vcpus: 4\n", "user": "boris", "password": "wrong"},
		{"text": "vm:\n  vcpus: 4\n", "user": "mallory", "password": "right"},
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
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "vm:\n  vcpus: many\n", "user": "boris", "password": "right"})
	if code != http.StatusUnprocessableEntity || out["problems"] == nil {
		t.Fatal(code, out)
	}
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	if !strings.Contains(string(env), "TORHAUS_VM_MEM_MB=2048") {
		t.Fatal("config.env changed")
	}
}

func TestSavingWritesTheFileTheEnvAndHermes(t *testing.T) {
	s, mux, ran := newSettings(t)
	text := "model:\n  temperature: 0.3\nhermes:\n  timezone: Europe/Berlin\n  extra:\n    some_new_option: true\n"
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
	if strings.Contains(string(env), "TORHAUS_VM_MEM_MB") {
		t.Errorf("vm.memory_mb is no longer in the file, so it must leave config.env:\n%s", env)
	}
	var h map[string]any
	b, _ := os.ReadFile(filepath.Join(s.conf, "hermes.json"))
	if json.Unmarshal(b, &h) != nil || h["timezone"] != "Europe/Berlin" || h["some_new_option"] != true {
		t.Fatalf("hermes.json = %s", b)
	}
	// What has to happen next is said, by kind.
	next, _ := out["next"].(map[string]any)
	if a, _ := next["apply"].([]any); len(a) != 1 || a[0] != "model.temperature" {
		t.Errorf("apply = %v", next["apply"])
	}
	if a, _ := next["reinstall"].([]any); len(a) != 1 || a[0] != "vm.memory_mb" {
		t.Errorf("reinstall = %v", next["reinstall"])
	}
	if next["hermes"] != true {
		t.Error("a changed hermes section must say the agents restart")
	}
	if len(*ran) != 0 {
		t.Error("applied without being asked")
	}
}

func TestEverySaveKeepsThePreviousVersion(t *testing.T) {
	s, mux, _ := newSettings(t)
	for _, v := range []string{"vm:\n  vcpus: 2\n", "vm:\n  vcpus: 3\n", "vm:\n  vcpus: 4\n"} {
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
	if code != 200 || old["text"] != "vm:\n  vcpus: 3\n" {
		t.Fatalf("newest old version: %d %v", code, old)
	}
	if code, _ := call(t, mux, "GET", "/admin/api/config/version?name=../config.env", nil); code != http.StatusBadRequest {
		t.Fatalf("a path outside the versions was served: %d", code)
	}
	_ = s
}

func TestApplyRunsOnlyWhenAsked(t *testing.T) {
	_, mux, ran := newSettings(t)
	code, out := call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "model:\n  temperature: 0.2\n", "user": "boris", "password": "right", "apply": true})
	if code != 200 || len(*ran) != 1 || out["applied"] != "applied" {
		t.Fatal(code, out, *ran)
	}
}

func TestDriftIsShown(t *testing.T) {
	s, mux, _ := newSettings(t)
	call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "model:\n  temperature: 0.3\n", "user": "boris", "password": "right"})
	env, _ := os.ReadFile(filepath.Join(s.conf, "config.env"))
	os.WriteFile(filepath.Join(s.conf, "config.env"), []byte(strings.Replace(string(env), "TEMPERATURE=0.3", "TEMPERATURE=0", 1)), 0o600)
	_, out := call(t, mux, "GET", "/admin/api/config", nil)
	if d, _ := out["drift"].([]any); len(d) != 1 || d[0] != "model.temperature" {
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
	if next, _ := out["next"].(map[string]any); next["git"] != true {
		t.Errorf("the change of git.json is not reported: %v", out["next"])
	}
	code, _ = call(t, mux, "POST", "/admin/api/config/save", map[string]any{"text": "model:\n  temperature: 0.3\n", "user": "boris", "password": "right"})
	if code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(s.conf, "git.json")); err == nil {
		t.Error("git.json is still there without a git section")
	}
}
