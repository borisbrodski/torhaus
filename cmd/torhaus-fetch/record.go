package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The record of what was fetched, for the humans' view: one file per request,
// with the page as plain text. The sandbox has no path to this directory.
type recorder struct {
	dir  string
	keep int
	mu   sync.Mutex
	n    int
}

type fetchRecord struct {
	ID        string `json:"id"`
	Time      string `json:"time"`
	URL       string `json:"url"`
	Final     string `json:"final,omitempty"`
	Status    int    `json:"status,omitempty"`
	Refused   string `json:"refused,omitempty"`
	Type      string `json:"type,omitempty"`
	Bytes     int    `json:"bytes"`
	Ms        int64  `json:"ms"`
	Truncated bool   `json:"truncated,omitempty"`
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
}

const recordText = 60000 // characters of a page that are kept

var (
	reDrop  = regexp.MustCompile(`(?is)<(script|style|noscript|svg)\b.*?</(script|style|noscript|svg)>|<!--.*?-->`)
	reBreak = regexp.MustCompile(`(?i)</?(p|br|div|li|tr|h[1-6]|pre|section|article)\b[^>]*>`)
	reTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	reTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

func plain(ctype, body string) (title, text string) {
	if strings.Contains(ctype, "html") {
		if m := reTitle.FindStringSubmatch(body); m != nil {
			title = strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
		}
		body = reDrop.ReplaceAllString(body, " ")
		body = reBreak.ReplaceAllString(body, "\n")
		body = html.UnescapeString(reTag.ReplaceAllString(body, ""))
		var lines []string
		for _, l := range strings.Split(body, "\n") {
			if l = strings.Join(strings.Fields(l), " "); l != "" {
				lines = append(lines, l)
			}
		}
		body = strings.Join(lines, "\n")
	}
	if r := []rune(strings.ToValidUTF8(body, "�")); len(r) > recordText {
		return title, string(r[:recordText])
	}
	return title, strings.ToValidUTF8(body, "�")
}

func (r *recorder) save(rec fetchRecord) {
	if r == nil || r.dir == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	now := time.Now()
	rec.Time = now.Format(time.RFC3339)
	rec.ID = fmt.Sprintf("%d-%04d", now.UnixMilli(), r.n%10000)
	b, err := json.Marshal(rec)
	if err != nil || os.MkdirAll(r.dir, 0o700) != nil {
		return
	}
	path := filepath.Join(r.dir, rec.ID+".json")
	if os.WriteFile(path+".tmp", b, 0o600) == nil {
		_ = os.Rename(path+".tmp", path)
	}
	names, _ := filepath.Glob(filepath.Join(r.dir, "*.json"))
	sort.Strings(names)
	for len(names) > r.keep {
		_ = os.Remove(names[0])
		names = names[1:]
	}
}
