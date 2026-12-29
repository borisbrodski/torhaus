package main

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var mavenPart = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// serveMaven answers a path of a Maven repository. Each upstream is asked in
// order; the first that has the file is used. Files of a version are held by
// their publishing time; a listing leaves out the versions that are too new.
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
	var failed error
	dir := strings.TrimSuffix(p, "/"+file)
	for _, up := range m.maven {
		src := up + p
		if isMeta { // its checksum is made here, from the listing as it is handed out
			src = up + dir + "/maven-metadata.xml"
		}
		path := m.cachePath(src)
		if isMeta {
			// Listings change; they are asked for again after a while.
			st, err := os.Stat(path)
			if err != nil || time.Since(st.ModTime()) > 30*time.Minute {
				if err := m.download(src, path); err != nil {
					if missing(err) {
						continue
					}
					if st == nil {
						failed = err
						continue
					}
				}
			}
			m.serveListing(w, up, dir, file, path)
			return
		}
		// One GET: the file and its publishing time come together.
		cached := true
		if _, err := os.Stat(path); err != nil {
			cached = false
			if err := m.download(src, path); err != nil {
				if !missing(err) {
					m.rec.log("package_upstream_error", "ecosystem", eco, "url", src, "error", err.Error())
					failed = err
				}
				continue
			}
		}
		published, _ := m.cachedTime(src)
		if name != "" && m.tooNew(eco, name, version, published) {
			m.heldAnswer(w, eco, name, version, published)
			return
		}
		m.send(w, r, path, eco, name, version, cached)
		return
	}
	if failed != nil {
		// Not "missing": a build that reads 404 believes it and stops looking.
		http.Error(w, "the upstream could not be asked: "+failed.Error(), http.StatusBadGateway)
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
	path := m.cachePath(src)
	if _, err := os.Stat(path); err != nil {
		if err := m.download(src, path); err != nil {
			code := http.StatusBadGateway
			if missing(err) {
				code = http.StatusNotFound
			}
			http.Error(w, fmt.Sprintf("%s: %v", file, err), code)
			return
		}
	}
	published, _ := m.cachedTime(src)
	if m.tooNew("gradle", "gradle", version, published) {
		m.heldAnswer(w, "gradle", "gradle", version, published)
		return
	}
	m.send(w, r, path, "gradle", "gradle", version, true)
}

func hostKey(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.NewReplacer("/", "_", ":", "_").Replace(strings.TrimRight(u, "/"))
}
