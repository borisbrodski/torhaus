// torhaus-admin — the installation's own view of itself.
//
// It serves one small API and the static files of the admin UI, over TLS with
// a client certificate required: inside the installation nothing talks to
// anything anonymously. Humans reach it through the edge, which presents the
// "from outside" certificate on their behalf.
//
// It reads; it does not act. Everything here comes from files the other
// components already write — the hold state, the certificate directory, the
// images and VMs on disk. A read-only view is a safe thing to expose first,
// and it is what tells us whether the picture is the right picture before we
// give it buttons.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"torhaus/internal/mtls"
)

type node struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // human | door | hold | store | agent | vm | outside
	Label string `json:"label"`
	// Which band of the picture this belongs in, left to right. The kind says
	// what a thing is and decides its glyph; the zone says where it stands in
	// the installation and decides its column. They are not the same question:
	// the edge and the gateway are both doors, and they are at opposite ends.
	Zone   string            `json:"zone"`  // human | door | hold | store | agents | way-out | outside
	State  string            `json:"state"` // up | down | failed | halted | unknown | planned
	Detail string            `json:"detail,omitempty"`
	Facts  map[string]string `json:"facts,omitempty"`
}

type link struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	To       string `json:"to"`
	Label    string `json:"label,omitempty"`
	Kind     string `json:"kind"` // mtls | plain | internal | blocked
	Messages int    `json:"messages,omitempty"`
	Held     int    `json:"held,omitempty"`
}

type event struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"` // held | approved | rejected | stopped | passed
	Who    string    `json:"who"`
	Text   string    `json:"text"`
	Reason string    `json:"reason,omitempty"`
	Room   string    `json:"room,omitempty"`
	ID     string    `json:"id,omitempty"`
}

type snapshot struct {
	Installation string         `json:"installation"`
	TakenAt      time.Time      `json:"taken_at"`
	Nodes        []node         `json:"nodes"`
	Links        []link         `json:"links"`
	Events       []event        `json:"events"`
	Counts       map[string]int `json:"counts"`
}

var (
	home    = os.Getenv("HOME")
	dataDir = filepath.Join(home, ".local/share/torhaus")
	demoDir = filepath.Join(home, "torhaus-demo")
	hrnsDir = filepath.Join(home, "torhaus-harness")
	rschDir = filepath.Join(home, "torhaus-research")
)

func main() {
	listen := flag.String("listen", "127.0.0.1:18443", "address to listen on")
	base := flag.String("base-path", "/admin", "path this service is reached under")
	static := flag.String("static", "", "directory with the built UI")
	certFile := flag.String("tls-cert", "", "server certificate from the installation's CA")
	keyFile := flag.String("tls-key", "", "key for -tls-cert")
	caFile := flag.String("tls-ca", "", "the installation's CA")
	revoked := flag.String("tls-revoked", "", "file of revoked serial numbers")
	watchSock := flag.String("watch", "", "the watchman's control socket; with it the view shows health and can stop and start parts")
	flag.Parse()

	prefix := strings.TrimSuffix(*base, "/")
	mux := http.NewServeMux()
	mux.HandleFunc(prefix+"/api/watch", func(w http.ResponseWriter, r *http.Request) {
		code, body := watchCall(*watchSock, "GET", "/status")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		w.Write(body)
	})
	act := &actions{
		verify:    matrixLogin(filepath.Join(demoDir, "synapse", "run", "main.sock")),
		approvers: approversFrom(filepath.Join(demoDir, "state", "setup.json")),
		forward:   func(path string) (int, []byte) { return watchCall(*watchSock, "POST", path) },
	}
	mux.HandleFunc(prefix+"/api/act", act.handle)
	mux.HandleFunc(prefix+"/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, collect())
	})
	mux.HandleFunc(prefix+"/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "time": time.Now()})
	})
	if *static != "" {
		fs := http.FileServer(http.Dir(*static))
		mux.Handle(prefix+"/", http.StripPrefix(prefix+"/", spa(fs, *static)))
	}

	logEvent("admin_started", "listen", *listen, "base", prefix, "static", *static)

	if *caFile == "" {
		// Only for looking at it on a laptop while building it.
		logEvent("admin_insecure", "note", "no -tls-ca: serving plain HTTP, for development only")
		log.Fatal(http.ListenAndServe(*listen, mux))
	}
	cfg, err := mtls.Server(*certFile, *keyFile, *caFile, *revoked, func(cn string, serial *big.Int) {
		logEvent("admin_client", "cn", cn, "serial", serial.String())
	})
	if err != nil {
		log.Fatalf("admin: %v", err)
	}
	srv := &http.Server{Addr: *listen, Handler: mux, TLSConfig: cfg, ReadHeaderTimeout: 20 * time.Second}
	log.Fatal(srv.ListenAndServeTLS("", ""))
}

// spa serves index.html for paths the bundle owns, so a reload of a deep link
// does not 404.
func spa(fs http.Handler, dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

// ---- collecting the picture ---------------------------------------------------

func collect() snapshot {
	s := snapshot{
		Installation: filepath.Base(home),
		TakenAt:      time.Now(),
		Counts:       map[string]int{},
		// Empty, not nil. A nil slice marshals to `null`, and a page that is
		// handed `null` where it was promised a list stops rendering at the
		// first `.length` -- which is exactly what a fresh installation with
		// nothing held yet used to serve.
		Nodes:  []node{},
		Links:  []link{},
		Events: []event{},
	}

	units := systemdUnits()
	add := func(n node) { s.Nodes = append(s.Nodes, n) }

	add(node{ID: "human", Kind: "human", Zone: "human", Label: "Human", State: "up",
		Detail: "Element, through the door"})
	add(node{ID: "edge", Kind: "door", Zone: "door", Label: "Edge", State: unitState(units, "torhaus-edge.service"),
		Detail: "presents edge-from-outside"})

	// The Matrix side, if this installation has it.
	setup := readJSON(filepath.Join(demoDir, "state", "setup.json"))
	proxyState := readJSON(filepath.Join(demoDir, "state", "proxy.json"))
	if setup != nil {
		add(node{ID: "matrix-proxy", Kind: "hold", Zone: "hold", Label: "Matrix proxy",
			State:  unitState(units, "torhaus-demo-proxy.service"),
			Detail: "holds flagged messages", Facts: map[string]string{
				"server": str(setup["server_name"]),
			}})
		add(node{ID: "synapse", Kind: "store", Zone: "store", Label: "Synapse",
			State:  unitState(units, "torhaus-demo-synapse.service"),
			Detail: "no network device, unix socket only"})
		if agents, ok := setup["agents"].(map[string]any); ok {
			names := make([]string, 0, len(agents))
			for k := range agents {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				a, _ := agents[k].(map[string]any)
				add(node{ID: "agent-" + k, Kind: "agent", Zone: "agents", Label: "agent-" + k, State: unitState(units, "torhaus-demo-bot-"+k+".service"),
					Detail: str(a["user_id"])})
			}
		}
	}

	// The harness and the door it reaches a model through. Both exist only
	// once `torhaus harness install` has run, and the picture says so by
	// leaving them out rather than drawing them as stopped.
	harness := readJSON(filepath.Join(hrnsDir, "state", "harness.json"))
	harnessProxy := readJSON(filepath.Join(hrnsDir, "state", "proxy.json"))
	if harness != nil {
		add(node{ID: "harness-proxy", Kind: "hold", Zone: "hold", Label: "Harness proxy",
			State:  unitState(units, "torhaus-harness-proxy.service"),
			Detail: "the same hold, for the harness room"})
		add(node{ID: "gateway", Kind: "door", Zone: "way-out", Label: "Gateway",
			State:  unitState(units, "torhaus-gateway.service"),
			Detail: "one pinned model, the key stays here, every call logged",
			Facts: map[string]string{
				"model": str(harness["model"]),
			}})
		add(node{ID: "harness", Kind: "agent", Zone: "agents", Label: "Harness",
			State:  unitState(units, "torhaus-harness.service"),
			Detail: "Hermes in a sandbox with no network device",
			Facts: map[string]string{
				"account": str(harness["user_id"]),
				"sandbox": "podman, --network=none",
			}})
	}
	// The research sandbox is a second agent. It shares the hold proxy — so a
	// message one of them has held is hidden from the other — and it shares
	// nothing else. It is drawn only once it has been installed.
	research := readJSON(filepath.Join(rschDir, "state", "harness.json"))
	if research != nil {
		add(node{ID: "research", Kind: "agent", Zone: "agents", Label: "Research",
			State:  unitState(units, "torhaus-research.service"),
			Detail: "second sandbox: no network, no private data",
			Facts: map[string]string{
				"account": str(research["user_id"]),
				"sandbox": "podman, --network=none",
				"egress":  "none yet",
			}})
	}

	// The microVMs this installation has built.
	for _, vm := range dirsIn(filepath.Join(dataDir, "vms")) {
		add(node{ID: "vm-" + vm, Kind: "vm", Zone: "agents", Label: "VM " + vm, State: "down",
			Detail: "firecracker, no network device"})
	}
	for _, img := range filesIn(filepath.Join(dataDir, "images"), ".ext4") {
		s.Counts["images"]++
		_ = img
	}

	add(node{ID: "model", Kind: "outside", Zone: "outside", Label: "Model", State: "unknown",
		Detail: "reached by the gateway only"})

	// What the hold has done so far. Every hold proxy in the installation is
	// read, not just the demo one: a message the harness proxy stopped is
	// waiting for the same human and belongs in the same list.
	type ev struct {
		t time.Time
		e event
	}
	var evs []ev
	held, approved, rejected, stops := 0, 0, 0, 0
	heldIn := map[string]int{}
	// Agents a human has stopped. A stopped agent's process is still running
	// -- systemd says "up" -- but nothing it says is accepted any more, and a
	// picture that showed it green would hide the most serious decision there is.
	halted := map[string]bool{}
	countHolds := func(name string, st map[string]any) {
		if sm, ok := st["stopped"].(map[string]any); ok {
			for account, on := range sm {
				if b, _ := on.(bool); b {
					halted[account] = true
				}
			}
		}
		hm, ok := st["held"].(map[string]any)
		if !ok {
			return
		}
		for id, raw := range hm {
			m, _ := raw.(map[string]any)
			state := str(m["state"])
			switch state {
			case "held":
				held++
				heldIn[name]++
			case "approved":
				approved++
			case "rejected":
				rejected++
			case "stopped":
				stops++
			}
			at, _ := time.Parse(time.RFC3339, str(m["at"]))
			evs = append(evs, ev{at, event{
				At: at, Kind: state, Who: str(m["sender"]),
				Reason: str(m["reason"]), Room: str(m["room_id"]), ID: id,
				Text: str(m["rule"]),
			}})
		}
	}
	countHolds("matrix-proxy", proxyState)
	countHolds("harness-proxy", harnessProxy)
	sort.Slice(evs, func(i, j int) bool { return evs[i].t.After(evs[j].t) })
	for i, e := range evs {
		if i >= 50 {
			break
		}
		s.Events = append(s.Events, e.e)
	}
	s.Counts["held"] = held
	s.Counts["approved"] = approved
	s.Counts["rejected"] = rejected
	s.Counts["stopped"] = stops
	for i := range s.Nodes {
		if n := &s.Nodes[i]; n.State == "up" && halted[n.Facts["account"]] {
			n.State = "halted"
			n.Detail = "stopped by a human: it runs, and nothing it sends is accepted"
		}
	}
	s.Counts["certificates"] = len(dirsIn(filepath.Join(dataDir, "ca", "clients")))
	s.Counts["revoked"] = countLines(filepath.Join(dataDir, "ca", "revoked"))

	link1 := func(l link) { s.Links = append(s.Links, l) }
	link1(link{ID: "human-edge", From: "human", To: "edge", Kind: "plain", Label: "no certificate needed"})
	if setup != nil {
		link1(link{ID: "edge-matrix", From: "edge", To: "matrix-proxy", Kind: "mtls", Label: "edge-from-outside"})
		link1(link{ID: "matrix-synapse", From: "matrix-proxy", To: "synapse", Kind: "internal", Label: "unix socket"})
		if agents, ok := setup["agents"].(map[string]any); ok {
			for k := range agents {
				link1(link{ID: "agent-" + k + "-proxy", From: "agent-" + k, To: "matrix-proxy",
					Kind: "internal", Label: "filtered sync", Held: heldIn["matrix-proxy"]})
			}
		}
	}
	if harness != nil {
		link1(link{ID: "edge-harness-proxy", From: "edge", To: "harness-proxy", Kind: "mtls", Label: "edge-from-outside"})
		link1(link{ID: "harness-proxy-synapse", From: "harness-proxy", To: "synapse", Kind: "internal", Label: "unix socket"})
		link1(link{ID: "harness-proxy-link", From: "harness", To: "harness-proxy", Kind: "internal", Label: "two calls, one room", Held: heldIn["harness-proxy"]})
		link1(link{ID: "harness-gateway", From: "harness", To: "gateway", Kind: "internal", Label: "unix socket"})
		link1(link{ID: "gateway-model", From: "gateway", To: "model", Kind: "plain", Label: "the only way out"})
	}
	if research != nil && harness != nil {
		link1(link{ID: "research-proxy", From: "research", To: "harness-proxy", Kind: "internal", Label: "one shared room"})
		link1(link{ID: "research-gateway", From: "research", To: "gateway", Kind: "internal", Label: "unix socket, same pin"})
		link1(link{ID: "harness-research", From: "harness", To: "research", Kind: "internal", Label: "the room a human can read"})
	}
	for _, vm := range dirsIn(filepath.Join(dataDir, "vms")) {
		link1(link{ID: "vm-" + vm + "-model", From: "vm-" + vm, To: "model", Kind: "blocked",
			Label: "no network device yet"})
	}
	return s
}

func systemdUnits() map[string]string {
	out := map[string]string{}
	cmd := exec.Command("systemctl", "--user", "list-units", "torhaus-*", "--all", "--no-legend", "--plain", "--no-pager")
	b, err := cmd.Output()
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 4 {
			out[f[0]] = f[2] // active / inactive / failed
		}
	}
	return out
}

func unitState(units map[string]string, unit string) string {
	switch units[unit] {
	case "active":
		return "up"
	case "":
		return "unknown"
	case "failed":
		return "failed"
	default:
		return "down"
	}
}

// ---- small helpers ------------------------------------------------------------

func readJSON(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func dirsIn(path string) []string {
	var out []string
	entries, err := os.ReadDir(path)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func filesIn(path, suffix string) []string {
	var out []string
	entries, err := os.ReadDir(path)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
			out = append(out, e.Name())
		}
	}
	return out
}

func countLines(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
}

func logEvent(event string, kv ...string) {
	var b strings.Builder
	fmt.Fprintf(&b, `{"event":%q,"time":%q`, event, time.Now().Format(time.RFC3339))
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, `,%q:%q`, kv[i], kv[i+1])
	}
	b.WriteString("}")
	fmt.Println(b.String())
}
