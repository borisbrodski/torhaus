package main

import (
	"fmt"
	"strings"
)

// A review has versions: each push of the agent to a branch that waits makes
// one. What is different is found by git here, never told by the agent.

// compare notes what a push changes about the one that waited before it.
func (p *push) compare(dir string, before *push) {
	if before == nil {
		return
	}
	n := func(args ...string) int {
		out, err := git(dir, append([]string{"rev-list", "--count"}, args...)...)
		var c int
		if err == nil {
			fmt.Sscan(strings.TrimSpace(out), &c)
		}
		return c
	}
	p.Added = n(p.Tip, "^"+before.Tip, "--not", "--glob=refs/upstream/*")
	if n(before.Tip, "^"+p.Tip, "--not", "--glob=refs/upstream/*") == 0 {
		return
	}
	p.Replaced = len(before.Commits)
	if before.Base != p.Base {
		return // the upstream's changes would be counted as the agent's
	}
	if out, err := git(dir, "diff-tree", "-r", "-z", "--name-only", "--no-renames", before.Tip, p.Tip); err == nil {
		c := strings.Count(out, "\x00")
		p.Changed = &c
	}
}

func (p *push) replacedWords() string {
	s := fmt.Sprintf("%s now %d", map[bool]string{true: "the waiting commit is", false: count(p.Replaced, "waiting commit") + " are"}[p.Replaced == 1], len(p.Commits))
	switch {
	case p.Changed == nil:
		return s + "."
	case *p.Changed == 0:
		return s + "; the files are exactly the same as before."
	case *p.Changed == 1:
		return s + "; 1 file differs from the version before."
	}
	return s + fmt.Sprintf("; %d files differ from the version before.", *p.Changed)
}

// versionWords says what is new in this version, for the humans.
func (p *push) versionWords() string {
	switch {
	case p.Moved > 0:
		return "the same changes, on top of what is new upstream."
	case p.Replaced > 0:
		return "the agent put them together anew: " + p.replacedWords()
	case p.Added > 0:
		return count(p.Added, "new commit") + "."
	}
	return "pushed again."
}

// withdraw ends an open push whose commits the agent took back.
func (s *store) withdraw(id int) error {
	_, err := s.update(id, func(p *push) error {
		if !p.open() {
			return fmt.Errorf("push #%d is %s", id, p.Status)
		}
		p.Status, p.Error = "withdrawn", "the agent took these commits back"
		return nil
	})
	return err
}
