// torhaus-packages is the package mirror: the one place a sandbox gets
// libraries from. It speaks the registries' own protocols on a Unix socket, so
// that npm, Gradle and Maven need nothing but a changed address.
//
// It is read only: GET and HEAD, nothing else, so nothing the sandbox writes
// leaves through it. It asks only the upstreams it was configured with, over
// HTTPS to public addresses. A package newer than the cooldown is not handed
// out: it is held, and a human allows or refuses it on the admin page. Every
// answer is written down.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"torhaus/internal/holds"
)

type mirror struct {
	cooldown   time.Duration
	ask        bool // a version that is too new waits for a human; otherwise it is just not there
	now        func() time.Time
	npm        string   // upstream npm registry, ending in /; "" = off
	maven      []string // upstream Maven repositories, in order; empty = off
	gradleDist string   // upstream of the Gradle distributions; "" = off
	self       string   // the mirror's address as the sandbox sees it
	cache      string   // downloaded files
	held       string   // one JSON file per held package, for the admin page
	allowFile  string   // what a human allowed or refused
	decisions  *holds.Decisions
	rec        *recorder
	hc         *http.Client
	maxBytes   int64
	locks      keyLocks
	retryWait  time.Duration // first wait when an upstream is busy; doubles each try
	slotsMu    sync.Mutex
	slots      map[string]chan struct{}
	packuments packumentCache
}

func main() {
	socket := flag.String("socket", "", "Unix socket to listen on; only a sandbox that may install packages gets it")
	self := flag.String("self", "http://127.0.0.1:8083", "the mirror's address inside the sandbox")
	dir := flag.String("dir", "", "the mirror's own folder: cache/, held/, allowed.txt, packages.jsonl")
	cooldown := flag.Duration("cooldown", 7*24*time.Hour, "the mirror shows the registries as they were this long ago")
	ask := flag.Bool("ask", false, "a newer version that is asked for by name is held for a human to allow")
	npm := flag.String("npm", "https://registry.npmjs.org/", "upstream npm registry; empty switches npm off")
	maven := flag.String("maven", "https://repo.maven.apache.org/maven2/,https://plugins.gradle.org/m2/", "upstream Maven repositories, comma-separated, tried in order; empty switches Maven off")
	gradleDist := flag.String("gradle-dist", "https://services.gradle.org/distributions/", "upstream of the Gradle distributions; empty switches them off")
	maxBytes := flag.Int64("max-bytes", 1<<30, "largest file handed out")
	flag.Parse()
	if *socket == "" || *dir == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-packages -socket PATH -dir DIR")
		os.Exit(2)
	}
	m := &mirror{
		cooldown: *cooldown, ask: *ask, now: time.Now, self: strings.TrimRight(*self, "/"),
		npm: slash(*npm), gradleDist: slash(*gradleDist), maxBytes: *maxBytes,
		cache: filepath.Join(*dir, "cache"), held: filepath.Join(*dir, "held"),
		allowFile: filepath.Join(*dir, "allowed.txt"),
		rec:       &recorder{path: filepath.Join(*dir, "packages.jsonl")},
	}
	for _, u := range strings.Split(*maven, ",") {
		if u = strings.TrimSpace(u); u != "" {
			m.maven = append(m.maven, slash(u))
		}
	}
	// The address is checked where the connection is made: HTTPS, public, nothing else.
	d := &net.Dialer{Timeout: 20 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" || !public(net.ParseIP(host)) {
			return errors.New("not a public address on port 443: " + address)
		}
		return nil
	}}
	m.hc = named(&http.Client{
		Timeout:   30 * time.Minute, // a large file on a slow line; the dial and the headers have their own limits
		Transport: &http.Transport{DialContext: d.DialContext, Proxy: nil, TLSHandshakeTimeout: 20 * time.Second, ResponseHeaderTimeout: 60 * time.Second, MaxIdleConnsPerHost: 8},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" {
				return errors.New("redirect to something other than https")
			}
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	})
	for _, d := range []string{m.cache, m.held} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(*socket), 0o700); err != nil {
		log.Fatal(err)
	}
	_ = os.Remove(*socket)
	l, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Chmod(*socket, 0o666) // the sandbox's user is another uid; the directory decides who reaches it
	log.Printf(`{"event":"packages_started","socket":%q,"cooldown":%q,"npm":%q,"maven":%q,"gradle_dist":%q}`,
		*socket, cooldown.String(), m.npm, strings.Join(m.maven, ","), m.gradleDist)
	srv := &http.Server{Handler: m, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(l))
}

// named gives every request the mirror's own name. Registries behind
// Cloudflare answer 429 to Go's default User-Agent; a plain name, nothing
// about the installation or its owner, is enough.
func named(c *http.Client) *http.Client {
	base := c.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	c.Transport = userAgent{base}
	return c
}

type userAgent struct{ next http.RoundTripper }

func (u userAgent) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", "torhaus-packages/1.0")
	return u.next.RoundTrip(r)
}

func slash(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || strings.HasSuffix(u, "/") {
		return u
	}
	return u + "/"
}

// public reports whether ip is an address on the internet, not one of ours.
func public(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, cidr := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "0.0.0.0/8", "240.0.0.0/4", "64:ff9b::/96"} {
		_, n, _ := net.ParseCIDR(cidr)
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

func (m *mirror) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "the mirror is read only", http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.EscapedPath()
	if strings.Contains(p, "..") || strings.Contains(p, "//") || strings.Contains(p, "\\") {
		http.Error(w, "no such path", http.StatusBadRequest)
		return
	}
	switch {
	case strings.HasPrefix(p, "/npm/") && m.npm != "":
		m.serveNPM(w, r, strings.TrimPrefix(p, "/npm/"))
	case strings.HasPrefix(p, "/maven/") && len(m.maven) > 0:
		m.serveMaven(w, r, strings.TrimPrefix(p, "/maven/"))
	case strings.HasPrefix(p, "/gradle-dist/") && m.gradleDist != "":
		m.serveGradleDist(w, r, strings.TrimPrefix(p, "/gradle-dist/"))
	default:
		http.Error(w, "the mirror does not serve this", http.StatusNotFound)
	}
}

// heldAnswer tells the sandbox, in one sentence it can act on, why it got no file.
func (m *mirror) heldAnswer(w http.ResponseWriter, eco, name, version string, published time.Time) {
	switch m.decision(eco, name, version) {
	case "refuse":
		m.rec.log("package_refused", "ecosystem", eco, "name", name, "version", version, "why", "refused by a human")
		refuse(w, eco, fmt.Sprintf("%s %s@%s was refused by a human. Use an older version.", eco, name, version))
		return
	}
	age := ageDays(m.now(), published)
	if !m.ask {
		m.rec.log("package_too_new", "ecosystem", eco, "name", name, "version", version, "age_days", fmt.Sprint(age))
		how := "Use an older version; the listing names the ones there are."
		if eco == "npm" {
			how = "If package-lock.json names it, delete package-lock.json and node_modules and run npm install: npm then chooses versions that are here."
		}
		refuse(w, eco, fmt.Sprintf("%s %s@%s is %d days old. This mirror shows the registry as it was %d days ago, so that version is not here. %s",
			eco, name, version, age, int(m.cooldown.Hours()/24), how))
		return
	}
	if err := holds.Hold(m.held, eco, name, version, age, m.now()); err != nil {
		log.Printf("hold: %v", err)
	}
	m.rec.log("package_held", "ecosystem", eco, "name", name, "version", version, "age_days", fmt.Sprint(age))
	refuse(w, eco, fmt.Sprintf("%s %s@%s is %d days old, newer than the cooldown of %d days. It is held until a human allows it on the admin page. Use an older version, or ask in your room and try again later.",
		eco, name, version, age, int(m.cooldown.Hours()/24)))
}

// refuse answers 403 with the reason where the client shows it: npm prints
// the "error" field of a JSON body and ignores plain text.
func refuse(w http.ResponseWriter, eco, why string) {
	if eco == "npm" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": why})
		return
	}
	http.Error(w, why, http.StatusForbidden)
}

func ageDays(now, t time.Time) int {
	d := int(now.Sub(t).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}

// tooNew says whether a file published at t must wait for a human.
func (m *mirror) tooNew(eco, name, version string, t time.Time) bool {
	if m.decision(eco, name, version) == "allow" {
		return false
	}
	if m.decision(eco, name, version) == "refuse" {
		return true
	}
	return t.IsZero() || m.now().Sub(t) < m.cooldown
}

// decision is "allow", "refuse" or "" for a package.
func (m *mirror) decision(eco, name, version string) string {
	if m.decisions == nil || m.decisions.Path != m.allowFile {
		m.decisions = &holds.Decisions{Path: m.allowFile}
	}
	return m.decisions.Of(eco, name, version)
}
