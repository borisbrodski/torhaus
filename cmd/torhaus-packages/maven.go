package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var mavenPart = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// serveMaven answers a path of a Maven repository. Each upstream is asked in
// order; the first that has the file is used. Files of a version are held by
// their publishing time; metadata and checksums of the listing are not.
func (m *mirror) serveMaven(w http.ResponseWriter, r *http.Request, p string) {
	parts := strings.Split(p, "/")
	for _, s := range parts {
		if !mavenPart.MatchString(s) {
			http.Error(w, "not a Maven path", http.StatusNotFound)
			return
		}
	}
	file := parts[len(parts)-1]
	eco, name, version := "maven", "", ""
	isMeta := strings.HasPrefix(file, "maven-metadata.xml")
	if !isMeta && len(parts) >= 4 {
		version = parts[len(parts)-2]
		name = strings.Join(parts[:len(parts)-3], ".") + ":" + parts[len(parts)-3]
	}
	for _, up := range m.maven {
		src := up + p
		published, found, err := m.lastModified(src)
		if err != nil {
			m.rec.log("package_upstream_error", "ecosystem", eco, "url", src, "error", err.Error())
			continue
		}
		if !found {
			continue
		}
		if name != "" && m.tooNew(eco, name, version, published) {
			m.heldAnswer(w, eco, name, version, published)
			return
		}
		key := "maven/" + hostKey(up) + "/" + p
		if isMeta {
			// Listings change; they are asked for again after a while.
			m.serveFresh(w, r, key, src, 30*time.Minute, eco, p)
			return
		}
		m.serveFile(w, r, key, src, eco, name, version)
		return
	}
	http.Error(w, "no listed repository has "+p, http.StatusNotFound)
}

// serveGradleDist answers a Gradle distribution, held by its date like any other file.
func (m *mirror) serveGradleDist(w http.ResponseWriter, r *http.Request, file string) {
	if !mavenPart.MatchString(file) || !strings.HasPrefix(file, "gradle-") {
		http.Error(w, "not a Gradle distribution", http.StatusNotFound)
		return
	}
	src := m.gradleDist + file
	version := strings.TrimSuffix(strings.TrimPrefix(file, "gradle-"), ".zip")
	published, found, err := m.lastModified(src)
	if err != nil || !found {
		http.Error(w, fmt.Sprintf("no such distribution: %s", file), http.StatusNotFound)
		return
	}
	if m.tooNew("gradle", "gradle", version, published) {
		m.heldAnswer(w, "gradle", "gradle", version, published)
		return
	}
	m.serveFile(w, r, "gradle-dist/"+file, src, "gradle", "gradle", version)
}

// lastModified asks an upstream whether it has a file and when it was published.
func (m *mirror) lastModified(src string) (time.Time, bool, error) {
	if t, ok := m.cachedTime(src); ok {
		return t, true, nil
	}
	req, _ := http.NewRequest(http.MethodHead, src, nil)
	res, err := m.hc.Do(req)
	if err != nil {
		return time.Time{}, false, err
	}
	res.Body.Close()
	if res.StatusCode == 404 || res.StatusCode == 403 || res.StatusCode == 410 {
		return time.Time{}, false, nil
	}
	if res.StatusCode != 200 {
		return time.Time{}, false, fmt.Errorf("upstream answered %d", res.StatusCode)
	}
	t, _ := http.ParseTime(res.Header.Get("Last-Modified"))
	return t, true, nil
}

func hostKey(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.NewReplacer("/", "_", ":", "_").Replace(strings.TrimRight(u, "/"))
}
