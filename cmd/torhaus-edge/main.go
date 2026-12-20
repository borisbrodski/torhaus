// torhaus-edge — the one door into an installation.
//
// Inside an installation every HTTPS listener demands a client certificate
// from the installation's CA. That is right for the inside and useless for the
// outside: a phone cannot be given a key, and the humans we want to let in
// have browsers, not key stores.
//
// So the CA secures the inside, and this proxy is the border. It accepts
// outside traffic over plain HTTP or HTTPS -- and over neither does it ask the
// caller for a certificate -- then speaks to the internal services with a
// client certificate whose name says exactly what the traffic is:
//
//	CN=edge-from-outside
//
// An internal service therefore never has to guess. Traffic that arrives with
// an internal certificate came from a Torhaus component; traffic carrying this
// one came from the world, whatever it claims about itself.
//
// Two rules make that claim worth something:
//
//  1. every header a caller could use to pretend otherwise is stripped here,
//     before anything internal sees the request;
//  2. only configured routes are forwarded — this is a door, not an open proxy.
//
// HTTPS on the outside is about the wire, not about identity: it keeps a
// password, an access token and a room's traffic off the local network. The
// inside still learns nothing about the caller beyond "outside".
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type route struct {
	prefix string
	target *url.URL
	proxy  *httputil.ReverseProxy
}

type routeList []route

func (r *routeList) String() string { return fmt.Sprint(*r) }

// -route /_matrix=https://127.0.0.1:18448
func (r *routeList) Set(v string) error {
	prefix, target, ok := strings.Cut(v, "=")
	if !ok || prefix == "" || target == "" {
		return errors.New(`a route looks like /prefix=https://host:port`)
	}
	u, err := url.Parse(target)
	if err != nil {
		return err
	}
	if u.Scheme != "https" {
		return errors.New("the inside is reached over https only: " + target)
	}
	*r = append(*r, route{prefix: prefix, target: u})
	return nil
}

// Headers an outside caller must never be able to set: they are how internal
// components describe each other.
var stripped = []string{
	"X-Torhaus-Origin",
	"X-Torhaus-Client",
	"X-Torhaus-Agent",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Real-Ip",
}

var requests atomic.Uint64

func main() {
	var routes routeList
	listen := flag.String("listen", "", "plain HTTP address for outside traffic, e.g. 0.0.0.0:18000")
	listenTLS := flag.String("listen-tls", "", "HTTPS address for outside traffic, e.g. 0.0.0.0:18443 (needs -tls-cert/-tls-key)")
	caFile := flag.String("ca", "", "the installation's CA; internal services are verified against it")
	certFile := flag.String("client-cert", "", "the 'from outside' client certificate this proxy presents")
	keyFile := flag.String("client-key", "", "key for -client-cert")
	tlsCert := flag.String("tls-cert", "", "server certificate for -listen-tls")
	tlsKey := flag.String("tls-key", "", "key for -tls-cert")
	flag.Var(&routes, "route", "/prefix=https://host:port (repeatable)")
	element := flag.String("element", "", "directory of a Matrix web client to serve at /element/ (test installations)")
	flag.Parse()

	if (*listen == "" && *listenTLS == "") || *caFile == "" || *certFile == "" || *keyFile == "" || len(routes) == 0 {
		fmt.Fprintln(os.Stderr, "usage: torhaus-edge [-listen ADDR] [-listen-tls ADDR -tls-cert c.pem -tls-key k.pem]")
		fmt.Fprintln(os.Stderr, "                   -ca ca.crt -client-cert c.pem -client-key k.pem -route /prefix=https://host:port")
		os.Exit(2)
	}
	if (*listenTLS == "") != (*tlsCert == "") || (*tlsCert == "") != (*tlsKey == "") {
		fmt.Fprintln(os.Stderr, "-listen-tls, -tls-cert and -tls-key belong together")
		os.Exit(2)
	}

	clientCert, err := tls.LoadX509KeyPair(*certFile, *keyFile)
	if err != nil {
		log.Fatalf("edge: client certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(clientCert.Certificate[0])
	if err != nil {
		log.Fatalf("edge: client certificate: %v", err)
	}
	caPEM, err := os.ReadFile(*caFile)
	if err != nil {
		log.Fatalf("edge: CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		log.Fatalf("edge: CA: nothing usable in %s", *caFile)
	}

	// One transport for everything inside: our certificate going out, their
	// certificate checked against our CA coming back. An internal service that
	// cannot show a certificate from this CA is simply not reachable from here.
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:      pool,
			Certificates: []tls.Certificate{clientCert},
			MinVersion:   tls.VersionTLS12,
		},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}

	for i := range routes {
		r := &routes[i]
		target := r.target
		r.proxy = &httputil.ReverseProxy{
			Transport: transport,
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL.Scheme = target.Scheme
				pr.Out.URL.Host = target.Host
				pr.Out.Host = target.Host
				for _, h := range stripped {
					pr.Out.Header.Del(h)
				}
				// What the inside is told, and the only thing it should believe
				// about the caller: this came through the door.
				pr.Out.Header.Set("X-Torhaus-Origin", "outside")
				pr.Out.Header.Set("X-Forwarded-For", clientIP(pr.In))
				pr.Out.Header.Set("X-Forwarded-Proto", "https")
			},
			ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
				logJSON("edge_upstream_failed", "path", req.URL.Path, "error", err.Error())
				http.Error(w, "the service behind the door did not answer", http.StatusBadGateway)
			},
			FlushInterval: -1,
		}
	}

	var web http.Handler
	if *element != "" {
		web = webClient("/element", *element)
	}
	mux := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := requests.Add(1)
		if web != nil && (req.URL.Path == "/element" || strings.HasPrefix(req.URL.Path, "/element/")) {
			web.ServeHTTP(w, req)
			return
		}
		for _, r := range routes {
			if strings.HasPrefix(req.URL.Path, r.prefix) {
				start := time.Now()
				r.proxy.ServeHTTP(w, req)
				logJSON("edge_request", "n", fmt.Sprint(n), "from", clientIP(req),
					"method", req.Method, "path", req.URL.Path,
					"to", r.target.Host, "ms", fmt.Sprint(time.Since(start).Milliseconds()))
				return
			}
		}
		logJSON("edge_refused", "from", clientIP(req), "method", req.Method, "path", req.URL.Path,
			"reason", "no route; this is a door, not a proxy")
		http.Error(w, "not a route this door serves", http.StatusNotFound)
	})

	var names []string
	for _, r := range routes {
		names = append(names, r.prefix+" -> "+r.target.Host)
	}
	if web != nil {
		names = append(names, "/element -> files in "+*element)
	}
	logJSON("edge_started", "http", *listen, "https", *listenTLS,
		"presenting", leaf.Subject.CommonName,
		"until", leaf.NotAfter.Format(time.RFC3339),
		"asks_outside_for_a_certificate", "no",
		"routes", strings.Join(names, ", "))

	// The outside may arrive over either scheme, and over neither does the door
	// ask the caller for a certificate. It cannot: the people we want to let in
	// have phones and browsers, not key stores. HTTPS here protects the
	// password and the access token on the way in; it says nothing about who
	// the caller is, which is why the door tells the inside only one thing
	// about them ("outside") and the inside believes nothing else.
	fail := make(chan error, 2)
	serve := func(addr string, serveTLS bool) {
		srv := &http.Server{
			Addr:              addr,
			Handler:           mux,
			ReadHeaderTimeout: 20 * time.Second,
		}
		if serveTLS {
			srv.TLSConfig = &tls.Config{
				MinVersion: tls.VersionTLS12,
				// Said out loud so nobody "fixes" it later by copying the
				// inside's config: outside callers show no certificate.
				ClientAuth: tls.NoClientCert,
			}
			fail <- srv.ListenAndServeTLS(*tlsCert, *tlsKey)
			return
		}
		fail <- srv.ListenAndServe()
	}
	if *listen != "" {
		go serve(*listen, false)
	}
	if *listenTLS != "" {
		go serve(*listenTLS, true)
	}
	log.Fatal(<-fail)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func logJSON(event string, kv ...string) {
	var b strings.Builder
	fmt.Fprintf(&b, `{"event":%q,"time":%q`, event, time.Now().Format(time.RFC3339))
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, `,%q:%q`, kv[i], kv[i+1])
	}
	b.WriteString("}")
	fmt.Println(b.String())
}
