package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoToolsNoFilesAndTheBriefingSaysSo(t *testing.T) {
	h := &harness{home: t.TempDir(), workspace: "/workspace", st: state{Model: "general"}}
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".npmrc", ".gradle/init.d/torhaus-mirror.gradle", ".m2/settings.xml", ".gitconfig"} {
		if _, err := os.Stat(filepath.Join(h.home, f)); err == nil {
			t.Errorf("%s written without a mirror or a git gateway", f)
		}
	}
	b := h.briefing("x")
	if strings.Contains(b, "package mirror") || strings.Contains(b, "git gateway") {
		t.Error("the briefing names parts this sandbox does not have")
	}
}

func TestMirrorPointsNpmGradleAndMavenAtIt(t *testing.T) {
	h := &harness{home: t.TempDir(), workspace: "/workspace", packagesListen: "127.0.0.1:8083"}
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	npmrc, _ := os.ReadFile(filepath.Join(h.home, ".npmrc"))
	for _, want := range []string{"registry=http://127.0.0.1:8083/npm/", "audit=false", "fund=false", "update-notifier=false"} {
		if !strings.Contains(string(npmrc), want) {
			t.Errorf(".npmrc lacks %q:\n%s", want, npmrc)
		}
	}
	gradle, _ := os.ReadFile(filepath.Join(h.home, ".gradle", "init.d", "torhaus-mirror.gradle"))
	for _, want := range []string{"http://127.0.0.1:8083/maven/", "allowInsecureProtocol", "pluginManagement"} {
		if !strings.Contains(string(gradle), want) {
			t.Errorf("init script lacks %q", want)
		}
	}
	m2, _ := os.ReadFile(filepath.Join(h.home, ".m2", "settings.xml"))
	if !strings.Contains(string(m2), "<mirrorOf>*</mirrorOf>") {
		t.Errorf("settings.xml:\n%s", m2)
	}
	seed := filepath.Join(h.home, "bin", "torhaus-gradle-seed")
	if fi, err := os.Stat(seed); err != nil || fi.Mode()&0o100 == 0 {
		t.Errorf("no runnable %s", seed)
	}
	b := h.briefing("x")
	if !strings.Contains(b, "package mirror") || !strings.Contains(b, "torhaus-gradle-seed") || !strings.Contains(b, "held") {
		t.Errorf("briefing does not explain the mirror:\n%s", b)
	}
}

func TestGitGatewayRemotesBecomeInsteadOfAndBriefing(t *testing.T) {
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torhaus/remotes" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []map[string]any{{
			"name": "proj", "url": "https://github.com/example/proj.git", "fetch": true,
			"push": map[string]any{"branches": []string{"candidate"}, "paths": []string{"vault/findings/**", "tests/field/"}, "hold": "always"},
		}}})
	}))
	defer gw.Close()
	h := &harness{home: t.TempDir(), workspace: "/workspace", gitListen: strings.TrimPrefix(gw.URL, "http://")}
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	gc, _ := os.ReadFile(filepath.Join(h.home, ".gitconfig"))
	want := `[url "` + gw.URL + `/proj.git"]` + "\n\tinsteadOf = https://github.com/example/proj.git"
	if !strings.Contains(string(gc), want) {
		t.Errorf(".gitconfig lacks the redirect:\n%s", gc)
	}
	b := h.briefing("x")
	for _, s := range []string{"git gateway", "https://github.com/example/proj.git", "candidate", "vault/findings/**", "held for a human"} {
		if !strings.Contains(b, s) {
			t.Errorf("briefing lacks %q:\n%s", s, b)
		}
	}
}

func TestReviewResultFromTheSystemAccountIsATask(t *testing.T) {
	h := &harness{st: state{System: "@torhaus:test", Approvers: []string{"@boris:test"}}}
	if !h.systemTask("@torhaus:test", "🔁 Push #3 to proj candidate was refused by @boris:test") {
		t.Error("a review result was not taken as a task")
	}
	if h.systemTask("@torhaus:test", "⚠️ Held, not delivered") {
		t.Error("any message of the system account became a task")
	}
	if h.systemTask("@mallory:test", "🔁 Push #3 was approved") {
		t.Error("someone else's message with the mark became a task")
	}
	h.st.System = ""
	if h.systemTask("@torhaus:test", "🔁 Push #3") {
		t.Error("without a system account configured, nothing should be a task")
	}
}
