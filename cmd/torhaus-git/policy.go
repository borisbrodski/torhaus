package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// config is the gateway's whole configuration, written by the installer from
// the git section of torhaus.yaml. Nothing about any one project is in the code.
type config struct {
	Remotes []remote     `json:"remotes"`
	Review  reviewConfig `json:"review"`
}

type remote struct {
	Name   string     `json:"name"`   // the sandbox clones http://…/<name>.git
	URL    string     `json:"url"`    // upstream, https
	Fetch  bool       `json:"fetch"`  // the sandbox may clone and pull
	Push   *pushRules `json:"push"`   // nil: the sandbox may not push at all
	Secret string     `json:"secret"` // a name in the keystore, never a value; "" for a public repository read without a login
}

type pushRules struct {
	Branches []string `json:"branches"` // patterns; a push to any other branch is refused
	Paths    []string `json:"paths"`    // patterns; every file a commit touches must match one
	Force    bool     `json:"force"`    // allow a push that rewrites history
	Delete   bool     `json:"delete"`   // allow deleting a branch
	// Commits that wait for review may be replaced by others: combined,
	// reworded, dropped. Nothing that is upstream can be. nil = yes.
	ReplaceWaiting *bool  `json:"replace_waiting"`
	Create         bool   `json:"create"`         // allow a branch that is not upstream yet
	Tags           bool   `json:"tags"`           // allow pushing tags
	Merges         bool   `json:"merges"`         // allow merge commits; off: the history stays a line
	Symlinks       bool   `json:"symlinks"`       // allow symbolic links
	MaxFileBytes   int64  `json:"max_file_bytes"` // largest file; 0 = 5 MB
	MaxCommits     int    `json:"max_commits"`    // most commits in one push; 0 = 200
	Hold           string `json:"hold"`           // always | on_comments | never
}

func (r *pushRules) replaceWaiting() bool { return r.ReplaceWaiting == nil || *r.ReplaceWaiting }

type reviewConfig struct {
	TrustedModel bool        `json:"trusted_model"` // the trusted model reads every push; its address comes from the installer
	MaxChars     int         `json:"max_chars"`     // longest diff the model is shown; 0 = 60000
	Server       bool        `json:"server"`        // a review server is installed; the installer reads this
	Room         *bool       `json:"room"`          // tell the humans in a room of their own; nil = yes
	Agent        agentConfig `json:"agent"`
}

// agentConfig says what the agent has of the conversation about its pushes.
type agentConfig struct {
	Notify string `json:"notify"`       // comments: every word, after a pause | decisions: words go along with a decision
	Wait   *int   `json:"wait_minutes"` // how long a human has to be quiet; nil = 5
	Reply  *bool  `json:"reply"`        // may it write there; nil = yes
}

func (a agentConfig) wait() time.Duration {
	if a.Wait == nil {
		return 5 * time.Minute
	}
	return time.Duration(*a.Wait) * time.Minute
}

func (a agentConfig) reply() bool { return a.Reply == nil || *a.Reply }

func loadConfig(path string) (*config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c config
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	seen := map[string]bool{}
	for i := range c.Remotes {
		r := &c.Remotes[i]
		if !repoName.MatchString(r.Name) || seen[r.Name] {
			return nil, fmt.Errorf("remote %q: a name is letters, digits, '-', '_' and '.', and unique", r.Name)
		}
		seen[r.Name] = true
		if r.Push != nil {
			switch r.Push.Hold {
			case "":
				r.Push.Hold = "always"
			case "always", "on_comments", "never":
			default:
				return nil, fmt.Errorf("remote %s: hold is always, on_comments or never, not %q", r.Name, r.Push.Hold)
			}
			yes := r.Push.replaceWaiting() // said outright, for the agent's briefing
			r.Push.ReplaceWaiting = &yes
			if r.Push.MaxFileBytes == 0 {
				r.Push.MaxFileBytes = 5 << 20
			}
			if r.Push.MaxCommits == 0 {
				r.Push.MaxCommits = 200
			}
			if len(r.Push.Branches) == 0 {
				return nil, fmt.Errorf("remote %s: push needs at least one branch", r.Name)
			}
		}
	}
	if c.Review.MaxChars == 0 {
		c.Review.MaxChars = 60000
	}
	return &c, nil
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (c *config) remote(name string) *remote {
	for i := range c.Remotes {
		if c.Remotes[i].Name == name {
			return &c.Remotes[i]
		}
	}
	return nil
}

// glob turns a pattern into a test: "**" is any part of a path, "*" any part
// of one name, "?" one letter. A pattern ending in "/" means everything below.
func glob(pattern string) *regexp.Regexp {
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					b.WriteString("(.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func matchAny(patterns []string, s string) bool {
	for _, p := range patterns {
		if glob(p).MatchString(s) {
			return true
		}
	}
	return false
}

const zero = "0000000000000000000000000000000000000000"

// update is one line a pre-receive hook reads.
type update struct{ Old, New, Ref string }

// problem is one reason a push is refused, said so that the agent can fix it.
type problem string

// git runs a git command in the gateway's copy of a repository.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// checkPush applies the rules of a remote to the updates of one push. It runs
// inside the pre-receive hook, where the new objects can already be read.
func checkPush(dir string, r *remote, ups []update) []problem {
	var ps []problem
	if r.Push == nil {
		return []problem{problem(fmt.Sprintf("%s is read only: nothing may be pushed to it.", r.Name))}
	}
	rules := r.Push
	for _, u := range ups {
		switch {
		case strings.HasPrefix(u.Ref, "refs/tags/"):
			if !rules.Tags {
				ps = append(ps, problem(fmt.Sprintf("%s: tags may not be pushed.", u.Ref)))
			}
			continue
		case !strings.HasPrefix(u.Ref, "refs/heads/"):
			ps = append(ps, problem(fmt.Sprintf("%s: only branches may be pushed.", u.Ref)))
			continue
		}
		branch := strings.TrimPrefix(u.Ref, "refs/heads/")
		if !matchAny(rules.Branches, branch) {
			ps = append(ps, problem(fmt.Sprintf("branch %s: pushes may only go to %s.", branch, strings.Join(rules.Branches, ", "))))
			continue
		}
		if u.New == zero {
			if !rules.Delete {
				ps = append(ps, problem(fmt.Sprintf("branch %s: a branch may not be deleted.", branch)))
			}
			continue
		}
		upstream := "refs/upstream/" + branch
		_, err := git(dir, "rev-parse", "--verify", "--quiet", upstream)
		hasUpstream := err == nil
		if !hasUpstream && !rules.Create {
			ps = append(ps, problem(fmt.Sprintf("branch %s does not exist upstream, and new branches may not be made.", branch)))
			continue
		}
		if !rules.Force {
			if u.Old != zero && !rules.replaceWaiting() {
				if _, err := git(dir, "merge-base", "--is-ancestor", u.Old, u.New); err != nil {
					ps = append(ps, problem(fmt.Sprintf("branch %s: the push rewrites history. Force pushes are refused; run 'git fetch' and 'git rebase origin/%s', then push again.", branch, branch)))
					continue
				}
			}
			if hasUpstream {
				if _, err := git(dir, "merge-base", "--is-ancestor", upstream, u.New); err != nil {
					ps = append(ps, problem(fmt.Sprintf("branch %s has commits upstream that this push does not contain. Only commits that wait for review may be replaced. Run 'git fetch' and 'git rebase origin/%s', then push again; 'git fetch origin refs/upstream/%s' shows what is upstream without your waiting commits.", branch, branch, branch)))
					continue
				}
			}
		}
		ps = append(ps, checkCommits(dir, rules, branch, u.New)...)
	}
	return ps
}

// checkCommits looks at every commit of a push that is not upstream yet, one by
// one: a file added in one commit and removed in the next still leaves in the history.
func checkCommits(dir string, rules *pushRules, branch, tip string) []problem {
	var ps []problem
	out, err := git(dir, "rev-list", "--parents", tip, "--not", "--glob=refs/upstream/*")
	if err != nil {
		return []problem{problem("the commits could not be read: " + err.Error())}
	}
	var commits [][]string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			commits = append(commits, strings.Fields(l))
		}
	}
	if len(commits) > rules.MaxCommits {
		return []problem{problem(fmt.Sprintf("branch %s: %d commits in one push, more than %d. Push in smaller steps.", branch, len(commits), rules.MaxCommits))}
	}
	for _, c := range commits {
		sha := c[0]
		short := sha[:10]
		if len(c) > 2 && !rules.Merges {
			ps = append(ps, problem(fmt.Sprintf("commit %s is a merge. The history must stay a line: use 'git fetch' and 'git rebase', not a merge.", short)))
			continue
		}
		raw, err := git(dir, "diff-tree", "-r", "--root", "--no-commit-id", "--raw", "-z", "--no-renames", sha)
		if err != nil {
			ps = append(ps, problem("commit "+short+" could not be read"))
			continue
		}
		for _, ch := range parseRaw(raw) {
			if len(rules.Paths) > 0 && !matchAny(rules.Paths, ch.path) {
				ps = append(ps, problem(fmt.Sprintf("commit %s changes %s. Only these paths may be changed: %s.", short, ch.path, strings.Join(rules.Paths, ", "))))
				continue
			}
			if ch.status == "D" {
				continue
			}
			switch ch.mode {
			case "160000":
				ps = append(ps, problem(fmt.Sprintf("commit %s adds a submodule at %s; submodules are refused.", short, ch.path)))
				continue
			case "120000":
				if !rules.Symlinks {
					ps = append(ps, problem(fmt.Sprintf("commit %s adds a symbolic link at %s; links are refused.", short, ch.path)))
					continue
				}
			}
			if sz, err := git(dir, "cat-file", "-s", ch.blob); err == nil {
				if n, _ := strconv.ParseInt(strings.TrimSpace(sz), 10, 64); n > rules.MaxFileBytes {
					ps = append(ps, problem(fmt.Sprintf("commit %s: %s has %d bytes, more than %d.", short, ch.path, n, rules.MaxFileBytes)))
				}
			}
		}
		patch, err := git(dir, "show", "--format=%B", "--unified=0", "--no-color", "--no-ext-diff", "--no-textconv", sha)
		if err == nil {
			for _, f := range findSecrets(patch) {
				ps = append(ps, problem(fmt.Sprintf("commit %s: %s. Remove it from the commit (git commit --amend or rebase), then push again.", short, f)))
			}
		}
	}
	return ps
}

type change struct{ mode, blob, status, path string }

// parseRaw reads "git diff-tree --raw -z": ":old new oldsha newsha status\0path\0".
func parseRaw(raw string) []change {
	var out []change
	parts := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		head := strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(head) < 5 {
			break
		}
		out = append(out, change{mode: head[1], blob: head[3], status: head[4][:1], path: parts[i+1]})
	}
	return out
}
