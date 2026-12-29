package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A repository like Maven Central after a release day: three lines of the same
// library got a new version two days ago.
func releaseDay(t *testing.T, asked *[]string) *httptest.Server {
	t.Helper()
	ages := map[string]int{"4.0.10": 40, "4.0.11": 2, "4.1.3": 40, "4.1.4": 2, "4.2.0": 40, "4.2.1": 2, "5.0.0-M1": 30}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/m2/org/example/boot/")
		*asked = append(*asked, p)
		if p == "maven-metadata.xml" {
			w.Header().Set("Last-Modified", now.Add(-48*time.Hour).Format(http.TimeFormat))
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<metadata>
  <groupId>org.example</groupId>
  <artifactId>boot</artifactId>
  <versioning>
    <latest>4.2.1</latest>
    <release>4.2.1</release>
    <versions>
      <version>4.0.10</version>
      <version>4.0.11</version>
      <version>4.1.3</version>
      <version>4.1.4</version>
      <version>4.2.0</version>
      <version>5.0.0-M1</version>
      <version>4.2.1</version>
    </versions>
    <lastUpdated>20261225120000</lastUpdated>
  </versioning>
</metadata>
`)
			return
		}
		v, _, _ := strings.Cut(p, "/")
		age, ok := ages[v]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Last-Modified", now.Add(-time.Duration(age)*24*time.Hour).Format(http.TimeFormat))
		fmt.Fprint(w, "pom of "+v)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMavenListingIsTheWorldOfSomeDaysAgo(t *testing.T) {
	var asked []string
	m, _, _ := newTestMirror(t)
	m.maven = []string{releaseDay(t, &asked).URL + "/m2/"}
	code, body := get(t, m, "/maven/org/example/boot/maven-metadata.xml")
	if code != 200 {
		t.Fatalf("listing: %d %s", code, body)
	}
	for _, v := range []string{"4.0.11", "4.1.4", "4.2.1"} {
		if strings.Contains(body, v) {
			t.Errorf("%s is too new and still listed:\n%s", v, body)
		}
	}
	for _, v := range []string{"4.0.10", "4.1.3", "4.2.0", "5.0.0-M1"} {
		if !strings.Contains(body, "<version>"+v+"</version>") {
			t.Errorf("%s is old enough and missing:\n%s", v, body)
		}
	}
	if !strings.Contains(body, "<release>4.2.0</release>") || !strings.Contains(body, "<latest>4.2.0</latest>") {
		t.Errorf("release and latest name something that is listed, and no milestone:\n%s", body)
	}
	// A client checks the listing against its checksum.
	sum := sha1.Sum([]byte(body))
	if _, got := get(t, m, "/maven/org/example/boot/maven-metadata.xml.sha1"); strings.TrimSpace(got) != hex.EncodeToString(sum[:]) {
		t.Errorf("the checksum is not the one of the listing that was served: %q", got)
	}
}

func TestMavenListingAsksOnlyWhatItNeeds(t *testing.T) {
	var asked []string
	m, _, _ := newTestMirror(t)
	m.maven = []string{releaseDay(t, &asked).URL + "/m2/"}
	m.now = func() time.Time { return now.Add(365 * 24 * time.Hour) }
	if code, body := get(t, m, "/maven/org/example/boot/maven-metadata.xml"); code != 200 || !strings.Contains(body, "4.2.1") {
		t.Fatalf("a listing that is old itself is served as it is: %d %s", code, body)
	}
	if len(asked) != 1 {
		t.Errorf("nothing in an old listing can be new, yet it asked for %v", asked)
	}
}

// A lock file names exact versions. What is too new is not in this view; the
// answer says what to do, and no human is asked.
func TestAVersionOutsideTheViewWaitsForNobody(t *testing.T) {
	m, _, _ := newTestMirror(t)
	m.ask = false
	code, body := get(t, m, "/npm/lodash-ish/-/lodash-ish-1.1.0.tgz")
	if code != 403 || !strings.Contains(body, "package-lock.json") || !strings.Contains(body, "npm install") {
		t.Errorf("the agent is told to make the lock file again: %d %s", code, body)
	}
	code, body = get(t, m, "/maven/org/example/lib/2.0.0/lib-2.0.0.pom")
	if code != 403 || !strings.Contains(body, "older version") {
		t.Errorf("maven: %d %s", code, body)
	}
	if files, _ := os.ReadDir(m.held); len(files) != 0 {
		t.Errorf("%d packages wait for a human", len(files))
	}
}
