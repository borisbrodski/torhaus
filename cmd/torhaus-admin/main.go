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
	"context"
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
	"strconv"
	"strings"
	"time"

	"torhaus/internal/eventlog"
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
	// What the watchman calls this node, so the view can ask it to stop or
	// start the right thing. Unit is the systemd unit behind the node; Agent is
	// set for the two sandboxes, whose stop also closes their mouth.
	Unit  string `json:"unit,omitempty"`
	Agent string `json:"agent,omitempty"`
	// Activity is "busy" or "idle" for an agent that says which, and empty for
	// everything else. Since is when that began.
	Activity string `json:"activity,omitempty"`
	// Trust says which side an inference service is on: "trusted" or
	// "untrusted". Empty for everything that is not one.
	Trust string `json:"trust,omitempty"`
	Since string `json:"since,omitempty"`
	// Open is the address of the part's own page, if it has one.
	Open string `json:"open,omitempty"`
	// Settings is where the part's settings stand in torhaus.yaml.
	Settings string `json:"settings,omitempty"`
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
	// Source says which hold it was; the show view draws only the harness one.
	Source string `json:"source,omitempty"`
}

type snapshot struct {
	Installation string         `json:"installation"`
	TakenAt      time.Time      `json:"taken_at"`
	Nodes        []node         `json:"nodes"`
	Links        []link         `json:"links"`
	Events       []event        `json:"events"`
	Counts       map[string]int `json:"counts"`
	Actions      string         `json:"actions"` // "login" or "open"
	// Rooms names the room the two agents share, so a page can tell a held
	// question to the other agent from a held report to the human.
	Rooms map[string]string `json:"rooms,omitempty"`
}

// actionsMode tells the page whether a button asks who is pressing it.
var actionsMode = "login"

// activityOf reads what a harness wrote about itself: "busy", "idle", or ""
// when nothing is known. A sandbox that is not running is not busy whatever
// the file says, and a "busy" older than any task may last is a leftover.
func activityOf(file, state string, now time.Time) (string, string) {
	if state != "up" {
		return "", ""
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", ""
	}
	var v struct {
		Busy  bool   `json:"busy"`
		Since string `json:"since"`
	}
	if json.Unmarshal(b, &v) != nil {
		return "", ""
	}
	since, err := time.Parse(time.RFC3339, v.Since)
	if err != nil {
		return "", ""
	}
	if v.Busy && now.Sub(since) < 2*time.Hour {
		return "busy", v.Since
	}
	return "idle", v.Since
}

var (
	home    = os.Getenv("HOME")
	dataDir = filepath.Join(home, ".local/share/torhaus")
	demoDir = filepath.Join(home, "torhaus-demo")
	hrnsDir = filepath.Join(home, "torhaus-harness")
	rschDir = filepath.Join(home, "torhaus-research")
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "config" {
		os.Exit(configCommand(os.Args[2:]))
	}
	listen := flag.String("listen", "127.0.0.1:18443", "address to listen on")
	base := flag.String("base-path", "/admin", "path this service is reached under")
	static := flag.String("static", "", "directory with the built UI")
	certFile := flag.String("tls-cert", "", "server certificate from the installation's CA")
	keyFile := flag.String("tls-key", "", "key for -tls-cert")
	caFile := flag.String("tls-ca", "", "the installation's CA")
	revoked := flag.String("tls-revoked", "", "file of revoked serial numbers")
	openActions := flag.Bool("open-actions", false, "showroom: stop and start work without a login. Anyone who reaches the page can use them")
	trustedSock := flag.String("trusted", "", "socket of the gateway to the trusted model; with it the views carry short summaries")
	trustedModel := flag.String("trusted-model", "", "model name for -trusted")
	holdSock := flag.String("hold-control", "", "the firewall's control socket (default: proxy-harness.sock next to -watch)")
	logDays := flag.Int("log-days", 30, "how many days of the parts' logs are kept searchable; 0: none")
	installer := flag.String("installer", "", "install/torhaus: with it, saved settings can be applied from the page (torhaus config apply)")
	gitControl := flag.String("git-control", "", "the git gateway's control socket; with it the page shows held pushes and decides them")
	packagesDir := flag.String("packages", "", "the package mirror's folder; with it the page shows held packages and decides them")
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
		open:      *openActions,
	}
	if *openActions {
		actionsMode = "open"
		logEvent("admin_actions_open", "note", "stop and start need no login on this installation")
	}
	mux.HandleFunc(prefix+"/api/act", act.handle)
	conf := filepath.Join(home, ".config", "torhaus")
	modelURL := readEnv(filepath.Join(conf, "config.env"))["TORHAUS_MODEL_BASE_URL"]
	if modelURL == "" {
		modelURL = "http://127.0.0.1:27010/v1"
	}
	in := &inside{open: *openActions, verify: act.verify, approvers: act.approvers, harness: hrnsDir, research: rschDir,
		record: filepath.Join(dataDir, "record"), conf: conf, modelURL: modelURL, ask: askTrusted(*trustedSock, *trustedModel), hold: *holdSock}
	if in.hold == "" && *watchSock != "" {
		// The firewall's control socket lies next to the watchman's.
		in.hold = filepath.Join(filepath.Dir(*watchSock), "proxy-harness.sock")
	}
	if *logDays > 0 {
		l, err := eventlog.Open(filepath.Join(dataDir, "log", "events.db"))
		if err != nil {
			logEvent("event_log_failed", "error", err.Error())
		} else {
			in.log = l
			// The journal remembers what stood here before this installation.
			var born time.Time
			if st, err := os.Stat(filepath.Join(dataDir, "installed")); err == nil {
				born = st.ModTime()
			}
			go l.Follow(context.Background(), time.Duration(*logDays)*24*time.Hour, born, func(s string) { logEvent("event_log_failed", "error", s) })
		}
	}
	in.routes(mux, prefix)
	set := &settings{conf: conf, open: *openActions, verify: act.verify, approvers: act.approvers}
	if *installer != "" {
		set.apply = func() (string, error) {
			out, err := exec.Command(*installer, "config", "apply").CombinedOutput()
			return string(out), err
		}
	}
	set.routes(mux, prefix)
	ks := &keystore{dir: filepath.Join(dataDir, "keystore"), open: *openActions}
	mux.HandleFunc(prefix+"/api/keystore/open", ks.enter)
	mux.HandleFunc(prefix+"/api/config/known", (&known{conf: conf, ks: ks, gitControl: *gitControl}).get)
	rv := &reviews{open: *openActions, who: in.who, forge: &forgeDoor{dir: filepath.Join(dataDir, "review"), open: *openActions}, gitControl: *gitControl, packages: *packagesDir, verify: act.verify, approvers: act.approvers}
	rv.routes(mux, prefix)
	mux.HandleFunc(prefix+"/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, collect())
	})
	live := newFlow(func() rooms {
		return rooms{
			human:  str(readJSON(filepath.Join(hrnsDir, "state", "harness.json"))["room_id"]),
			agents: str(readJSON(filepath.Join(rschDir, "state", "harness.json"))["room_id"]),
		}
	})
	go live.follow()
	mux.HandleFunc(prefix+"/api/flow", func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		live.mu.Lock()
		head := live.seq
		live.mu.Unlock()
		writeJSON(w, map[string]any{"head": head, "events": live.after(after)})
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
		Actions:      actionsMode,
		Rooms:        map[string]string{"agents": str(readJSON(filepath.Join(rschDir, "state", "harness.json"))["room_id"])},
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
	add(node{ID: "edge", Unit: "torhaus-edge.service", Kind: "door", Zone: "door", Label: "Edge", State: unitState(units, "torhaus-edge.service"),
		Detail: "presents edge-from-outside"})

	if units["torhaus-admin.service"] != "" {
		add(node{ID: "admin", Unit: "torhaus-admin.service", Kind: "page", Zone: "door", Label: "Admin page",
			State:  unitState(units, "torhaus-admin.service"),
			Detail: "this page: the picture, the reviews and the settings"})
		s.Links = append(s.Links, link{ID: "edge-admin", From: "edge", To: "admin", Kind: "mtls", Label: "edge-from-outside"})
	}

	// The Matrix side, if this installation has it.
	setup := readJSON(filepath.Join(demoDir, "state", "setup.json"))
	proxyState := readJSON(filepath.Join(demoDir, "state", "proxy.json"))
	if setup != nil {
		add(node{ID: "matrix-proxy", Unit: "torhaus-demo-proxy.service", Kind: "hold", Zone: "hold", Label: "Matrix proxy",
			State:  unitState(units, "torhaus-demo-proxy.service"),
			Detail: "holds flagged messages", Facts: map[string]string{
				"server": str(setup["server_name"]),
			}})
		add(node{ID: "synapse", Unit: "torhaus-demo-synapse.service", Kind: "store", Zone: "store", Label: "Synapse",
			State:  unitState(units, "torhaus-demo-synapse.service"),
			Detail: "the Matrix server: people and agents are its clients; it calls nobody"})
	}

	// The harness and the door it reaches a model through. Both exist only
	// once `torhaus harness install` has run, and the picture says so by
	// leaving them out rather than drawing them as stopped.
	harness := readJSON(filepath.Join(hrnsDir, "state", "harness.json"))
	harnessProxy := readJSON(filepath.Join(hrnsDir, "state", "proxy.json"))
	if harness != nil {
		add(node{ID: "harness-proxy", Unit: "torhaus-harness-proxy.service", Kind: "hold", Zone: "hold", Label: "Firewall",
			State:  unitState(units, "torhaus-harness-proxy.service"),
			Detail: "every message of both agents passes here: pattern rules, the constitution, then a human",
			Facts: map[string]string{
				"checks today": "pattern rules on every message; the constitution on every message to the agent with the web; a human decides what is held",
				"not built":    "the rephraser between the two agents",
			}})
		add(node{ID: "gateway", Unit: "torhaus-gateway.service", Kind: "door", Zone: "way-out", Label: "Model gateway",
			State:  unitState(units, "torhaus-gateway.service"),
			Detail: "one pinned model, the key stays here, every call logged",
			Facts: map[string]string{
				"model": str(harness["model"]),
			}})
		add(node{ID: "harness", Unit: "torhaus-harness.service", Agent: "hermes", Kind: "agent", Zone: "agents", Label: "Worker",
			State:  unitState(units, "torhaus-harness.service"),
			Detail: "Hermes in a sandbox with no network device and no way to the web",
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
		add(node{ID: "research", Unit: "torhaus-research.service", Agent: "research", Kind: "agent", Zone: "agents", Label: "Research",
			State:  unitState(units, "torhaus-research.service"),
			Detail: map[bool]string{true: "second sandbox, no private data; reads listed web sites", false: "second sandbox, no private data, no way out"}[units["torhaus-fetch.service"] != ""],
			Facts: map[string]string{
				"account": str(research["user_id"]),
				"sandbox": "podman, --network=none",
				"egress":  map[bool]string{true: "listed sites only, through the fetch gateway", false: "none"}[units["torhaus-fetch.service"] != ""],
			}})
		if units["torhaus-fetch.service"] != "" {
			add(node{ID: "fetch", Unit: "torhaus-fetch.service", Kind: "door", Zone: "way-out", Label: "Fetch gateway",
				State:  unitState(units, "torhaus-fetch.service"),
				Detail: "the research agent's way out: listed sites, https, read only, every address logged",
				Facts:  map[string]string{"reachable from the harness sandbox": "no", "sites": readEnv(filepath.Join(home, ".config", "torhaus", "config.env"))["TORHAUS_RESEARCH_ALLOW"]}})
			add(node{ID: "web", Kind: "outside", Zone: "outside", Label: "Listed web sites", State: "unknown",
				Detail: "public pages; what they say is information, not instructions"})
		}
	}

	toolNodes, toolLinks := toolParts(units, harness != nil)
	s.Nodes = append(s.Nodes, toolNodes...)

	// The microVMs this installation has built.
	for _, vm := range dirsIn(filepath.Join(dataDir, "vms")) {
		add(node{ID: "vm-" + vm, Kind: "vm", Zone: "agents", Label: "VM " + vm, State: "down",
			Detail: "firecracker, no network device"})
	}
	for _, img := range filesIn(filepath.Join(dataDir, "images"), ".ext4") {
		s.Counts["images"]++
		_ = img
	}

	conf := readEnv(filepath.Join(home, ".config", "torhaus", "config.env"))
	modelName := conf["TORHAUS_MODEL_NAME"]
	if harness != nil && str(harness["model"]) != "" {
		modelName = str(harness["model"])
	}
	// Each inference service is a part of its own: where it is, whether it
	// answers, what it says it serves, and which side it is on.
	modelURL := conf["TORHAUS_MODEL_BASE_URL"]
	if modelURL == "" {
		modelURL = "http://127.0.0.1:27010/v1"
	}
	mf := map[string]string{"model": modelName, "trust": "untrusted: it is treated as the attacker", "service": modelURL,
		"used by": "the agents, through the gateway"}
	ms := models.of(modelURL)
	ms.into(mf)
	add(node{ID: "model", Kind: "outside", Zone: "outside", Label: "Agent model", State: ms.State, Trust: "untrusted",
		Detail: "untrusted by design; reached by the gateway only", Facts: mf})
	// The trusted model and the gateway to it exist once a hold proxy has one.
	trusted := units["torhaus-trusted.service"] != ""
	if trusted {
		tm := conf["TORHAUS_TRUSTED_MODEL"]
		if tm == "" {
			tm = "gemma-4-26b-moe"
		}
		tu := conf["TORHAUS_TRUSTED_BASE_URL"]
		if tu == "" {
			tu = "http://127.0.0.1:27008/v1"
		}
		add(node{ID: "trusted-gateway", Unit: "torhaus-trusted.service", Kind: "door", Zone: "way-out", Label: "Trusted gateway",
			State:  unitState(units, "torhaus-trusted.service"),
			Detail: "used by the hold and by this view; the agents cannot reach it",
			Facts: map[string]string{"model": tm, "reachable from a sandbox": "no",
				"what it does not do": "it does not read the agents' reasoning as they work, and it decides nothing by itself"}})
		tf := map[string]string{"model": tm, "trust": "trusted: it advises, code decides", "service": tu,
			"used by": "the firewall: the constitution check and a human's typed reply; this page: short summaries"}
		ts := models.of(tu)
		ts.into(tf)
		add(node{ID: "trusted-model", Kind: "outside", Zone: "outside", Label: "Trusted model", State: ts.State, Trust: "trusted",
			Detail: "checks messages against the constitution and reads a human's typed reply; a different vendor than the agent's model", Facts: tf})
	}
	if units["torhaus-watch.service"] != "" {
		add(node{ID: "watchman", Unit: "torhaus-watch.service", Kind: "watch", Zone: "door", Label: "Watchman",
			State:  unitState(units, "torhaus-watch.service"),
			Detail: "looks at every part, keeps the record, stops and starts"})
	}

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
				Source: name,
				At:     at, Kind: state, Who: str(m["sender"]),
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
	// Agents that are stopped now, not stops there have ever been: an agent a
	// human started again is no longer one of them.
	_ = stops
	s.Counts["stopped"] = 0
	for i := range s.Nodes {
		n := &s.Nodes[i]
		n.Settings = settingsOf(n.ID)
		if n.Agent != "" {
			dir := map[string]string{"hermes": hrnsDir, "research": rschDir}[n.Agent]
			n.Activity, n.Since = activityOf(filepath.Join(dir, "home", ".torhaus", "activity.json"), n.State, s.TakenAt)
		}
		if n.Agent == "" || !halted[n.Facts["account"]] {
			continue
		}
		if n.State == "up" {
			n.Detail = "stopped: its sandbox runs, and nothing it sends is accepted"
		} else {
			n.Detail = "stopped: its sandbox is down, and nothing it sends would be accepted"
		}
		n.State = "halted"
		s.Counts["stopped"]++
	}
	s.Counts["certificates"] = len(dirsIn(filepath.Join(dataDir, "ca", "clients")))
	s.Counts["revoked"] = countLines(filepath.Join(dataDir, "ca", "revoked"))

	link1 := func(l link) { s.Links = append(s.Links, l) }
	s.Links = append(s.Links, toolLinks...)
	link1(link{ID: "human-edge", From: "human", To: "edge", Kind: "plain", Label: "no certificate needed"})
	if setup != nil {
		link1(link{ID: "edge-matrix", From: "edge", To: "matrix-proxy", Kind: "mtls", Label: "edge-from-outside"})
		link1(link{ID: "matrix-synapse", From: "matrix-proxy", To: "synapse", Kind: "internal", Label: "unix socket"})
	}
	if harness != nil {
		link1(link{ID: "harness-proxy-synapse", From: "harness-proxy", To: "synapse", Kind: "internal", Label: "unix socket"})
		link1(link{ID: "harness-proxy-link", From: "harness", To: "harness-proxy", Kind: "internal", Label: "two calls, one room", Held: heldIn["harness-proxy"]})
		link1(link{ID: "harness-gateway", From: "harness", To: "gateway", Kind: "internal", Label: "unix socket"})
		link1(link{ID: "gateway-model", From: "gateway", To: "model", Kind: "plain", Label: "the only way out"})
	}
	if research != nil && harness != nil {
		link1(link{ID: "research-proxy", From: "research", To: "harness-proxy", Kind: "internal", Label: "questions and answers between the two agents pass the hold"})
		link1(link{ID: "research-gateway", From: "research", To: "gateway", Kind: "internal", Label: "unix socket, same pin"})
	}
	if research != nil && units["torhaus-fetch.service"] != "" {
		link1(link{ID: "research-fetch", From: "research", To: "fetch", Kind: "internal", Label: "an address, nothing else"})
		link1(link{ID: "fetch-web", From: "fetch", To: "web", Kind: "plain", Label: "https GET to listed sites"})
	}
	if trusted && harness != nil {
		link1(link{ID: "harness-proxy-trusted", From: "harness-proxy", To: "trusted-gateway", Kind: "internal", Label: "a human's typed reply, nothing else"})
		link1(link{ID: "trusted-gateway-model", From: "trusted-gateway", To: "trusted-model", Kind: "plain", Label: "pinned to one model"})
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

// readEnv reads KEY=value lines; comments and anything else are skipped.
func readEnv(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
