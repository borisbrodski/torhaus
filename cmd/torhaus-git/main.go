// torhaus-git is the git gateway: the sandbox's only way to a git repository
// outside. The sandbox clones from it and pushes to it over plain HTTP on a
// Unix socket, and holds no token. The gateway keeps a copy of each listed
// repository, checks every push against the rules of torhaus.yaml in its
// pre-receive hook, has the trusted model read it, holds it for a human if the
// rules say so, and only then pushes it upstream with a token it asks the
// keystore for, per push.
//
// git itself does the protocol: "git http-backend", which comes with git, runs
// as a CGI program behind this server. What is new is only the checking.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type gateway struct {
	conf        *config
	confPath    string
	dir         string // repos/, pushes/
	self        string // this binary, for the hooks
	pushes      *store
	rv          *reviewer
	secrets     secretSource
	notify      func(text string) error // into the agent's room
	room        *reviewRoom             // the humans' room about reviews; nil: none
	newsMu      sync.Mutex
	talkMu      sync.Mutex  // threads.json, and:
	replied     []time.Time // the agent's replies of the last hour
	anyUpstream bool        // tests only: file:// upstreams
	syncMu      sync.Mutex
	sendMu      sync.Mutex // one push goes out at a time, and each only once
	forge       *forge     // where a human reads pushes; nil: only the admin page
	lookEvery   time.Duration
	sums        summaries
	synced      map[string]time.Time
	syncEvery   time.Duration
	maxPush     int64
}

func main() {
	if len(os.Args) > 2 && os.Args[1] == "hook" {
		os.Exit(runHook(os.Args[2], os.Args[3:]))
	}
	socket := flag.String("socket", "", "Unix socket for the sandbox: git over HTTP, nothing else")
	control := flag.String("control", "", "Unix socket for the admin page: the list of pushes and the decisions; never mounted into a sandbox")
	confPath := flag.String("config", "", "git.json: the remotes and their rules, written from torhaus.yaml")
	dir := flag.String("dir", "", "the gateway's folder: repos/ and pushes/")
	keystore := flag.String("keystore", "", "OpenBao's address: unix:///path/bao.sock or http://…; empty: no secrets, so nothing private can be read and nothing pushed")
	keystoreToken := flag.String("keystore-token", "", "file with this gateway's own keystore token")
	matrixSock := flag.String("matrix-socket", "", "homeserver socket, to tell the agent's room what became of a push")
	setupFile := flag.String("setup", "", "setup.json with the Torhaus account")
	room := flag.String("room", "", "the room of the agent that pushes")
	reviewURL := flag.String("review-url", "", "the trusted model, OpenAI-compatible, for review.trusted_model")
	reviewModel := flag.String("review-model", "", "the trusted model's name")
	forgeSock := flag.String("forge", "", "socket of the review server (Forgejo), where a human reads held pushes")
	forgeToken := flag.String("forge-token", "", "file with the gateway's token there")
	publicURL := flag.String("public-url", "", "the installation's address for a browser, https://host:port, for links to the review server")
	forgeHuman := flag.String("forge-human", "", "the reader's account there")
	flag.Parse()
	if *socket == "" || *control == "" || *confPath == "" || *dir == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-git -socket PATH -control PATH -config git.json -dir DIR")
		os.Exit(2)
	}
	conf, err := loadConfig(*confPath)
	if err != nil {
		log.Fatal(err)
	}
	self, _ := os.Executable()
	g := &gateway{
		conf: conf, confPath: *confPath, dir: *dir, self: self,
		pushes:    &store{dir: filepath.Join(*dir, "pushes")},
		synced:    map[string]time.Time{},
		syncEvery: 20 * time.Second,
		lookEvery: 3 * time.Second,
		maxPush:   500 << 20,
		notify:    func(string) error { return nil },
	}
	if conf.Review.TrustedModel {
		if *reviewURL == "" {
			log.Fatal("review.trusted_model is on, but no -review-url was given")
		}
		g.rv = &reviewer{url: *reviewURL, model: *reviewModel, maxChars: conf.Review.MaxChars, hc: &http.Client{Timeout: 10 * time.Minute}}
		// The installation's gateway to the trusted model is a Unix socket; it pins the model and logs the call.
		if sock, ok := strings.CutPrefix(*reviewURL, "unix://"); ok {
			g.rv.url = "http://trusted/v1"
			g.rv.hc.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sock)
			}}
		}
	}
	if *keystore != "" {
		b := newBao(*keystore, *keystoreToken)
		g.secrets = b
		go b.keepAlive()
	}
	if *forgeSock != "" {
		f, err := newForge(*forgeSock, *forgeToken, *forgeHuman)
		if err != nil {
			log.Fatalf("the review server: %v", err)
		}
		g.forge = f
	}
	if *matrixSock != "" && *setupFile != "" && *room != "" {
		m := newMatrix(*matrixSock, *setupFile)
		g.notify = func(text string) error {
			// The mark lets the hold proxy pass it on; everything else this
			// account says in that room is for the humans.
			_, err := m.send(*room, map[string]any{"msgtype": "m.text", "body": text, "org.torhaus.for_agent": true})
			return err
		}
		// Without the address there would be news without a way there.
		if g.forge != nil && *publicURL != "" && (conf.Review.Room == nil || *conf.Review.Room) {
			g.room = &reviewRoom{m: m, file: reviewRoomFile(*dir), base: strings.TrimRight(*publicURL, "/")}
		}
	}
	for _, r := range conf.Remotes {
		if err := g.prepare(&r); err != nil {
			log.Fatalf("remote %s: %v", r.Name, err)
		}
	}
	go g.worker(context.Background())
	go serveUnix(*control, 0o600, g.controlHandler())
	logJSON("git_gateway_started", "remotes", fmt.Sprint(len(conf.Remotes)), "review", *reviewModel)
	serveUnix(*socket, 0o666, g)
}

func serveUnix(path string, mode os.FileMode, h http.Handler) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Fatal(err)
	}
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Chmod(path, mode)
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second}
	log.Fatal(srv.Serve(l))
}

func logJSON(event string, kv ...string) {
	m := map[string]string{"event": event}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	log.Print(string(b))
}

func (g *gateway) repoDir(name string) string { return filepath.Join(g.dir, "repos", name+".git") }

// prepare makes the gateway's copy of a remote, once, and writes its hooks and
// settings every time, so that a changed configuration takes effect at the next start.
func (g *gateway) prepare(r *remote) error {
	if !g.anyUpstream && !strings.HasPrefix(r.URL, "https://") {
		return fmt.Errorf("the upstream must be https: %s", r.URL)
	}
	dir := g.repoDir(r.Name)
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if _, err := git(dir, "init", "--bare", "--quiet"); err != nil {
			return err
		}
	}
	settings := [][2]string{
		{"http.receivepack", strconv.FormatBool(r.Push != nil)},
		{"http.uploadpack", strconv.FormatBool(r.Fetch || r.Push != nil)},
		{"receive.hideRefs", "refs/upstream"},
		{"receive.denyDeletes", strconv.FormatBool(r.Push == nil || !r.Push.Delete)},
		{"receive.fsckObjects", "true"},
		{"core.hooksPath", filepath.Join(dir, "torhaus-hooks")},
		{"gc.auto", "0"},
	}
	for _, kv := range settings {
		if _, err := git(dir, "config", kv[0], kv[1]); err != nil {
			return err
		}
	}
	// Hidden until 2026-12-30. The sandbox reads there what is upstream without
	// its waiting commits, to put them together anew on top of it.
	_, _ = git(dir, "config", "--unset-all", "uploadpack.hideRefs")
	hooks := filepath.Join(dir, "torhaus-hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		return err
	}
	for _, h := range []string{"pre-receive", "post-receive"} {
		script := fmt.Sprintf("#!/bin/sh\nexec %q hook %s -config %q -dir %q -remote %q\n", g.self, h, g.confPath, g.dir, r.Name)
		if err := os.WriteFile(filepath.Join(hooks, h), []byte(script), 0o700); err != nil {
			return err
		}
	}
	g.keepPushes(r.Name)
	g.pushes.number()
	return g.sync(r, true)
}

// keptRef is where a push stays readable for the sandbox, whatever becomes of
// it: an agent that is told to change its work must be able to get it back,
// also after its workspace was made new.
func keptRef(id int) string { return "refs/pushes/" + strconv.Itoa(id) }

func (g *gateway) keepPushes(name string) {
	all, _ := g.pushes.list()
	for _, p := range all {
		if p.Remote == name {
			_, _ = git(g.repoDir(name), "update-ref", keptRef(p.ID), p.Tip)
		}
	}
}

// offersWaiting says whether the sandbox goes on seeing its waiting push on a
// branch instead of the upstream: only while that push still builds on the
// upstream. Once the upstream moved past it, a pull must show the new commits,
// or the sandbox could never rebase. The waiting push stays for the human; the
// gateway never collects garbage (gc.auto 0), so its commits stay readable.
func (g *gateway) offersWaiting(dir, remote, branch, upstream string) bool {
	p := g.pushes.openOn(remote, branch)
	if p == nil {
		return false
	}
	_, err := git(dir, "merge-base", "--is-ancestor", upstream, p.Tip)
	return err == nil
}

// sync brings the upstream's branches into refs/upstream/*, and into
// refs/heads/* wherever no push of the sandbox waits on that branch on top of them.
func (g *gateway) sync(r *remote, force bool) error {
	g.syncMu.Lock()
	defer g.syncMu.Unlock()
	if !force && time.Since(g.synced[r.Name]) < g.syncEvery {
		return nil
	}
	dir := g.repoDir(r.Name)
	// Reading a public repository needs no login. Without the token yet, the
	// gateway reads without one; a private repository then fails here, plainly.
	env, err := g.authEnv(r)
	if err != nil {
		logJSON("git_fetch_without_token", "remote", r.Name, "why", err.Error())
		env = nil
	}
	cmd := exec.Command("git", "fetch", "--prune", "--quiet", "--no-tags", r.URL, "+refs/heads/*:refs/upstream/*", "+refs/tags/*:refs/tags/*")
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("fetching %s: %v: %s", r.Name, err, scrub(string(out)))
	}
	g.synced[r.Name] = time.Now()
	ups, _ := git(dir, "for-each-ref", "--format=%(refname:strip=2) %(objectname)", "refs/upstream/")
	upstream := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(ups), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			upstream[f[0]] = f[1]
		}
	}
	heads, _ := git(dir, "for-each-ref", "--format=%(refname:strip=2) %(objectname)", "refs/heads/")
	local := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(heads), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			local[f[0]] = f[1]
		}
	}
	for b, sha := range upstream {
		if local[b] != sha && !g.offersWaiting(dir, r.Name, b, sha) {
			if _, err := git(dir, "update-ref", "refs/heads/"+b, sha); err != nil {
				return err
			}
		}
	}
	for b := range local {
		if _, ok := upstream[b]; !ok && g.pushes.openOn(r.Name, b) == nil {
			_, _ = git(dir, "update-ref", "-d", "refs/heads/"+b)
		}
	}
	if g.forge != nil {
		go func() { // a fetch of the sandbox does not wait for the picture of it
			if err := g.forge.mirror(dir, r.Name); err != nil {
				logJSON("forge_mirror_failed", "remote", r.Name, "error", err.Error())
			}
		}()
	}
	// HEAD follows the upstream's default branch, so that a clone checks out something.
	if def := defaultBranch(upstream); def != "" {
		_, _ = git(dir, "symbolic-ref", "HEAD", "refs/heads/"+def)
	}
	return nil
}

func defaultBranch(branches map[string]string) string {
	for _, b := range []string{"main", "master"} {
		if _, ok := branches[b]; ok {
			return b
		}
	}
	for b := range branches {
		return b
	}
	return ""
}

// ServeHTTP is the sandbox's side: git's smart HTTP for listed remotes.
func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/torhaus/remotes" && r.Method == http.MethodGet {
		// The rules are not secret: an agent that knows them wastes fewer pushes.
		type view struct {
			Name  string     `json:"name"`
			URL   string     `json:"url"`
			Fetch bool       `json:"fetch"`
			Push  *pushRules `json:"push"`
		}
		var out []view
		for _, rm := range g.conf.Remotes {
			out = append(out, view{rm.Name, rm.URL, rm.Fetch, rm.Push})
		}
		writeJSON(w, map[string]any{"remotes": out, "reviews": g.forge != nil, "reply": g.forge != nil && g.conf.Review.Agent.reply()})
		return
	}
	if r.URL.Path == "/torhaus/reviews" || strings.HasPrefix(r.URL.Path, "/torhaus/reviews/") {
		g.agentReviews(w, r)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	name := strings.TrimSuffix(parts[0], ".git")
	rm := g.conf.remote(name)
	if rm == nil || len(parts) < 2 || strings.Contains(r.URL.Path, "..") {
		http.Error(w, "no such repository", http.StatusNotFound)
		return
	}
	rest := parts[1]
	service := r.URL.Query().Get("service")
	pushing := rest == "git-receive-pack" || service == "git-receive-pack"
	switch {
	case rest == "info/refs" || rest == "git-upload-pack" || rest == "git-receive-pack":
	default:
		http.Error(w, "only git's smart protocol is served", http.StatusNotFound)
		return
	}
	if pushing && rm.Push == nil {
		http.Error(w, name+" is read only", http.StatusForbidden)
		return
	}
	if !pushing && !rm.Fetch && rm.Push == nil {
		http.Error(w, name+" may not be read", http.StatusForbidden)
		return
	}
	// The sandbox sees what is upstream now; a fetch at most every few seconds.
	if rest == "info/refs" {
		if err := g.sync(rm, false); err != nil {
			logJSON("git_sync_failed", "remote", name, "error", err.Error())
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, g.maxPush)
	h := &cgi.Handler{
		Path: gitPath(),
		Args: []string{"http-backend"},
		Root: "/",
		Env: []string{
			"GIT_PROJECT_ROOT=" + filepath.Join(g.dir, "repos"),
			"GIT_HTTP_EXPORT_ALL=1",
			"REMOTE_USER=sandbox",
			"GIT_HTTP_MAX_REQUEST_BUFFER=100M",
		},
		InheritEnv: []string{"PATH", "HOME"},
	}
	r.URL.Path = "/" + name + ".git/" + rest
	h.ServeHTTP(w, r)
}

func gitPath() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	return "/usr/bin/git"
}

// ---- the hooks: run by git, inside a push ---------------------------------

func runHook(which string, args []string) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	confPath := fs.String("config", "", "")
	dir := fs.String("dir", "", "")
	name := fs.String("remote", "", "")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	conf, err := loadConfig(*confPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "torhaus: the gateway's configuration cannot be read; nothing is accepted.")
		return 1
	}
	rm := conf.remote(*name)
	if rm == nil {
		fmt.Fprintln(os.Stderr, "torhaus: this repository is no longer listed; nothing is accepted.")
		return 1
	}
	var ups []update
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 {
			ups = append(ups, update{Old: f[0], New: f[1], Ref: f[2]})
		}
	}
	cwd, _ := os.Getwd()
	switch which {
	case "pre-receive":
		ps := checkPush(cwd, rm, ups)
		if len(ps) == 0 {
			return 0
		}
		fmt.Fprintln(os.Stderr, "torhaus: the push is refused. Nothing was sent anywhere.")
		for _, p := range ps {
			fmt.Fprintln(os.Stderr, "torhaus:  - "+string(p))
		}
		return 1
	case "post-receive":
		st := &store{dir: filepath.Join(*dir, "pushes")}
		for _, u := range ups {
			if !strings.HasPrefix(u.Ref, "refs/heads/") || u.New == zero {
				continue
			}
			branch := strings.TrimPrefix(u.Ref, "refs/heads/")
			base, _ := git(cwd, "rev-parse", "--verify", "--quiet", "refs/upstream/"+branch)
			base = strings.TrimSpace(base)
			if base == "" {
				base = zero
			}
			p := &push{Remote: rm.Name, Branch: branch, Base: base, Tip: u.New, Status: "reviewing", Hold: rm.Push.Hold, Commits: commitsOf(cwd, u.New)}
			before := st.openOn(rm.Name, branch)
			if before != nil && len(p.Commits) == 0 {
				if err := st.withdraw(before.ID); err != nil {
					fmt.Fprintln(os.Stderr, "torhaus: the push arrived, but could not be recorded: "+err.Error())
					continue
				}
				fmt.Fprintf(os.Stderr, "torhaus: push #%d is taken back: nothing of it waits any more. Your commits are kept: git fetch origin %s\n", before.ID, keptRef(before.ID))
				continue
			}
			p.compare(cwd, before)
			if err := st.add(p); err != nil {
				fmt.Fprintln(os.Stderr, "torhaus: the push arrived, but could not be recorded: "+err.Error())
				continue
			}
			_, _ = git(cwd, "update-ref", keptRef(p.ID), p.Tip)
			if p.Replaced > 0 {
				fmt.Fprintf(os.Stderr, "torhaus: %s\n", p.replacedWords())
			}
			switch rm.Push.Hold {
			case "never":
				fmt.Fprintf(os.Stderr, "torhaus: push #%d passed the rules. It goes upstream after the model's review.\n", p.ID)
			default:
				fmt.Fprintf(os.Stderr, "torhaus: push #%d passed the rules and is held for review. It is not upstream yet. You will be told the result in your room; meanwhile, go on working.\n", p.ID)
			}
		}
		return 0
	}
	return 2
}

func commitsOf(dir, tip string) []commit {
	out, err := git(dir, "log", "--format=%H%x1f%s%x1f%an <%ae>", tip, "--not", "--glob=refs/upstream/*")
	if err != nil {
		return nil
	}
	var cs []commit
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\x1f")
		if len(f) != 3 {
			continue
		}
		files, _ := git(dir, "diff-tree", "-r", "--root", "--no-commit-id", "--name-only", f[0])
		cs = append(cs, commit{SHA: f[0], Subject: f[1], Author: f[2], Files: len(strings.Fields(files))})
	}
	return cs
}

// ---- after the push: review, hold, send ----------------------------------

// worker reviews new pushes and sends approved ones, one at a time.
func (g *gateway) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		g.step()
	}
}

// step does one round of work; the tests call it directly.
func (g *gateway) step() {
	all, err := g.pushes.list()
	if err != nil {
		return
	}
	for i := len(all) - 1; i >= 0; i-- { // oldest first
		p := all[i]
		switch p.Status {
		case "reviewing":
			g.reviewPush(p)
		case "approved":
			g.send(p.ID)
		}
	}
	g.reviews(all)
	g.freshen() // after a look at the decisions: what is decided does not move
	g.sendNews()
}

func (g *gateway) diff(p *push) (string, error) {
	dir := g.repoDir(p.Remote)
	if p.Base == zero {
		return git(dir, "log", "-p", "--reverse", "--format=commit %H%nAuthor: %an <%ae>%n%n%B", "--no-color", "--no-ext-diff", "--no-textconv", p.Tip, "--not", "--glob=refs/upstream/*")
	}
	return git(dir, "log", "-p", "--reverse", "--format=commit %H%nAuthor: %an <%ae>%n%n%B", "--no-color", "--no-ext-diff", "--no-textconv", p.Base+".."+p.Tip)
}

func (g *gateway) reviewPush(p *push) {
	d, err := g.diff(p)
	var cs []comment
	var took time.Duration
	if err != nil {
		cs = []comment{{By: "model", Severity: "medium", Text: "The diff could not be made for the model: " + err.Error()}}
	} else {
		cs, took = g.rv.review(d)
	}
	next := "held"
	switch p.Hold {
	case "never":
		next = "approved"
	case "on_comments":
		if len(cs) == 0 && g.rv != nil {
			next = "approved"
		}
	}
	q, err := g.pushes.update(p.ID, func(q *push) error {
		if q.Status != "reviewing" {
			return errors.New("changed meanwhile")
		}
		q.Comments = append(q.Comments, cs...)
		q.ReviewMS = took.Milliseconds()
		q.Status = next
		if next == "approved" {
			q.DecidedBy = "rules (hold: " + p.Hold + ")"
		}
		return nil
	})
	if err != nil {
		return
	}
	logJSON("git_push_reviewed", "id", strconv.Itoa(q.ID), "remote", q.Remote, "branch", q.Branch, "comments", strconv.Itoa(len(cs)), "status", q.Status, "ms", strconv.FormatInt(took.Milliseconds(), 10))
}

// decide is the human's verdict from the admin page.
func (g *gateway) decide(id int, allow bool, by, text string) (*push, error) {
	p, err := g.pushes.update(id, func(p *push) error {
		if p.Status != "held" && p.Status != "reviewing" {
			return fmt.Errorf("push #%d is %s; there is nothing to decide", p.ID, p.Status)
		}
		if strings.TrimSpace(text) != "" {
			p.Comments = append(p.Comments, comment{By: by, Text: strings.TrimSpace(text)})
		}
		p.DecidedBy = by
		if allow {
			p.Status = "approved"
		} else {
			p.Status = "refused"
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	logJSON("git_push_decided", "id", strconv.Itoa(id), "by", by, "allow", strconv.FormatBool(allow))
	if text = strings.TrimSpace(text); text != "" && p.ReviewNo > 0 {
		g.addWords(p, comment{By: by, Text: text})
	}
	if !allow {
		g.resetBranch(p)
		g.tell(p)
		return p, nil
	}
	g.send(id)
	p, _ = g.pushes.get(id)
	return p, nil
}

// send pushes an approved push upstream, with a token asked for just now.
func (g *gateway) send(id int) {
	// The decision sends at once, and the worker sends what is approved. The
	// second one waits here and then finds the push gone out.
	g.sendMu.Lock()
	defer g.sendMu.Unlock()
	p, err := g.pushes.get(id)
	if err != nil || p.Status != "approved" {
		return
	}
	rm := g.conf.remote(p.Remote)
	if rm == nil {
		return
	}
	env, err := g.authEnv(rm)
	if err == nil && rm.Secret == "" && !g.anyUpstream {
		err = errors.New("no secret is configured for this remote, so nothing can be pushed")
	}
	if err != nil {
		// Stays approved: it goes out when the token is there.
		_, _ = g.pushes.update(id, func(p *push) error { p.Error = "waiting for a token: " + err.Error(); return nil })
		return
	}
	dir := g.repoDir(p.Remote)
	cmd := exec.Command("git", "push", "--porcelain", "--quiet", rm.URL, p.Tip+":refs/heads/"+p.Branch)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	out, perr := cmd.CombinedOutput()
	status, msg := "pushed", ""
	if perr != nil {
		msg = scrub(string(out))
		status = "failed"
		if strings.Contains(msg, "rejected") || strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first") {
			status = "outdated"
			msg = "the branch moved upstream meanwhile; run 'git fetch' and 'git rebase origin/" + p.Branch + "', then push again"
		}
	}
	q, _ := g.pushes.update(id, func(p *push) error { p.Status, p.Error = status, msg; return nil })
	logJSON("git_push_sent", "id", strconv.Itoa(id), "status", status)
	_ = g.sync(rm, true)
	if status != "pushed" {
		g.resetBranch(q)
	}
	if g.forge != nil && q != nil {
		g.forge.forget(rm.Name) // a merge over there moved its branch, whatever came of it
		if err := g.forge.mirror(dir, rm.Name); err != nil {
			logJSON("forge_mirror_failed", "remote", rm.Name, "error", err.Error())
		}
		g.forge.after(q)
		if q.ReviewNo > 0 {
			what := map[string]string{
				"pushed":   fmt.Sprintf("Review #%d is done: %s upstream now, on %s %s.", q.ReviewNo, map[bool]string{true: "its commit is", false: "its " + count(len(q.Commits), "commit") + " are"}[len(q.Commits) == 1], q.Remote, q.Branch),
				"outdated": fmt.Sprintf("Review #%d was not sent: %s %s moved upstream meanwhile. The agent is told to rebase and push again.", q.ReviewNo, q.Remote, q.Branch),
				"failed":   fmt.Sprintf("Review #%d was not sent: %s", q.ReviewNo, q.Error),
			}[q.Status]
			g.tellHumans(news{Text: what, Remote: q.Remote, No: q.ReviewNo})
		}
	}
	g.tell(q)
}

// resetBranch puts a branch back to its upstream state after a push that did
// not go out, so that the sandbox's next pull shows the truth.
func (g *gateway) resetBranch(p *push) {
	if p == nil {
		return
	}
	dir := g.repoDir(p.Remote)
	head, _ := git(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+p.Branch)
	if strings.TrimSpace(head) != p.Tip {
		return // something newer is there
	}
	if up, err := git(dir, "rev-parse", "--verify", "--quiet", "refs/upstream/"+p.Branch); err == nil {
		_, _ = git(dir, "update-ref", "refs/heads/"+p.Branch, strings.TrimSpace(up))
	} else {
		_, _ = git(dir, "update-ref", "-d", "refs/heads/"+p.Branch)
	}
}

// tell writes the outcome into the agent's room. A refusal carries the
// human's words: that is how a reviewer talks to the agent.
func (g *gateway) tell(p *push) {
	if p == nil {
		return
	}
	var b strings.Builder
	switch p.Status {
	case "pushed":
		fmt.Fprintf(&b, "🔁 Push #%d to %s %s is upstream now (approved by %s).", p.ID, p.Remote, p.Branch, p.DecidedBy)
	case "refused":
		fmt.Fprintf(&b, "🔁 Push #%d to %s %s was refused by %s and is not upstream. Your branch in the gateway is back at the upstream state. Your commits are kept: git fetch origin %s", p.ID, p.Remote, p.Branch, p.DecidedBy, keptRef(p.ID))
	case "outdated":
		fmt.Fprintf(&b, "🔁 Push #%d to %s %s was approved, but the branch moved upstream meanwhile. Run 'git fetch' and 'git rebase origin/%s', then push again.", p.ID, p.Remote, p.Branch, p.Branch)
	case "failed":
		fmt.Fprintf(&b, "🔁 Push #%d to %s %s was approved, but sending it failed: %s", p.ID, p.Remote, p.Branch, p.Error)
	default:
		return
	}
	if g.forge != nil && p.ReviewNo > 0 {
		// The words are in the conversation there; both are told together.
		g.outcome(p, strings.TrimPrefix(b.String(), "🔁 "))
		return
	}
	for _, c := range p.Comments {
		if c.By == "model" {
			continue // the model's comments are for the human; the human passes on what matters
		}
		b.WriteString("\n" + c.said())
	}
	if err := g.notify(b.String()); err != nil {
		logJSON("git_notify_failed", "error", err.Error())
	}
}

// ---- the admin page's side -------------------------------------------------

func (g *gateway) controlHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/pushes", func(w http.ResponseWriter, r *http.Request) {
		all, err := g.pushes.list()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if len(all) > 200 {
			all = all[:200]
		}
		writeJSON(w, map[string]any{"pushes": all, "remotes": g.conf.Remotes})
	})
	mux.HandleFunc("/branches", func(w http.ResponseWriter, r *http.Request) {
		out := map[string][]string{}
		for _, rm := range g.conf.Remotes {
			names, _ := git(g.repoDir(rm.Name), "for-each-ref", "--format=%(refname:strip=2)", "refs/upstream/")
			out[rm.Name] = strings.Fields(names)
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/push", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		p, err := g.pushes.get(id)
		if err != nil {
			http.Error(w, "no such push", 404)
			return
		}
		d, err := g.diff(p)
		if err != nil {
			d = "the diff could not be made: " + err.Error()
		}
		if len(d) > 4<<20 {
			d = d[:4<<20] + "\n… (cut at 4 MB)"
		}
		writeJSON(w, map[string]any{"push": p, "diff": d})
	})
	mux.HandleFunc("/summary", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		s, err := g.summary(r.URL.Query().Get("remote"), r.URL.Query().Get("sha"), id)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		writeJSON(w, map[string]string{"summary": s})
	})
	mux.HandleFunc("/decide", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", 405)
			return
		}
		var in struct {
			ID      int    `json:"id"`
			Allow   bool   `json:"allow"`
			By      string `json:"by"`
			Comment string `json:"comment"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil || in.By == "" {
			http.Error(w, "id, allow, by and comment", 400)
			return
		}
		p, err := g.decide(in.ID, in.Allow, in.By, in.Comment)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "push": p})
			return
		}
		writeJSON(w, map[string]any{"push": p})
	})
	return mux
}

var isSHA = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// ---- tokens --------------------------------------------------------------

// authEnv gives git the upstream login through its environment: never on the
// command line, where other processes could read it, and never in a file.
func (g *gateway) authEnv(r *remote) ([]string, error) {
	if r.Secret == "" {
		return nil, nil
	}
	if g.secrets == nil {
		return nil, errors.New("no keystore is configured")
	}
	tok, err := g.secrets.token(r.Secret)
	if err != nil {
		return nil, err
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic " + basic,
	}, nil
}

// scrub keeps anything that looks like a login out of what is shown and logged.
func scrub(s string) string {
	if len(findSecrets("+"+strings.ReplaceAll(s, "\n", "\n+"))) > 0 {
		return "(the message of git contained something like a credential and is not shown)"
	}
	if len(s) > 2000 {
		s = s[:2000]
	}
	return strings.TrimSpace(s)
}
