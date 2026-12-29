package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// realForge starts the Forgejo that the installer pins, on a socket of its own.
// TORHAUS_TEST_FORGEJO names the binary; without it these tests are skipped.
func realForge(t *testing.T) *forge {
	t.Helper()
	bin := os.Getenv("TORHAUS_TEST_FORGEJO")
	if bin == "" {
		t.Skip("TORHAUS_TEST_FORGEJO names no Forgejo binary")
	}
	dir, err := os.MkdirTemp("", "fj")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock, ini := filepath.Join(dir, "s"), filepath.Join(dir, "app.ini")
	os.WriteFile(ini, []byte("RUN_MODE = prod\nWORK_PATH = "+dir+"\n[server]\nPROTOCOL = http+unix\nHTTP_ADDR = "+sock+"\nROOT_URL = https://x/git/\nDISABLE_SSH = true\nOFFLINE_MODE = true\n[database]\nDB_TYPE = sqlite3\nPATH = "+dir+"/f.db\n[security]\nINSTALL_LOCK = true\nSECRET_KEY = x\n[log]\nLEVEL = Error\n"), 0o600)
	do := func(args ...string) string {
		out, err := exec.Command(bin, append([]string{"-w", dir, "-c", ini}, args...)...).Output()
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	do("migrate")
	do("admin", "user", "create", "--username", "torhaus", "--password", "x-Long-pass-1", "--email", "a@x.invalid", "--admin", "--must-change-password=false")
	do("admin", "user", "create", "--username", "boris", "--password", "x-Long-pass-2", "--email", "b@x.invalid", "--must-change-password=false")
	tok := do("admin", "user", "generate-access-token", "--username", "torhaus", "--token-name", "gw", "--scopes", "all", "--raw")
	os.WriteFile(filepath.Join(dir, "token"), []byte(tok), 0o600)
	cmd := exec.Command(bin, "-w", dir, "-c", ini, "web")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Signal(os.Interrupt); cmd.Wait() })
	f, err := newForge(sock, filepath.Join(dir, "token"), "boris")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if f.call("GET", "/version", nil, nil) == nil {
			return f
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("Forgejo did not come up")
	return nil
}

// human is the same server as the reader sees it.
func human(t *testing.T, f *forge) *forge {
	req, _ := http.NewRequest("POST", "http://forge/api/v1/users/boris/tokens", strings.NewReader(`{"name":"t","scopes":["all"]}`))
	req.SetBasicAuth("boris", "x-Long-pass-2")
	req.Header.Set("Content-Type", "application/json")
	res, err := f.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var a struct {
		Token string `json:"sha1"`
	}
	json.NewDecoder(res.Body).Decode(&a)
	return &forge{hc: f.hc, token: a.Token, owner: "torhaus", human: "boris"}
}

func (w *world) newest() *push { all, _ := w.g.pushes.list(); return all[0] }

func TestTheWholeReviewOnTheRealServer(t *testing.T) {
	f := realForge(t)
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = f
	w.g.conf.Review.Agent.Wait = ptr(0)
	boris := human(t, f)
	w.commit("vault/findings/one.md", "first\nsecond\nthird\n", "Finding: one")
	if out, err := w.push("candidate"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w.g.step() // reviewed
	w.g.step() // shown
	p := w.newest()
	if p.ReviewNo == 0 || p.ReviewURL != "/torhaus/proj/pulls/1" {
		t.Fatalf("not shown: %+v", p)
	}
	w.g.step()
	if w.newest().Status != "held" {
		t.Fatal("decided by nobody")
	}

	// A word at a line, and "request changes".
	path := fmt.Sprintf("%s/pulls/%d", f.repo("proj"), p.ReviewNo)
	if err := boris.call("POST", path+"/reviews", map[string]any{"event": "REQUEST_CHANGES", "body": "Shorter, please.", "commit_id": p.Tip,
		"comments": []map[string]any{{"path": "vault/findings/one.md", "new_position": 2, "body": "Drop this line."}}}, nil); err != nil {
		t.Fatal(err)
	}
	w.g.step()
	if q := w.newest(); q.Status != "refused" || q.DecidedBy != "boris" {
		t.Fatalf("%+v", q)
	}
	told := w.told[len(w.told)-1]
	if !strings.Contains(told, "Shorter, please.") || !strings.Contains(told, "vault/findings/one.md:2") || !strings.Contains(told, "Drop this line.") {
		t.Errorf("the agent was told: %s", told)
	}
	if w.upstreamHas("candidate", "Finding: one") {
		t.Fatal("a refused push is upstream")
	}

	// The agent pushes again: the same pull request, and old words are not said twice.
	w.commit("vault/findings/one.md", "first\nthird\n", "Finding: one, shorter")
	if out, err := w.push("candidate"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w.g.step()
	w.g.step()
	p2 := w.newest()
	if p2.ReviewNo != p.ReviewNo {
		t.Errorf("a second pull request: %d and %d", p.ReviewNo, p2.ReviewNo)
	}
	w.g.step()
	if w.newest().Status != "held" {
		t.Fatalf("the old verdict decided the new push: %+v", w.newest())
	}

	// Merge: exactly these commits go upstream.
	if err := boris.call("POST", path+"/merge", map[string]string{"Do": "fast-forward-only"}, nil); err != nil {
		t.Fatal(err)
	}
	w.g.step()
	if q := w.newest(); q.Status != "pushed" || q.DecidedBy != "boris" {
		t.Fatalf("%+v", q)
	}
	if !w.upstreamHas("candidate", "Finding: one, shorter") {
		t.Error("a merged push is not upstream")
	}
	if told := w.told[len(w.told)-1]; !strings.Contains(told, "is upstream now") || strings.Contains(told, "Shorter, please.") {
		t.Errorf("the agent was told: %s", told)
	}
}

func TestAMergeOfSomethingElseSendsNothing(t *testing.T) {
	f := realForge(t)
	w := newWorld(t, findingsRules(), nil)
	w.g.forge = f
	w.g.conf.Review.Agent.Wait = ptr(0)
	boris := human(t, f)
	w.commit("vault/findings/one.md", "x\n", "Finding: one")
	w.push("candidate")
	w.g.step()
	w.g.step()
	// Somebody edits a file over there: a commit that no rule has checked.
	if err := boris.call("POST", f.repo("proj")+"/contents/core%2Fbackdoor.ts", map[string]any{"branch": "agent/candidate", "content": "eA==", "message": "from the web"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := boris.call("POST", fmt.Sprintf("%s/pulls/%d/merge", f.repo("proj"), w.newest().ReviewNo), map[string]string{"Do": "fast-forward-only"}, nil); err != nil {
		t.Fatal(err)
	}
	w.g.step()
	if w.upstreamHas("candidate", "from the web") || w.upstreamHas("candidate", "Finding: one") || w.newest().Status != "held" {
		t.Fatalf("%+v", w.newest())
	}
	f.tried = map[int]time.Time{}
	w.g.step()
	if n := w.newest().ReviewNo; n != 2 {
		t.Errorf("it is not shown again as it was checked: %d", n)
	}
}

func TestASummaryIsAskedOnce(t *testing.T) {
	asked := 0
	var got string
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		var b struct{ Messages []struct{ Content string } }
		json.NewDecoder(r.Body).Decode(&b)
		got = b.Messages[1].Content
		fmt.Fprint(w, `{"choices":[{"message":{"content":"<think>hm</think>Adds one finding."}}]}`)
	}))
	defer m.Close()
	w := newWorld(t, findingsRules(), &reviewer{url: m.URL, model: "g", maxChars: 60000, hc: m.Client()})
	w.commit("vault/findings/one.md", "x\n", "Finding: one")
	w.push("candidate")
	id := w.newest().ID
	for i := 0; i < 2; i++ {
		if s, err := w.g.summary("", "", id); err != nil || s != "Adds one finding." {
			t.Fatalf("%q %v", s, err)
		}
	}
	if asked != 1 || !strings.Contains(got, "vault/findings/one.md") {
		t.Errorf("asked %d times: %s", asked, got)
	}
	for _, bad := range [][2]string{{"proj", "--output=/tmp/x"}, {"other", "abcdef1"}, {"proj", "HEAD"}} {
		if _, err := w.g.summary(bad[0], bad[1], 0); err == nil {
			t.Errorf("%v was answered", bad)
		}
	}
}
