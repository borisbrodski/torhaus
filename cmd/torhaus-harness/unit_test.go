package main

import (
	"os"
	"regexp"
	"testing"
)

// The harness is process 1 of its sandbox, and it does not reap processes
// whose parents died: an agent's tools leave such orphans by the dozen (test
// runners, timeouts), and without a reaper they stay as zombies. The
// installer gives each sandbox podman's small init for that.
func TestEverySandboxHasAnInitThatReapsOrphans(t *testing.T) {
	script, err := os.ReadFile("../../install/torhaus")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"torhaus-harness", "torhaus-research"} {
		line := regexp.MustCompile(`(?m)^ExecStart=/usr/bin/podman run --rm --name ` + name + ` .*$`).Find(script)
		if line == nil {
			t.Fatalf("no podman run line for %s", name)
		}
		if !regexp.MustCompile(` --init( |$)`).Match(line) {
			t.Errorf("%s starts without --init:\n%s", name, line)
		}
	}
}
