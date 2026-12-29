package main

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A Maven listing (maven-metadata.xml) names every version of a library and
// not when each was published. Handed out as it is, "the latest" is a version
// this mirror will not serve, and the build stops. So the listing is shown as
// it was some days ago: without the versions that are too new.

var (
	listedVersion = regexp.MustCompile(`[ \t]*<version>([^<]+)</version>[ \t]*\r?\n?`)
	versionsBlock = regexp.MustCompile(`(?s)<versions>.*?</versions>`)
	lastUpdated   = regexp.MustCompile(`<lastUpdated>(\d{14})</lastUpdated>`)
	newestTag     = regexp.MustCompile(`<(latest|release)>([^<]*)</(?:latest|release)>`)
	preRelease    = regexp.MustCompile(`(?i)[-.](m\d|rc|cr|alpha|beta|snapshot|ea|preview|milestone)`)
	leadingNumber = regexp.MustCompile(`^\d+`)
)

// listing is the document as the sandbox sees it. up is the repository it came
// from, dir the library's folder in it ("org/example/lib").
func (m *mirror) listing(up, dir string, doc []byte) []byte {
	block := versionsBlock.Find(doc)
	if block == nil {
		return doc // a plugin group or a snapshot: it lists no versions
	}
	if u := lastUpdated.FindSubmatch(doc); u != nil {
		if t, err := time.Parse("20060102150405", string(u[1])); err == nil && m.now().Sub(t) >= m.cooldown {
			return doc // nothing was added since
		}
	}
	i := strings.LastIndex(dir, "/")
	if i < 0 {
		return doc
	}
	name, artifact := strings.ReplaceAll(dir[:i], "/", ".")+":"+dir[i+1:], dir[i+1:]

	// One line of releases (4.1, 4.2) is published in order. From its newest
	// version back, the first one that is old enough ends the search.
	lines := map[string][]string{}
	for _, v := range listedVersion.FindAllSubmatch(block, -1) {
		line := releaseLine(string(v[1]))
		lines[line] = append(lines[line], string(v[1]))
	}
	hidden := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, versions := range lines {
		wg.Add(1)
		go func(versions []string) {
			defer wg.Done()
			for i := len(versions) - 1; i >= 0; i-- {
				v := versions[i]
				src := up + dir + "/" + v + "/" + artifact + "-" + v + ".pom"
				published, known := m.cachedTime(src)
				if !known {
					if m.download(src, m.cachePath(src)) != nil {
						continue // it cannot be told; the file itself is still checked
					}
					published, _ = m.cachedTime(src)
				}
				if !m.tooNew("maven", name, v, published) {
					return
				}
				mu.Lock()
				hidden[v] = true
				mu.Unlock()
			}
		}(versions)
	}
	wg.Wait()
	if len(hidden) == 0 {
		return doc
	}
	newest := ""
	block = listedVersion.ReplaceAllFunc(block, func(entry []byte) []byte {
		v := string(listedVersion.FindSubmatch(entry)[1])
		if hidden[v] {
			return nil
		}
		if newest == "" || (preRelease.MatchString(newest) && !preRelease.MatchString(v)) ||
			(preRelease.MatchString(newest) == preRelease.MatchString(v) && newer(v, newest)) {
			newest = v
		}
		return entry
	})
	doc = versionsBlock.ReplaceAllLiteral(doc, block)
	return newestTag.ReplaceAllFunc(doc, func(tag []byte) []byte {
		p := newestTag.FindSubmatch(tag)
		if !hidden[string(p[2])] {
			return tag
		}
		return []byte("<" + string(p[1]) + ">" + newest + "</" + string(p[1]) + ">")
	})
}

// releaseLine is "4.1" for 4.1.3 and for 4.1.0-RC1.
func releaseLine(v string) string {
	p := strings.SplitN(v, ".", 3)
	if len(p) < 2 {
		return leadingNumber.FindString(v)
	}
	return p[0] + "." + leadingNumber.FindString(p[1])
}

// newer compares by the numbers in the versions, left to right.
func newer(a, b string) bool {
	split := func(r rune) bool { return r == '.' || r == '-' || r == '_' }
	x, y := strings.FieldsFunc(a, split), strings.FieldsFunc(b, split)
	for i := 0; i < len(x) && i < len(y); i++ {
		n, _ := strconv.Atoi(leadingNumber.FindString(x[i]))
		k, _ := strconv.Atoi(leadingNumber.FindString(y[i]))
		if n != k {
			return n > k
		}
	}
	return len(x) > len(y)
}

// serveListing answers maven-metadata.xml and its checksums, which are those of
// the document the sandbox gets.
func (m *mirror) serveListing(w http.ResponseWriter, up, dir, file, path string) {
	doc, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, "the kept copy is gone", http.StatusInternalServerError)
		return
	}
	doc = m.listing(up, dir, doc)
	switch strings.TrimPrefix(file, "maven-metadata.xml") {
	case "":
		w.Header().Set("Content-Type", "application/xml")
	case ".md5":
		s := md5.Sum(doc)
		doc = []byte(hex.EncodeToString(s[:]))
	case ".sha1":
		s := sha1.Sum(doc)
		doc = []byte(hex.EncodeToString(s[:]))
	case ".sha256":
		s := sha256.Sum256(doc)
		doc = []byte(hex.EncodeToString(s[:]))
	case ".sha512":
		s := sha512.Sum512(doc)
		doc = []byte(hex.EncodeToString(s[:]))
	default:
		http.Error(w, "no such file", http.StatusNotFound) // a signature would not match
		return
	}
	m.rec.log("listing_served", "ecosystem", "maven", "name", dir)
	_, _ = w.Write(doc)
}
