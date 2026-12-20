package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPageIsKeptAsReadableText(t *testing.T) {
	title, text := plain("text/html; charset=utf-8", `<html><head><title> Salzburg
 – Wikivoyage</title><style>.a{}</style></head><body><script>alert(1)</script><p>Hotel &amp; Gasthof</p><li>Goldgasse <b>10</b></li></body>`)
	if title != "Salzburg – Wikivoyage" || !strings.Contains(text, "Hotel & Gasthof\nGoldgasse 10") || strings.Contains(text, "alert") || strings.Contains(text, "<") {
		t.Fatalf("%q\n%s", title, text)
	}
}

func TestTheRecordKeepsTheNewestAndIsPrivate(t *testing.T) {
	r := &recorder{dir: filepath.Join(t.TempDir(), "fetch"), keep: 3}
	for _, u := range []string{"a", "b", "c", "d"} {
		r.save(fetchRecord{URL: u})
	}
	names, _ := filepath.Glob(filepath.Join(r.dir, "*.json"))
	if len(names) != 3 {
		t.Fatalf("%d kept", len(names))
	}
	var first fetchRecord
	b, _ := os.ReadFile(names[0])
	json.Unmarshal(b, &first)
	fi, _ := os.Stat(names[0])
	if first.URL != "b" || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%+v %v", first, fi.Mode())
	}
}
