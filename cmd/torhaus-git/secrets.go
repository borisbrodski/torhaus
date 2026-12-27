package main

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// secretRule is one kind of credential, known by its shape. The list is short
// on purpose: each rule here refuses a push, so it must rarely be wrong.
type secretRule struct {
	what string
	re   *regexp.Regexp
}

var secretRules = []secretRule{
	{"a private key", regexp.MustCompile(`-----BEGIN (RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY( BLOCK)?-----`)},
	{"a GitHub token", regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})\b`)},
	{"a GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)},
	{"an AWS access key", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"a Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`)},
	{"an npm token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{"an OpenAI-style API key", regexp.MustCompile(`\bsk-(proj-|ant-)?[A-Za-z0-9_-]{32,}\b`)},
	{"a Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{"a JSON web token", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)},
	{"a URL with a password in it", regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]{6,}@`)},
}

// A password assigned in clear: "password = 'x7#kQ…'". It counts only when the
// value looks random, so that "password: ${DB_PASSWORD}" and "password = test" pass.
var assigned = regexp.MustCompile(`(?i)\b(pass(word|wd)?|secret|token|api[_-]?key|access[_-]?key|private[_-]?key)\b["']?\s*[:=]\s*["']?([^\s"',;]{12,})`)

// findSecrets reads the added lines of a patch, and the commit message, and
// names what looks like a credential. It never repeats the value itself.
func findSecrets(patch string) []string {
	var found []string
	seen := map[string]bool{}
	file := ""
	for _, line := range strings.Split(patch, "\n") {
		if strings.HasPrefix(line, "+++ ") {
			file = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
			continue
		}
		if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "diff --git") || strings.HasPrefix(line, "@@") {
			continue
		}
		added := strings.HasPrefix(line, "+")
		inMessage := file == "" // before the first file comes the message
		if !added && !inMessage {
			continue
		}
		text := strings.TrimPrefix(line, "+")
		where := "the commit message"
		if file != "" {
			where = file
		}
		for _, r := range secretRules {
			if r.re.MatchString(text) {
				key := r.what + where
				if !seen[key] {
					seen[key] = true
					found = append(found, fmt.Sprintf("%s looks like it contains %s", where, r.what))
				}
			}
		}
		if m := assigned.FindStringSubmatch(text); m != nil && random(m[3]) {
			key := "assigned" + where
			if !seen[key] {
				seen[key] = true
				found = append(found, fmt.Sprintf("%s looks like it assigns a password or key in clear", where))
			}
		}
	}
	return found
}

// random says whether a value looks generated rather than written: mixed kinds
// of letters and a high entropy. Placeholders like ${X} or <your-key> are not.
func random(v string) bool {
	if strings.ContainsAny(v, "${}<>") || strings.HasPrefix(strings.ToLower(v), "env.") {
		return false
	}
	kinds := 0
	for _, set := range []string{"abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "0123456789"} {
		if strings.ContainsAny(v, set) {
			kinds++
		}
	}
	if kinds < 2 {
		return false
	}
	counts := map[rune]float64{}
	for _, r := range v {
		counts[r]++
	}
	var h float64
	n := float64(len([]rune(v)))
	for _, c := range counts {
		p := c / n
		h -= p * math.Log2(p)
	}
	return h >= 3.5
}
