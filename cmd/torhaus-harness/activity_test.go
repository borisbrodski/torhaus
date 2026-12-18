package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTheHarnessWritesDownWhetherItIsWorking(t *testing.T) {
	h := &harness{home: t.TempDir()}
	read := func() (v struct {
		Busy  bool   `json:"busy"`
		Since string `json:"since"`
	}) {
		b, err := os.ReadFile(filepath.Join(h.home, ".torhaus", "activity.json"))
		if err != nil {
			t.Fatal(err)
		}
		if json.Unmarshal(b, &v) != nil {
			t.Fatalf("not JSON: %s", b)
		}
		return
	}
	h.noteActivity(true)
	if v := read(); !v.Busy || v.Since == "" {
		t.Fatalf("%+v", v)
	}
	h.noteActivity(false)
	if v := read(); v.Busy {
		t.Fatalf("%+v", v)
	}
}
