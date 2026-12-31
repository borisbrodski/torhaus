package main

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	// Regression, 2026-12-29 on t1: a sample's own staging repository, a
	// folder in the workspace, was turned into the mirror, and the plugin
	// built there could not be found. A folder needs no network.
	if !strings.Contains(string(gradle), "scheme == 'file'") {
		t.Errorf("init script redirects folders too:\n%s", gradle)
	}
	m2, _ := os.ReadFile(filepath.Join(h.home, ".m2", "settings.xml"))
	if !strings.Contains(string(m2), "<mirrorOf>external:*</mirrorOf>") {
		t.Errorf("settings.xml mirrors folders too:\n%s", m2)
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
	replace := true
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torhaus/remotes" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []map[string]any{{
			"name": "proj", "url": "https://github.com/example/proj.git", "fetch": true,
			"push": map[string]any{"branches": []string{"candidate"}, "paths": []string{"vault/findings/**", "tests/field/"}, "hold": "always", "replace_waiting": replace},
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
	if !strings.Contains(string(gc), "forkPoint = false") {
		t.Errorf(".gitconfig lets a rebase drop the agent's commits:\n%s", gc)
	}
	b := h.briefing("x")
	for _, s := range []string{"git gateway", "https://github.com/example/proj.git", "candidate", "vault/findings/**", "held for a human", "refs/upstream/<branch>", "git push --force origin HEAD:<branch>"} {
		if !strings.Contains(b, s) {
			t.Errorf("briefing lacks %q:\n%s", s, b)
		}
	}
	// It is told what holds here, not what could be.
	replace = false
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	if b := h.briefing("x"); !strings.Contains(b, "no force push") || strings.Contains(b, "--force") {
		t.Errorf("replacing is off, but the briefing says:\n%s", b)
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

// Regression, 2026-12-27 on t1: the harness started before the git gateway's
// socket was there, and never learned the remotes. It looks again at each task.
func TestRemotesAreLookedUpAgainWhenMissing(t *testing.T) {
	h := &harness{home: t.TempDir(), workspace: "/workspace", gitListen: "127.0.0.1:1"} // nothing listens
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	if len(h.gitRemotes) != 0 {
		t.Fatal("remotes from nowhere")
	}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"remotes": []map[string]any{{"name": "proj", "url": "https://github.com/example/proj.git", "fetch": true}}})
	}))
	defer gw.Close()
	h.gitListen = strings.TrimPrefix(gw.URL, "http://")
	h.refreshTools()
	if len(h.gitRemotes) != 1 {
		t.Fatal("the remotes were not looked up again")
	}
	if gc, _ := os.ReadFile(filepath.Join(h.home, ".gitconfig")); !strings.Contains(string(gc), "insteadOf = https://github.com/example/proj.git") {
		t.Errorf(".gitconfig: %s", gc)
	}
}

// Regression, 2026-12-27 on t1: a wrapper that finds the zip but no unpacked
// distribution checks its download address first, which fails without a
// network. The seed unpacks it and writes the marker the wrapper looks for.
func TestGradleSeedUnpacksAndMarks(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	if _, err := exec.LookPath("unzip"); err != nil {
		t.Skip("no unzip")
	}
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	hdr := &zip.FileHeader{Name: "gradle-1.0/bin/gradle", Method: zip.Deflate}
	hdr.SetMode(0o755)
	f, _ := zw.CreateHeader(hdr)
	_, _ = f.Write([]byte("#!/bin/sh\necho gradle\n"))
	_ = zw.Close()
	sum := sha256.Sum256(zipBuf.Bytes())
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gradle-dist/gradle-1.0-bin.zip" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zipBuf.Bytes())
	}))
	defer mirror.Close()

	home, project, guh := t.TempDir(), t.TempDir(), t.TempDir()
	url := "https://services.gradle.org/distributions/gradle-1.0-bin.zip"
	writeT := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(s), 0o644)
	}
	writeT(filepath.Join(project, "gradle", "wrapper", "gradle-wrapper.properties"),
		"distributionUrl=https\\://services.gradle.org/distributions/gradle-1.0-bin.zip\ndistributionSha256Sum="+hex.EncodeToString(sum[:])+"\n")
	h := &harness{home: home, packagesListen: strings.TrimPrefix(mirror.URL, "http://")}
	if err := h.writeToolConfig(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(home, "bin", "torhaus-gradle-seed"), project)
	cmd.Env = append(os.Environ(), "GRADLE_USER_HOME="+guh)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// The wrapper's folder: the MD5 of the address, in base 36.
	md := md5.Sum([]byte(url))
	dir := filepath.Join(guh, "wrapper", "dists", "gradle-1.0-bin", new(big.Int).SetBytes(md[:]).Text(36))
	for _, p := range []string{"gradle-1.0-bin.zip", "gradle-1.0-bin.zip.ok", "gradle-1.0/bin/gradle"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, "gradle-1.0", "bin", "gradle")); err == nil && fi.Mode()&0o100 == 0 {
		t.Error("the gradle script lost its executable bit")
	}
}

// Regression, 2026-12-27 on t1: Java takes its home from the user database,
// which says /workspace in the sandbox, so Gradle looked for its wrapper and
// init scripts there. The task's environment names Gradle's home outright.
func TestTaskEnvironmentNamesGradlesHome(t *testing.T) {
	h := &harness{home: "/home/agent", packagesListen: "127.0.0.1:8083"}
	env := strings.Join(h.toolEnv(), "\n")
	if !strings.Contains(env, "GRADLE_USER_HOME=/home/agent/.gradle") {
		t.Errorf("env: %s", env)
	}
	if (&harness{home: "/home/agent"}).toolEnv() != nil {
		t.Error("tool variables without the mirror")
	}
}

// The agent's way into the conversation about a push, against a gateway that
// answers like the real one; and gone again when there is no review server.
func TestTheReviewCommand(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	reviews := true
	var last atomic.Value
	last.Store("")
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torhaus/remotes":
			_ = json.NewEncoder(w).Encode(map[string]any{"reviews": reviews, "reply": reviews, "remotes": []map[string]any{{
				"name": "proj", "url": "https://github.com/example/proj.git", "fetch": true, "push": map[string]any{"branches": []string{"candidate"}, "hold": "always"}}}})
		case "/torhaus/reviews":
			_, _ = w.Write([]byte(`{"reviews":[{"id":"proj#1","push":3,"branch":"candidate","status":"held"}]}`))
		case "/torhaus/reviews/show":
			_ = json.NewEncoder(w).Encode(map[string]string{"text": "shown " + r.URL.Query().Get("id") + "\n"})
		case "/torhaus/reviews/reply":
			b, _ := io.ReadAll(r.Body)
			posted := string(b)
			last.Store(posted)
			if strings.Contains(posted, "secret") {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"error":"something like a credential"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer gw.Close()
	h := &harness{home: t.TempDir(), workspace: "/workspace", gitListen: strings.TrimPrefix(gw.URL, "http://")}
	h.refreshTools()
	cmd := filepath.Join(h.home, "bin", "torhaus-review")
	say := func(args ...string) string { out, _ := exec.Command(cmd, args...).CombinedOutput(); return string(out) }
	if out := say(); !strings.Contains(out, "proj#1  push #3 for candidate: held") {
		t.Error(out)
	}
	if out := say("show", "proj#1"); out != "shown proj#1\n" {
		t.Error(out)
	}
	if out := say("reply", "proj#1", "--to", "c12", "A leftover."); out != "posted in proj#1\n" || !strings.Contains(last.Load().(string), `"to": 12`) || !strings.Contains(last.Load().(string), "A leftover.") {
		t.Error(out, last.Load())
	}
	if out := say("reply", "proj#1", "my secret"); !strings.Contains(out, "something like a credential") {
		t.Error(out)
	}
	if out := say("merge", "proj#1"); !strings.Contains(out, "usage") {
		t.Error(out)
	}
	if b := h.briefing("x"); !strings.Contains(b, "torhaus-review reply") {
		t.Error("the briefing does not name the command")
	}
	reviews = false
	h.refreshTools()
	if _, err := os.Stat(cmd); err == nil || strings.Contains(h.briefing("x"), "torhaus-review") {
		t.Error("the command stays without a review server")
	}
}

// Regression, 2026-12-29 on t3: the gateway was still copying a repository when
// the sandbox started, and git stayed without its redirect until the next task.
func TestRemotesArriveWithoutATask(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	h := &harness{home: t.TempDir(), workspace: "/workspace", gitListen: addr}
	go h.awaitRemotes(10*time.Millisecond, 5*time.Second)
	time.Sleep(50 * time.Millisecond)
	if l, err = net.Listen("tcp", addr); err != nil {
		t.Skip(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"remotes":[{"name":"proj","url":"https://github.com/example/proj.git","fetch":true}]}`))
	})}
	go srv.Serve(l)
	defer srv.Close()
	for i := 0; i < 200 && !h.knowsRemotes(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if gc, _ := os.ReadFile(filepath.Join(h.home, ".gitconfig")); !strings.Contains(string(gc), "insteadOf") {
		t.Errorf(".gitconfig: %s", gc)
	}
}

// Seen 2026-12-30: a search that was too busy to answer was reported to the
// agent as "No article matches these words". It must hear what happened.
func TestABusySearchIsNotReportedAsNothingFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Query().Get("url"), "wikipedia") {
			io.WriteString(w, `{"error":{"code":"cirrussearch-too-busy-error","info":"Search is currently too busy."}}`)
			return
		}
		io.WriteString(w, `{"query":{"search":[]}}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	script := filepath.Join(dir, "torhaus-search")
	text := strings.NewReplacer("{{LISTEN}}", strings.TrimPrefix(srv.URL, "http://"), "{{LOOKUP}}", lookupPy).Replace(searchPy)
	if err := os.WriteFile(script, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script, "firecracker")
	cmd.Env = append(os.Environ(), "HOME="+dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "too busy") || strings.Contains(string(out), "No article matches") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// The image says itself what was added to it (images/agent-packages); the agent
// must know, or it looks for the program, or tries to install it.
func TestTheAgentIsToldWhichProgramsWereAdded(t *testing.T) {
	list := filepath.Join(t.TempDir(), "debian-packages")
	h := &harness{debianList: list}
	if got := strings.Join(h.toolLines(), "\n"); strings.Contains(got, "Debian") {
		t.Errorf("nothing was added, and yet: %s", got)
	}
	if err := os.WriteFile(list, []byte("haproxy 3.0.11-1+deb13u4\npgbouncer 1.24.1-1+deb13u2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(h.toolLines(), "\n")
	for _, want := range []string{"haproxy 3.0.11-1+deb13u4, pgbouncer 1.24.1-1+deb13u2", "dpkg -L", "no service runs"} {
		if !strings.Contains(got, want) {
			t.Errorf("the briefing lacks %q: %s", want, got)
		}
	}
}
