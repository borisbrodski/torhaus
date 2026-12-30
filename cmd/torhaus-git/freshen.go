package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// A push can wait for days, and the branch moves meanwhile. The commits then
// cannot go out as they are, and the review server offers no merge. So the
// gateway looks upstream while something waits, and puts the waiting commits
// on top of what is new: the same changes, as a new push that passes the rules
// again and stands in the same review. Only a conflict goes back to the agent.

const lookUpstreamEvery = time.Minute

var errConflict = errors.New("the changes do not fit on what is new upstream")

func (g *gateway) freshen() {
	all, _ := g.pushes.list()
	for _, p := range all {
		rm := g.conf.remote(p.Remote)
		if p.Status != "held" || rm == nil || rm.Push == nil {
			continue
		}
		g.syncMu.Lock()
		old := time.Since(g.synced[p.Remote]) > lookUpstreamEvery
		g.syncMu.Unlock()
		if old {
			if err := g.sync(rm, true); err != nil {
				logJSON("git_sync_failed", "remote", p.Remote, "error", err.Error())
				g.syncMu.Lock()
				g.synced[p.Remote] = time.Now() // asked again in a minute, not in two seconds
				g.syncMu.Unlock()
				continue
			}
		}
		dir := g.repoDir(p.Remote)
		up, err := git(dir, "rev-parse", "--verify", "--quiet", "refs/upstream/"+p.Branch)
		up = strings.TrimSpace(up)
		if err != nil || up == "" || p.Stuck == up {
			continue
		}
		if _, err := git(dir, "merge-base", "--is-ancestor", up, p.Tip); err == nil {
			continue
		}
		g.moveOn(rm, p, up)
	}
}

func (g *gateway) moveOn(rm *remote, p *push, up string) {
	dir := g.repoDir(p.Remote)
	tip, err := onTop(dir, p.Tip, up)
	if err == nil && tip == up {
		_, _ = g.pushes.update(p.ID, func(q *push) error {
			q.Status, q.Error = "superseded", "everything in it is upstream already"
			return nil
		})
		if g.forge != nil {
			p.Status = "superseded"
			g.forge.after(p)
		}
		return
	}
	if err == nil {
		if ps := checkPush(dir, rm, []update{{Old: up, New: tip, Ref: "refs/heads/" + p.Branch}}); len(ps) > 0 {
			err = errors.New(string(ps[0]))
		}
	}
	if err != nil {
		q, uerr := g.pushes.update(p.ID, func(q *push) error { q.Stuck = up; return nil })
		logJSON("git_push_stuck", "id", strconv.Itoa(p.ID), "upstream", up, "error", err.Error())
		if uerr != nil {
			return
		}
		text := fmt.Sprintf("Push #%d to %s %s waits for review, but the branch moved upstream and your commits no longer fit on it. Run 'git fetch', get them with 'git fetch origin %s' if you do not have them, put them on origin/%s, solve the conflict and push again. It comes into the same review.", p.ID, p.Remote, p.Branch, keptRef(p.ID), p.Branch)
		if g.forge != nil && p.ReviewNo > 0 {
			g.outcome(q, text)
			_ = g.forge.call("POST", fmt.Sprintf("%s/issues/%d/comments", g.forge.repo(p.Remote), p.ReviewNo), map[string]string{"body": "`" + p.Branch + "` moved upstream, and these commits conflict with it, so they cannot be merged now. The agent was asked to solve it and push again."}, nil)
			g.tellHumans(news{Text: fmt.Sprintf("Review #%d conflicts with what is new on %s %s. The agent was asked to solve it.", p.ReviewNo, p.Remote, p.Branch), Remote: p.Remote, No: p.ReviewNo})
		} else if err := g.notify("🔁 " + text); err != nil {
			logJSON("git_notify_failed", "error", err.Error())
		}
		return
	}
	n := &push{Remote: p.Remote, Branch: p.Branch, Base: up, Tip: tip, Status: "held", Hold: p.Hold, Comments: p.Comments, ReviewMS: p.ReviewMS, Commits: commitsOf(dir, tip), Moved: p.ID}
	if patches(dir, p.Tip, up) != patches(dir, tip, up) {
		// The changes are not word for word the same: the model reads them again.
		n.Status, n.Comments = "reviewing", nil
	}
	if err := g.pushes.add(n); err != nil {
		logJSON("git_push_not_moved", "id", strconv.Itoa(p.ID), "error", err.Error())
		return
	}
	_, _ = git(dir, "update-ref", keptRef(n.ID), tip)
	_, _ = git(dir, "update-ref", "refs/heads/"+p.Branch, tip)
	logJSON("git_push_moved", "id", strconv.Itoa(n.ID), "was", strconv.Itoa(p.ID), "upstream", up)
}

// onTop writes the commits of tip that are not upstream again, on top of up.
// Nothing is checked out: git merges trees, and no hook or filter runs. The
// author and the dates stay; a commit whose change is upstream already is left
// out.
func onTop(dir, tip, up string) (string, error) {
	out, err := git(dir, "rev-list", "--reverse", "--topo-order", "--parents", tip, "^"+up)
	if err != nil {
		return "", err
	}
	head := up
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 {
			return "", errors.New("a merge commit or a new root cannot be moved")
		}
		cmd := exec.Command("git", "merge-tree", "--write-tree", "--merge-base="+f[1], head, f[0])
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		res, err := cmd.Output()
		if err != nil {
			return "", errConflict
		}
		tree := strings.TrimSpace(strings.SplitN(string(res), "\n", 2)[0])
		if now, _ := git(dir, "rev-parse", head+"^{tree}"); strings.TrimSpace(now) == tree {
			continue
		}
		meta, err := git(dir, "show", "-s", "--format=%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI%x1f%B", f[0])
		if err != nil {
			return "", err
		}
		m := strings.SplitN(meta, "\x1f", 7)
		if len(m) != 7 {
			return "", errors.New("a commit that cannot be read")
		}
		c := exec.Command("git", "commit-tree", tree, "-p", head)
		c.Dir = dir
		c.Stdin = strings.NewReader(strings.TrimRight(m[6], "\n") + "\n")
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+m[0], "GIT_AUTHOR_EMAIL="+m[1], "GIT_AUTHOR_DATE="+m[2], "GIT_COMMITTER_NAME="+m[3], "GIT_COMMITTER_EMAIL="+m[4], "GIT_COMMITTER_DATE="+m[5])
		made, err := c.Output()
		if err != nil {
			return "", fmt.Errorf("writing a commit again: %v", err)
		}
		head = strings.TrimSpace(string(made))
	}
	return head, nil
}

// patches names the changes of the commits that are not upstream, without
// their line numbers.
func patches(dir, tip, up string) string {
	diff := exec.Command("git", "log", "-p", "--reverse", "--no-ext-diff", "--no-textconv", tip, "^"+up)
	diff.Dir = dir
	out, err := diff.Output()
	if err != nil {
		return "unreadable " + tip
	}
	id := exec.Command("git", "patch-id", "--stable")
	id.Dir = dir
	id.Stdin = strings.NewReader(string(out))
	ids, err := id.Output()
	if err != nil {
		return "unreadable " + tip
	}
	var b strings.Builder
	for _, l := range strings.Split(string(ids), "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			b.WriteString(f[0] + "\n")
		}
	}
	return b.String()
}
