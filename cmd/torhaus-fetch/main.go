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
	"strings"
	"syscall"
	"time"
)

type fetcher struct {
	allow    []string
	hc       *http.Client
	maxBytes int64
	anyIP    bool // tests only: a test server lives on loopback
	anyPort  bool // tests only
}

func main() {
	socket := flag.String("socket", "", "Unix socket to listen on; only the research sandbox gets it")
	allow := flag.String("allow", "", "comma-separated sites that may be fetched, subdomains included")
	maxBytes := flag.Int64("max-bytes", 2<<20, "largest page handed back")
	flag.Parse()
	if *socket == "" || *allow == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-fetch -socket PATH -allow site[,site...]")
		os.Exit(2)
	}
	f := &fetcher{maxBytes: *maxBytes}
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
	// A request of our own. Nothing the caller sent goes with it.
	req, _ := http.NewRequest("GET", u.String(), nil)
	req.Header.Set("User-Agent", "torhaus-fetch")
	req.Header.Set("Accept", "text/html,text/plain,application/json,application/xml;q=0.9,*/*;q=0.5")
	start := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && f.isCheckErr(ue.Err) {
			deny(http.StatusForbidden, target, "a redirect was refused: "+ue.Err.Error())
			return
		}
		deny(http.StatusBadGateway, target, "the site did not answer")
		return
	}
	defer resp.Body.Close()
	limit := f.maxBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	truncated := int64(len(body)) > limit
	if truncated {
		body = body[:limit]
		w.Header().Set("X-Torhaus-Truncated", "true")
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Torhaus-Final-URL", resp.Request.URL.String())
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
	logJSON("fetched", "url", target, "final", resp.Request.URL.String(), "status", fmt.Sprint(resp.StatusCode),
		"bytes", fmt.Sprint(len(body)), "truncated", fmt.Sprint(truncated), "ms", fmt.Sprint(time.Since(start).Milliseconds()))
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
