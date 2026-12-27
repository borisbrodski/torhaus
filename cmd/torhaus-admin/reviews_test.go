package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"torhaus/internal/holds"
)

// fakeGitGateway answers the control socket of torhaus-git.
func fakeGitGateway(t *testing.T) (string, *[]map[string]any) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "git-control.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var decided []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/pushes", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"pushes": []map[string]any{{"id": 4, "remote": "proj", "branch": "candidate", "status": "held"}}})
	})
	mux.HandleFunc("/push", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"push": map[string]any{"id": 4}, "diff": "diff --git a/x b/x\n+hello\n"})
	})
	mux.HandleFunc("/decide", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		decided = append(decided, in)
		_ = json.NewEncoder(w).Encode(map[string]any{"push": map[string]any{"id": in["id"], "status": "pushed"}})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { srv.Close() })
	return sock, &decided
}

func newReviews(t *testing.T) (*reviews, *[]map[string]any) {
	sock, decided := fakeGitGateway(t)
	dir := t.TempDir()
	rv := &reviews{
		gitControl: sock,
		packages:   dir,
		verify: func(user, password string) (string, error) {
			if user == "boris" && password == "right" {
				return "@boris:test", nil
			}
			if user == "eve" && password == "right" {
				return "@eve:test", nil
			}
			return "", errors.New("no")
		},
		approvers: func() map[string]bool { return map[string]bool{"@boris:test": true} },
	}
	return rv, decided
}

func callReviews(t *testing.T, rv *reviews, method, path, body string) (int, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	rv.routes(mux, "")
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	mux.ServeHTTP(rr, req)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

func TestReviewsListsPushesAndHeldPackages(t *testing.T) {
	rv, _ := newReviews(t)
	if err := holds.Hold(filepath.Join(rv.packages, "held"), "npm", "left-pad", "9.0.0", 2, time.Now()); err != nil {
		t.Fatal(err)
	}
	code, out := callReviews(t, rv, "GET", "/api/reviews", "")
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if ps, _ := out["pushes"].([]any); len(ps) != 1 {
		t.Errorf("pushes: %v", out["pushes"])
	}
	if hs, _ := out["packages"].([]any); len(hs) != 1 {
		t.Errorf("packages: %v", out["packages"])
	}
	code, out = callReviews(t, rv, "GET", "/api/reviews/push?id=4", "")
	if code != 200 || !strings.Contains(out["diff"].(string), "+hello") {
		t.Errorf("push: %d %v", code, out)
	}
}

func TestDecidingAPushNeedsAnApproversLogin(t *testing.T) {
	rv, decided := newReviews(t)
	for _, body := range []string{
		`{"id":4,"allow":true,"user":"boris","password":"wrong"}`,
		`{"id":4,"allow":true,"user":"eve","password":"right"}`,
		`{"id":4,"allow":true}`,
	} {
		if code, _ := callReviews(t, rv, "POST", "/api/reviews/decide", body); code != http.StatusForbidden {
			t.Errorf("%s: %d", body, code)
		}
	}
	if len(*decided) != 0 {
		t.Fatalf("a decision went through without a valid login: %v", *decided)
	}
	code, out := callReviews(t, rv, "POST", "/api/reviews/decide", `{"id":4,"allow":false,"comment":"Write the commands out.","user":"boris","password":"right"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	d := (*decided)[0]
	if d["by"] != "@boris:test" || d["allow"] != false || d["comment"] != "Write the commands out." {
		t.Errorf("gateway got %v", d)
	}
}

func TestDecidingAPackageWritesTheDecision(t *testing.T) {
	rv, _ := newReviews(t)
	held := filepath.Join(rv.packages, "held")
	_ = holds.Hold(held, "npm", "left-pad", "9.0.0", 2, time.Now())
	if code, _ := callReviews(t, rv, "POST", "/api/reviews/package", `{"ecosystem":"npm","name":"left-pad","version":"9.0.0","allow":true,"user":"eve","password":"right"}`); code != 403 {
		t.Errorf("a non-approver allowed a package: %d", code)
	}
	code, out := callReviews(t, rv, "POST", "/api/reviews/package", `{"ecosystem":"npm","name":"left-pad","version":"9.0.0","allow":true,"user":"boris","password":"right"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	d := &holds.Decisions{Path: filepath.Join(rv.packages, "allowed.txt")}
	if d.Of("npm", "left-pad", "9.0.0") != "allow" {
		t.Error("the decision was not written")
	}
	if hs, _ := holds.List(held); len(hs) != 0 {
		t.Errorf("still held: %v", hs)
	}
	b, _ := os.ReadFile(filepath.Join(rv.packages, "allowed.txt"))
	if !strings.Contains(string(b), "allow npm left-pad 9.0.0") {
		t.Errorf("file: %q", b)
	}
}

func TestReviewsWithoutGatewaysSayNothingIsThere(t *testing.T) {
	rv := &reviews{}
	code, out := callReviews(t, rv, "GET", "/api/reviews", "")
	if code != 200 || out["git"] != false || out["mirror"] != false {
		t.Errorf("%d %v", code, out)
	}
}
