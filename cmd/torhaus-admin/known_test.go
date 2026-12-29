package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheEditorLearnsNamesAndNoValues(t *testing.T) {
	dir, err := os.MkdirTemp("", "kn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	serve := func(sock string, h http.HandlerFunc) {
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: h}
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	os.MkdirAll(filepath.Join(dir, "run"), 0o700)
	os.WriteFile(filepath.Join(dir, "ui-password"), []byte("pw\n"), 0o600)
	var asked []string
	serve(filepath.Join(dir, "run", "bao.sock"), func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/login/admin"):
			fmt.Fprint(w, `{"auth":{"client_token":"t"}}`)
		case r.Method == "LIST" && r.URL.Path == "/v1/secret/metadata/":
			fmt.Fprint(w, `{"data":{"keys":["github/","push"]}}`)
		case r.Method == "LIST" && r.URL.Path == "/v1/secret/metadata/github/":
			fmt.Fprint(w, `{"data":{"keys":["proj"]}}`)
		}
	})
	serve(filepath.Join(dir, "git"), func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"proj":["candidate","main"]}`)
	})
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"data":[{"id":"general"}]}`)
	}))
	defer m.Close()
	os.WriteFile(filepath.Join(dir, "torhaus.yaml"), []byte("inference:\n  a:\n    base_url: "+m.URL+"/v1\n    model: general\n"), 0o600)

	get := func(open bool) string {
		rr := httptest.NewRecorder()
		k := &known{conf: dir, ks: &keystore{dir: dir, open: open}, gitControl: filepath.Join(dir, "git")}
		k.get(rr, httptest.NewRequest("GET", "/admin/api/config/known?base_url=http://evil/", nil))
		return rr.Body.String()
	}
	got := get(true)
	for _, s := range []string{`"secrets":["github/proj","push"]`, `"` + m.URL + `/v1":["general"]`, `"proj":["candidate","main"]`} {
		if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(got, "\n", ""), " ", ""), s) {
			t.Errorf("%s lacks %s", got, s)
		}
	}
	for _, a := range asked {
		if strings.Contains(a, "/secret/data/") {
			t.Errorf("a value was read: %s", a)
		}
	}
	if got := get(false); strings.Contains(got, "push") {
		t.Errorf("names of secrets without a login: %s", got)
	}
}
