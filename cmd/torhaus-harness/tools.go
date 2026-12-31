package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The tools a sandbox may be given beside the model: a package mirror and a
// git gateway. Each is a mounted socket that the harness puts on a loopback
// port, and each is told to the tools that use it by their own configuration
// files, so that npm, Gradle and git need no command line of their own.

// gitRemote is what the git gateway says about one remote: its rules are not
// secret, and an agent that knows them wastes fewer pushes.
type gitRemote struct {
	Name  string   `json:"name"`
	URL   string   `json:"url"`
	Fetch bool     `json:"fetch"`
	Push  *gitPush `json:"push"`
}

type gitPush struct {
	Branches []string `json:"branches"`
	Paths    []string `json:"paths"`
	Hold     string   `json:"hold"`
	Replace  *bool    `json:"replace_waiting"`
}

// replaces: the gateway says it outright; one that does not cannot do it.
func (p *gitPush) replaces() bool { return p.Replace != nil && *p.Replace }

// systemMark starts every message of the system account that is meant for the
// agent: the result of a review. Nothing else from that account is a task.
const systemMark = "🔁 "

func (h *harness) systemTask(sender, body string) bool {
	return h.st.System != "" && sender == h.st.System && strings.HasPrefix(body, systemMark)
}

func (h *harness) remotes() []gitRemote {
	if h.gitListen == "" {
		return nil
	}
	hc := &http.Client{Timeout: 10 * time.Second}
	res, err := hc.Get("http://" + h.gitListen + "/torhaus/remotes")
	if err != nil {
		logJSON("git_remotes_failed", "error", err.Error())
		return nil
	}
	defer res.Body.Close()
	var out struct {
		Remotes []gitRemote `json:"remotes"`
		Reviews bool        `json:"reviews"`
		Reply   bool        `json:"reply"`
	}
	if json.NewDecoder(res.Body).Decode(&out) != nil {
		return nil
	}
	h.reviews, h.reviewReply = out.Reviews, out.Reply
	return out.Remotes
}

func (h *harness) writeToolConfig() error {
	if h.packagesListen != "" {
		base := "http://" + h.packagesListen
		files := map[string]string{
			".npmrc": "# Written by Torhaus: the package mirror is the only registry.\n" +
				"registry=" + base + "/npm/\naudit=false\nfund=false\nupdate-notifier=false\n",
			".gradle/init.d/torhaus-mirror.gradle": gradleInit(base),
			".m2/settings.xml": `<settings><!-- Written by Torhaus: the package mirror is the only repository. -->
  <mirrors><mirror><id>torhaus</id><mirrorOf>external:*</mirrorOf><url>` + base + `/maven/</url></mirror></mirrors>
</settings>
`,
			".gradle/gradle.properties": "# Written by Torhaus.\norg.gradle.daemon.idletimeout=900000\n",
		}
		for name, text := range files {
			if err := writeFile(filepath.Join(h.home, name), text, 0o644); err != nil {
				return err
			}
		}
		if err := writeFile(filepath.Join(h.home, "bin", "torhaus-gradle-seed"), gradleSeed(base), 0o755); err != nil {
			return err
		}
	}
	h.refreshTools()
	if h.gitListen != "" && !h.knowsRemotes() {
		go h.awaitRemotes(2*time.Second, 5*time.Minute)
	}
	return nil
}

func (h *harness) knowsRemotes() bool {
	h.toolsMu.Lock()
	defer h.toolsMu.Unlock()
	return len(h.gitRemotes) > 0
}

// awaitRemotes goes on asking: both start together, and the gateway first
// copies its repositories, which can take minutes.
func (h *harness) awaitRemotes(every, limit time.Duration) {
	for end := time.Now().Add(limit); time.Now().Before(end); {
		time.Sleep(every)
		if h.refreshTools(); h.knowsRemotes() {
			return
		}
	}
}

// refreshTools asks the git gateway for its remotes and rules. At start the
// gateway may still be starting, and later a human may change the rules; so it
// is asked again at each task. Without an answer, what was known stays.
func (h *harness) refreshTools() {
	if h.gitListen == "" {
		return
	}
	h.toolsMu.Lock()
	defer h.toolsMu.Unlock()
	if rs := h.remotes(); len(rs) > 0 {
		var b strings.Builder
		b.WriteString("# Written by Torhaus: the repositories outside are reached through the git gateway.\n")
		for _, r := range rs {
			fmt.Fprintf(&b, "[url \"http://%s/%s.git\"]\n\tinsteadOf = %s\n", h.gitListen, r.Name, r.URL)
		}
		// forkPoint off: when the gateway stops offering a waiting push because
		// the upstream moved on, a rebase must replay the agent's own commits
		// and not drop them as "rewritten upstream". git pull --rebase ignores
		// this setting, so the gateway's advice is git fetch, then git rebase.
		b.WriteString("[pull]\n\trebase = true\n[rebase]\n\tforkPoint = false\n[init]\n\tdefaultBranch = main\n")
		if err := writeFile(filepath.Join(h.home, ".gitconfig"), b.String(), 0o644); err != nil {
			logJSON("gitconfig_failed", "error", err.Error())
			return
		}
		cmd := filepath.Join(h.home, "bin", "torhaus-review")
		if h.reviews {
			if err := writeFile(cmd, strings.ReplaceAll(reviewPy, "{{LISTEN}}", h.gitListen), 0o700); err != nil {
				logJSON("review_command_failed", "error", err.Error())
				h.reviews = false
			}
		} else {
			_ = os.Remove(cmd)
		}
		h.gitRemotes = rs
		logJSON("git_remotes", "count", fmt.Sprint(len(rs)))
	}
}

func writeFile(path, text string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// gradleInit points every repository of a build, its plugins included, at the
// mirror, except folders. Gradle refuses plain HTTP unless told; the mirror is on loopback.
func gradleInit(base string) string {
	return `// Written by Torhaus: the package mirror is the only repository.
def torhausMirror = '` + base + `/maven/'
def redirect = { repos ->
    repos.configureEach { repo ->
        if (repo instanceof MavenArtifactRepository) {
            // A folder (a staging repository in the workspace) needs no network.
            if (repo.url?.scheme == 'file') return
            repo.url = torhausMirror
            repo.allowInsecureProtocol = true
        } else if (repo instanceof IvyArtifactRepository) {
            repos.remove(repo)
        }
    }
}
beforeSettings { settings ->
    redirect(settings.pluginManagement.repositories)
    settings.pluginManagement.repositories.maven { url = torhausMirror; allowInsecureProtocol = true }
    redirect(settings.dependencyResolutionManagement.repositories)
    settings.buildscript.repositories.with { redirect(it) }
}
allprojects {
    buildscript.repositories.with { redirect(it) }
    redirect(repositories)
}
`
}

// gradleSeed puts the Gradle distribution that a project's wrapper names into
// the wrapper's own folder, fetched from the mirror and checked against the
// wrapper's sha256, so that ./gradlew finds it and does not try the internet.
func gradleSeed(base string) string {
	return `#!/usr/bin/env python3
# torhaus-gradle-seed [DIR] - fetch the Gradle distributions that DIR's wrappers name from the package mirror.
import hashlib, os, pathlib, subprocess, sys, urllib.request, urllib.error

MIRROR = "` + base + `/gradle-dist/"

def unpack(zipfile, marker):
    # A wrapper that finds only the zip checks its download address first, which
    # fails here. Unpacked, with the wrapper's marker, it is used as it is.
    # unzip keeps the executable bits that Python's zipfile drops.
    subprocess.run(["unzip", "-q", "-o", str(zipfile), "-d", str(zipfile.parent)], check=True)
    marker.write_text("")

root = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
home = pathlib.Path(os.environ.get("GRADLE_USER_HOME", pathlib.Path.home() / ".gradle"))
found = 0
for props in root.rglob("gradle/wrapper/gradle-wrapper.properties"):
    if "node_modules" in props.parts or "build" in props.parts:
        continue
    kv = {}
    for line in props.read_text().splitlines():
        if "=" in line and not line.lstrip().startswith("#"):
            k, v = line.split("=", 1)
            kv[k.strip()] = v.strip().replace("\\:", ":")
    url = kv.get("distributionUrl", "")
    if not url:
        continue
    found += 1
    zipname = url.rsplit("/", 1)[-1]
    name = zipname[:-4] if zipname.endswith(".zip") else zipname
    digest = hashlib.md5(url.encode()).digest()
    n = int.from_bytes(digest, "big")
    h = ""
    while n:
        n, r = divmod(n, 36)
        h = "0123456789abcdefghijklmnopqrstuvwxyz"[r] + h
    target = home / "wrapper" / "dists" / name / (h or "0") / zipname
    marker = target.with_name(zipname + ".ok")
    if marker.exists():
        print(f"{props.relative_to(root)}: {zipname} is already there")
        continue
    if target.exists():
        unpack(target, marker)
        print(f"{props.relative_to(root)}: {zipname} is unpacked")
        continue
    try:
        data = urllib.request.urlopen(MIRROR + zipname, timeout=1800).read()
    except urllib.error.HTTPError as e:
        print(f"{props.relative_to(root)}: the mirror answered {e.code}: {e.read().decode(errors='replace').strip()}", file=sys.stderr)
        sys.exit(1)
    want = kv.get("distributionSha256Sum")
    if want and hashlib.sha256(data).hexdigest() != want:
        print(f"{zipname}: the sha256 does not match the wrapper's; not used", file=sys.stderr)
        sys.exit(1)
    target.parent.mkdir(parents=True, exist_ok=True)
    tmp = target.with_suffix(".part")
    tmp.write_bytes(data)
    tmp.rename(target)
    unpack(target, marker)
    print(f"{props.relative_to(root)}: {zipname} is in place ({len(data)//1048576} MB)")
if not found:
    print("no gradle/wrapper/gradle-wrapper.properties below " + str(root))
`
}

// toolEnv is what a task's environment needs for the tools. Java takes its
// home from the user database, not from HOME, so Gradle is told where its own is.
func (h *harness) toolEnv() []string {
	if h.packagesListen == "" {
		return nil
	}
	return []string{"GRADLE_USER_HOME=" + filepath.Join(h.home, ".gradle")}
}

// toolLines is the briefing's part about the mirror and the git gateway: only
// what this sandbox has, and the rules as they are.
func (h *harness) toolLines() []string {
	h.toolsMu.Lock()
	defer h.toolsMu.Unlock()
	var lines []string
	if b, err := os.ReadFile(h.debianList); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		lines = append(lines,
			"- these Debian packages were added to this sandbox for your work: "+strings.Join(strings.Split(strings.TrimSpace(string(b)), "\n"), ", ")+".",
			"  `dpkg -L <package>` lists its files. In here no service runs by itself: start what you need, with a configuration of your own in "+h.workspace+".",
			"  You cannot install more. If something is missing for the task, name it in your report.",
		)
	}
	if h.packagesListen != "" {
		seed := filepath.Join(h.home, "bin", "torhaus-gradle-seed")
		lines = append(lines,
			"- a package mirror is your only source of libraries: npm, Maven and Gradle are already set up to use it (~/.npmrc, ~/.gradle/init.d, ~/.m2).",
			"  It shows the registries as they were some days ago: newer versions are not listed, and asking for one by name is refused.",
			"  A lock file may name such versions. Then make it again from what the mirror shows (npm: delete package-lock.json and node_modules, npm install),",
			"  and say so in your report. If you need one certain newer version, say which and why.",
			"  Gradle wrappers: run `"+seed+"` in a project before ./gradlew, so the wrapper finds its distribution.",
		)
	}
	if len(h.gitRemotes) > 0 {
		lines = append(lines,
			"- a git gateway is your only way to repositories outside. Use their normal addresses; git is set up to go through the gateway:")
		for _, r := range h.gitRemotes {
			switch {
			case r.Push == nil:
				lines = append(lines, "  "+r.URL+": clone and pull only.")
			default:
				paths := "any path"
				if len(r.Push.Paths) > 0 {
					paths = strings.Join(r.Push.Paths, ", ")
				}
				hold := map[string]string{
					"always":      "every push is held for a human, who reviews it before it goes out",
					"on_comments": "a push goes out unless the reviewing model has concerns; then it is held for a human",
					"never":       "a push goes out after the checks",
				}[r.Push.Hold]
				lines = append(lines, fmt.Sprintf("  %s: clone and pull; push only to %s, only changes to %s; %s, no merge commits (git fetch, then git rebase origin/<branch>; not git pull --rebase, which can drop your commits that wait for review), no secrets. %s.",
					r.URL, strings.Join(r.Push.Branches, ", "), paths, map[bool]string{true: "a force push only to replace commits that wait for review", false: "no force push"}[r.Push.replaces()], hold))
				if r.Push.replaces() && r.Push.Hold != "never" {
					lines = append(lines,
						"  Commits that wait can be combined, reworded or dropped: git fetch origin refs/upstream/<branch> (what is upstream without them, in FETCH_HEAD), put your commits together anew on top of FETCH_HEAD, then git push --force origin HEAD:<branch>.",
						"  The answer to the push says whether the files are the same as before. Every push of yours changes what the reviewer is reading: push when a piece of work is done, not after each commit.")
				}
			}
		}
		lines = append(lines,
			"  A refused push tells you why at once. A held push is not upstream yet: go on working. The result comes into the room as a message starting with "+strings.TrimSpace(systemMark)+",",
			"  and a refusal carries the reviewer's comments: act on them, then push again.",
		)
		if h.reviews {
			lines = append(lines,
				"  When a push goes through and nobody said anything about it, you get no message: git fetch shows it.",
				"  A held push is a review, and the reviewer can also write without deciding. Such comments come into the room the same way, some minutes after the reviewer's last word.",
				"  torhaus-review lists your reviews, torhaus-review show '<id>' prints what was said in one.")
			if h.reviewReply {
				lines = append(lines,
					"  torhaus-review reply '<id>' [--to c<number>] \"text\" answers there, in public view of the reviewers: short, and only what a comment asks for. Changes you make by pushing again; they come into the same review.")
			}
		}
	}
	return lines
}

// reviewPy is the agent's way to the conversation about its pushes. It speaks
// to the git gateway only, which passes on words and nothing else.
const reviewPy = `#!/usr/bin/env python3
# torhaus-review                                  your reviews
# torhaus-review show ID                          what was said in one
# torhaus-review reply ID [--to c12] "text"       answer there
import json, re, sys, urllib.error, urllib.parse, urllib.request
BASE = "http://{{LISTEN}}/torhaus/reviews"

def ask(path, body=None):
    req = urllib.request.Request(BASE + path, data=None if body is None else json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        try:
            why = json.load(e)["error"]
        except (ValueError, KeyError):
            why = str(e)
        print("not done:", why)
    except Exception as e:
        print("the git gateway does not answer:", e)
    sys.exit(1)

def usage():
    print("usage: torhaus-review  |  torhaus-review show ID  |  torhaus-review reply ID [--to c12] \"text\"")
    sys.exit(2)

args = sys.argv[1:]
if not args or args == ["list"]:
    reviews = ask("")["reviews"]
    for r in reviews:
        print("%s  push #%d for %s: %s" % (r["id"], r["push"], r["branch"], r["status"]))
    if not reviews:
        print("No push of yours was reviewed or waits for a review.")
elif args[0] == "show" and len(args) == 2:
    print(ask("/show?id=" + urllib.parse.quote(args[1], safe=""))["text"], end="")
elif args[0] == "reply" and len(args) >= 3:
    what, to = args[2:], 0
    if what[0] == "--to" and len(what) > 2:
        m = re.fullmatch(r"\[?c?(\d+)\]?", what[1])
        if not m:
            usage()
        to, what = int(m.group(1)), what[2:]
    ask("/reply", {"id": args[1], "to": to, "text": " ".join(what)})
    print("posted in", args[1])
else:
    usage()
`
