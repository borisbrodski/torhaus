// torhaus-fetch is the research agent's way out: a small service on a Unix
// socket that fetches one page from a listed site and hands it back.
//
// The research agent holds no private data and is assumed to leak everything
// it sees; that is why it, and not the agent with the data, gets a way out.
// What must not happen is the other direction: that this way out reaches into
// the installation. So it speaks HTTPS on port 443 to names on a list, to
// public addresses only, with GET and nothing of the caller's attached, and it
// writes down every address it was asked for.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type fetcher struct {
	allow    []string
	hc       *http.Client
	maxBytes int64
	anyIP    bool // tests only: a test server lives on loopback
	anyPort  bool // tests only
	rec      *recorder
	kept     pages         // what was fetched a short while ago
	pause    time.Duration // the longest wait when a site asks to slow down
}

func main() {
	socket := flag.String("socket", "", "Unix socket to listen on; only the research sandbox gets it")
	allow := flag.String("allow", "", "comma-separated sites that may be fetched, subdomains included")
	maxBytes := flag.Int64("max-bytes", 2<<20, "largest page handed back")
	record := flag.String("record", "", "directory for what was fetched, for the humans' view")
	keepFor := flag.Duration("keep", 6*time.Hour, "how long a fetched page is handed out again without asking the site")
	flag.Parse()
	if *socket == "" || *allow == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-fetch -socket PATH -allow site[,site...]")
		os.Exit(2)
	}
	f := &fetcher{maxBytes: *maxBytes, pause: 15 * time.Second, kept: pages{ttl: *keepFor}, rec: &recorder{dir: *record, keep: 400}}
	for _, s := range strings.Split(*allow, ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			f.allow = append(f.allow, s)
		}
	}
	// The address is checked where the connection is made, not where the name
	// is looked up: a name that answers with a public address first and a
	// private one a moment later gets nowhere.
	d := &net.Dialer{Timeout: 15 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" || !public(net.ParseIP(host)) {
			return errors.New("not a public address on port 443: " + address)
		}
		return nil
	}}
	f.hc = &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{
		DialContext: d.DialContext, Proxy: nil, TLSHandshakeTimeout: 15 * time.Second, MaxIdleConnsPerHost: 2,
	}}
	if err := os.MkdirAll(filepath.Dir(*socket), 0o700); err != nil {
		log.Fatal(err)
	}
	_ = os.Remove(*socket)
	l, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Chmod(*socket, 0o600)
	logJSON("fetch_started", "socket", *socket, "allowed", strings.Join(f.allow, ","))
	log.Fatal(http.Serve(l, http.HandlerFunc(f.handle)))
}

func (f *fetcher) listed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return false
	}
	for _, a := range f.allow {
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

// public says whether an address is out on the internet: not this machine,
// not this network, not a link-local or carrier-shared or multicast range.
func public(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64 { // 100.64.0.0/10
		return false
	}
	return true
}

// check is asked for the first address and again for every redirect.
func (f *fetcher) check(u *url.URL) error {
	switch {
	case u.Scheme != "https":
		return errors.New("only https")
	case u.User != nil:
		return errors.New("no login in the address")
	case !f.listed(u.Hostname()):
		return errors.New("this site is not on the list")
	case !f.anyPort && u.Port() != "" && u.Port() != "443":
		return errors.New("only port 443")
	}
	if !f.anyIP {
		ips, err := net.DefaultResolver.LookupIP(context.Background(), "ip", u.Hostname())
		if err != nil {
			return errors.New("the name does not resolve")
		}
		for _, ip := range ips {
			if !public(ip) {
				return errors.New("the name leads to an address that is not public")
			}
		}
	}
	return nil
}

func (f *fetcher) handle(w http.ResponseWriter, r *http.Request) {
	deny := func(code int, target, why string) {
		logJSON("fetch_refused", "url", target, "reason", why)
		f.rec.save(fetchRecord{URL: target, Refused: why})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]string{"error": why})
	}
	if r.URL.Path != "/fetch" {
		deny(http.StatusNotFound, r.URL.Path, "the one call is GET /fetch?url=")
		return
	}
	if r.Method != http.MethodGet {
		deny(http.StatusMethodNotAllowed, "", "GET only: nothing is sent out but the address")
		return
	}
	target := r.URL.Query().Get("url")
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		deny(http.StatusForbidden, target, "not an address")
		return
	}
	if err := f.check(u); err != nil {
		deny(http.StatusForbidden, target, err.Error())
		return
	}
	hc := *f.hc
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return f.check(req.URL)
	}
	start := time.Now()
	pg, again := f.kept.get(u.String())
	if !again {
		pg, err = f.ask(&hc, u.String())
	}
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && f.isCheckErr(ue.Err) {
			deny(http.StatusForbidden, target, "a redirect was refused: "+ue.Err.Error())
			return
		}
		deny(http.StatusBadGateway, target, "the site did not answer")
		return
	}
	if pg.truncated {
		w.Header().Set("X-Torhaus-Truncated", "true")
	}
	if pg.ctype != "" {
		w.Header().Set("Content-Type", pg.ctype)
	}
	w.Header().Set("X-Torhaus-Final-URL", pg.final)
	w.WriteHeader(pg.status)
	w.Write(pg.body)
	ms := time.Since(start).Milliseconds()
	logJSON("fetched", "url", target, "final", pg.final, "status", fmt.Sprint(pg.status),
		"bytes", fmt.Sprint(len(pg.body)), "truncated", fmt.Sprint(pg.truncated), "ms", fmt.Sprint(ms), "kept", fmt.Sprint(again))
	title, text := plain(pg.ctype, string(pg.body))
	f.rec.save(fetchRecord{URL: target, Final: pg.final, Status: pg.status, Type: pg.ctype,
		Bytes: len(pg.body), Ms: ms, Truncated: pg.truncated, Title: title, Text: text})
}

// ask makes the request. A site that answers "too many requests" is asked
// again after the pause it names: seen 2026-12-20, when one request in seven
// came back with nothing but that.
func (f *fetcher) ask(hc *http.Client, target string) (page, error) {
	limit := f.maxBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	for try := 0; ; try++ {
		// A request of our own. Nothing the caller sent goes with it.
		req, _ := http.NewRequest("GET", target, nil)
		req.Header.Set("User-Agent", "torhaus-fetch")
		req.Header.Set("Accept", "text/html,text/plain,application/json,application/xml;q=0.9,*/*;q=0.5")
		resp, err := hc.Do(req)
		if err != nil {
			return page{}, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		resp.Body.Close()
		failed, busy := apiError(resp.Header.Get("Content-Type"), body)
		busy = busy || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable
		if busy && try < 3 {
			wait := time.Duration(1<<try) * 2 * time.Second
			if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
				wait = time.Duration(n) * time.Second
			}
			wait = min(wait, f.pause)
			logJSON("site_asks_to_wait", "url", target, "seconds", fmt.Sprint(wait.Seconds()))
			time.Sleep(wait)
			continue
		}
		pg := page{status: resp.StatusCode, ctype: resp.Header.Get("Content-Type"), final: resp.Request.URL.String(), body: body}
		if pg.truncated = int64(len(body)) > limit; pg.truncated {
			pg.body = body[:limit]
		}
		if pg.status == http.StatusOK && !failed {
			f.kept.put(target, pg)
		}
		return pg, nil
	}
}

// apiError says whether a JSON answer is an error in spite of its status, the
// way MediaWiki reports one, and whether it only asks to come back later.
func apiError(ctype string, body []byte) (failed, busy bool) {
	var a struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if !strings.Contains(ctype, "json") || json.Unmarshal(body, &a) != nil || a.Error.Code == "" {
		return false, false
	}
	c := a.Error.Code
	return true, strings.Contains(c, "busy") || c == "ratelimited" || c == "maxlag"
}

type page struct {
	status       int
	ctype, final string
	body         []byte
	truncated    bool
	at           time.Time
}

// pages keeps what was fetched, in memory. It spares the sites, and a question
// asked twice in an afternoon does not depend on them twice.
type pages struct {
	ttl  time.Duration
	mu   sync.Mutex
	m    map[string]page
	size int
}

func (p *pages) get(u string) (page, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pg, ok := p.m[u]
	return pg, ok && time.Since(pg.at) < p.ttl
}

func (p *pages) put(u string, pg page) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ttl <= 0 {
		return
	}
	if p.m == nil || p.size > 64<<20 {
		p.m, p.size = map[string]page{}, 0
	}
	pg.at = time.Now()
	p.m[u] = pg
	p.size += len(pg.body)
}

func (f *fetcher) isCheckErr(err error) bool {
	switch err.Error() {
	case "only https", "no login in the address", "this site is not on the list", "only port 443",
		"the name does not resolve", "the name leads to an address that is not public", "too many redirects":
		return true
	}
	return false
}

func logJSON(event string, kv ...string) {
	m := map[string]string{"event": event, "time": time.Now().Format(time.RFC3339)}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	fmt.Println(string(b))
}
