// torhaus-watch is the watchman: one small service, started at boot, that
// looks at every other part of an installation, keeps a record, tells people,
// and is the one place that stops and starts things.
//
// systemd still starts the parts, orders them and restarts one that crashed.
// The watchman adds what systemd does not know or does not say: whether the
// door answers, whether the disk is filling, that a part was given up on --
// and it says so where a human looks: the admin view and a Matrix room.
//
// There is no model in it.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type event struct {
	At    time.Time `json:"at"`
	Level string    `json:"level"` // info | warn | alarm | ok
	What  string    `json:"what"`
	Text  string    `json:"text"`
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

type service struct {
	dir          string
	self         string
	agents       map[string]string // name -> unit
	proxyControl string
	checks       map[string]string // name -> URL, or unix:/path
	hc           *http.Client
	matrix       *http.Client
	setupFile    string
	limits       limits

	mu     sync.Mutex
	w      *watch
	room   string
	units  []unitObs
	res    resources
	checkS map[string]string
	events []event
}

func main() {
	dir := flag.String("dir", "", "where the watchman keeps its record and its control socket; no sandbox may have it mounted")
	every := flag.Duration("every", 15*time.Second, "how often it looks")
	ca := flag.String("ca", "", "the installation's CA, for checks over HTTPS")
	proxyControl := flag.String("proxy-control", "", "control socket of the hold proxy, to stop and start agents")
	matrixSock := flag.String("matrix-socket", "", "homeserver socket, for the admin room")
	setup := flag.String("setup", "", "setup.json holding the Torhaus account and the humans to invite")
	var agents, checks multi
	memFree := flag.Float64("memory-free", 2, "report when less than this percent of the memory is available; half of it is an alarm")
	diskFree := flag.Float64("disk-free", 10, "report when less than this percent of the disk is free; half of it is an alarm")
	flag.Var(&agents, "agent", "name=unit, e.g. hermes=torhaus-harness.service; repeatable")
	flag.Var(&checks, "check", "name=URL or name=unix:/path/to.sock (asks /_matrix/client/versions); repeatable")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "usage: torhaus-watch -dir DIR [-agent name=unit]... [-check name=url]...")
		os.Exit(2)
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	s := &service{dir: *dir, self: "torhaus-watch.service", agents: map[string]string{}, checks: map[string]string{},
		proxyControl: *proxyControl, setupFile: *setup, w: newWatch(), limits: limits{disk: *diskFree, mem: *memFree}, checkS: map[string]string{}}
	for _, a := range agents {
		if k, v, ok := strings.Cut(a, "="); ok {
			s.agents[k] = v
		}
	}
	for _, c := range checks {
		if k, v, ok := strings.Cut(c, "="); ok {
			s.checks[k] = v
		}
	}
	tcfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if *ca != "" {
		pem, err := os.ReadFile(*ca)
		if err != nil {
			log.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(pem)
		tcfg.RootCAs = pool
	}
	s.hc = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: tcfg}}
	if *matrixSock != "" {
		s.matrix = unixHTTP(*matrixSock, 20*time.Second)
	}
	var saved struct {
		Want map[string]string `json:"want"`
		Room string            `json:"admin_room"`
	}
	if b, err := os.ReadFile(filepath.Join(*dir, "watch.json")); err == nil && json.Unmarshal(b, &saved) == nil {
		if saved.Want != nil {
			s.w.Want = saved.Want
		}
		s.room = saved.Room
	}

	sock := filepath.Join(*dir, "control.sock")
	_ = os.Remove(sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Chmod(sock, 0o600)
	go func() { log.Fatal(http.Serve(l, http.HandlerFunc(s.control))) }()

	s.note("info", "watchman", "The watchman started.")
	for {
		s.round(time.Now())
		time.Sleep(*every)
	}
}

// ---- looking ---------------------------------------------------------------

func (s *service) round(now time.Time) {
	units := listUnits(s.self)
	res := readResources(s.dir)
	checks := map[string]string{}
	for name, target := range s.checks {
		checks[name] = s.probe(target)
	}

	s.mu.Lock()
	s.units, s.res, s.checkS = units, res, checks
	acts := s.w.decide(units, now)
	var news []event
	for _, u := range units {
		level := "ok"
		if (u.Active == "failed" || u.Active == "inactive") && s.w.Want[u.Name] != "stopped" {
			level = "warn"
		}
		if s.w.changed("unit:"+u.Name, level) && level == "ok" {
			news = append(news, event{now, "ok", u.Name, u.Name + " runs again."})
		}
	}
	seen := map[string]bool{}
	for _, f := range s.limits.judge(res) {
		seen[f.What] = true
		if s.w.settled(f.What, f.Level, now) {
			news = append(news, event{now, f.Level, f.What, strings.ToUpper(f.Text[:1]) + f.Text[1:] + "."})
		}
	}
	for _, what := range []string{"disk", "memory", "cpu"} {
		if !seen[what] && s.w.settled(what, "ok", now) {
			news = append(news, event{now, "ok", what, "The " + what + " is fine again."})
		}
	}
	for name, st := range checks {
		level := "ok"
		if st != "ok" {
			level = "alarm"
		}
		if s.w.changed("check:"+name, level) {
			if level == "ok" {
				news = append(news, event{now, "ok", name, "The " + name + " answers again."})
			} else {
				news = append(news, event{now, "alarm", name, "The " + name + " does not answer: " + st})
			}
		}
	}
	s.mu.Unlock()

	for _, a := range acts {
		switch a.Kind {
		case "start":
			err := systemctl("start", a.Unit)
			news = append(news, event{now, "warn", a.Unit, a.Unit + " was not running and was started." + errNote(err)})
		case "stop":
			err := systemctl("stop", a.Unit)
			news = append(news, event{now, "info", a.Unit, a.Unit + " is set to stay stopped and was stopped." + errNote(err)})
		case "giveup":
			news = append(news, event{now, "alarm", a.Unit, fmt.Sprintf("%s keeps failing: %d starts within %s did not help. It stays down until a human starts it.", a.Unit, loopStarts, loopWindow)})
		}
	}
	for _, e := range news {
		s.record(e)
	}
}

func listUnits(self string) []unitObs {
	out, err := exec.Command("systemctl", "--user", "list-unit-files", "torhaus-*.service", "--no-legend", "--plain").Output()
	if err != nil {
		return nil
	}
	var units []unitObs
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == self {
			continue
		}
		u := unitObs{Name: f[0], Active: "inactive"}
		show, err := exec.Command("systemctl", "--user", "show", f[0], "-p", "ActiveState", "-p", "SubState").Output()
		if err == nil {
			for _, kv := range strings.Split(string(show), "\n") {
				if v, ok := strings.CutPrefix(kv, "ActiveState="); ok {
					u.Active = v
				}
				if v, ok := strings.CutPrefix(kv, "SubState="); ok {
					u.Sub = v
				}
			}
		}
		units = append(units, u)
	}
	sort.Slice(units, func(i, j int) bool { return units[i].Name < units[j].Name })
	return units
}

func systemctl(verb, unit string) error {
	out, err := exec.Command("systemctl", "--user", verb, unit).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func errNote(err error) string {
	if err == nil {
		return ""
	}
	return " That did not work: " + err.Error()
}

func readResources(dir string) resources {
	r := resources{CPUs: runtime.NumCPU()}
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) == nil && fs.Blocks > 0 {
		r.DiskFreePct = 100 * float64(fs.Bavail) / float64(fs.Blocks)
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, avail float64
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			v, _ := strconv.ParseFloat(f[1], 64)
			switch f[0] {
			case "MemTotal:":
				total = v
			case "MemAvailable:":
				avail = v
			}
		}
		if total > 0 {
			r.MemAvailPct = 100 * avail / total
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			r.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	return r
}

func (s *service) probe(target string) string {
	hc, u := s.hc, target
	if sock, ok := strings.CutPrefix(target, "unix:"); ok {
		hc, u = unixHTTP(sock, 8*time.Second), "http://unix/_matrix/client/versions"
	}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err.Error()
	}
	req.Header.Set("X-Forwarded-For", "127.0.0.1") // the homeserver's socket listener wants an origin
	resp, err := hc.Do(req)
	if err != nil {
		return err.Error()
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return resp.Status
	}
	return "ok"
}

// ---- telling ---------------------------------------------------------------

func (s *service) note(level, what, text string) { s.record(event{time.Now(), level, what, text}) }

func (s *service) record(e event) {
	line, _ := json.Marshal(e)
	fmt.Println(string(line))
	s.mu.Lock()
	s.events = append(s.events, e)
	if len(s.events) > 200 {
		s.events = s.events[len(s.events)-200:]
	}
	s.mu.Unlock()
	if f, err := os.OpenFile(filepath.Join(s.dir, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Write(append(line, '\n'))
		f.Close()
	}
	if e.Level != "info" || e.What != "watchman" {
		go s.tellRoom(e)
	}
}

func (s *service) save() { // the caller holds s.mu
	b, _ := json.MarshalIndent(map[string]any{"want": s.w.Want, "admin_room": s.room}, "", "  ")
	_ = os.WriteFile(filepath.Join(s.dir, "watch.json"), b, 0o600)
}

var errNotOurs = errors.New("the homeserver does not let us into this room")

// tellRoom posts into a Matrix room for the installation's humans. Agents are
// not members and are never invited. When Matrix is down this fails quietly:
// the record and the admin view still have the event.
func (s *service) tellRoom(e event) {
	if s.matrix == nil || s.setupFile == "" {
		return
	}
	var setup struct {
		Torhaus struct {
			Token string `json:"token"`
		} `json:"torhaus"`
		Approvers []string `json:"approvers"`
	}
	b, err := os.ReadFile(s.setupFile)
	if err != nil || json.Unmarshal(b, &setup) != nil || setup.Torhaus.Token == "" {
		return
	}
	call := func(method, path string, body, out any) error {
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, "http://unix"+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+setup.Torhaus.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		resp, err := s.matrix.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode == 403 || resp.StatusCode == 404 {
			return errNotOurs
		}
		if resp.StatusCode != 200 {
			return errors.New(resp.Status)
		}
		if out != nil {
			return json.NewDecoder(resp.Body).Decode(out)
		}
		return nil
	}
	mark := map[string]string{"alarm": "🔴", "warn": "🟠", "ok": "🟢", "info": "⚪"}[e.Level]
	post := func(room string) error {
		return call("PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(room)+"/send/m.room.message/w"+strconv.FormatInt(time.Now().UnixNano(), 36),
			map[string]any{"msgtype": "m.text", "body": mark + " " + e.Text}, nil)
	}
	s.mu.Lock()
	room := s.room
	s.mu.Unlock()
	// A homeserver that was installed again does not know the room of the old
	// one. Then, and only then, a new one is made.
	if room == "" || errors.Is(post(room), errNotOurs) {
		var res struct {
			RoomID string `json:"room_id"`
		}
		err := call("POST", "/_matrix/client/v3/createRoom", map[string]any{
			"name": "Torhaus admin", "preset": "private_chat", "invite": setup.Approvers,
			"topic": "What the watchman sees: parts that stop, a disk that fills, an agent that was stopped. No agent is in this room.",
		}, &res)
		if err != nil || res.RoomID == "" {
			return
		}
		room = res.RoomID
		s.mu.Lock()
		s.room = room
		s.save()
		s.mu.Unlock()
		_ = post(room)
	}
}

// ---- acting ----------------------------------------------------------------

// control is the watchman's own socket. The admin view asks here; nothing in
// a sandbox can.
//
//	GET  /status
//	POST /agents/<name>/stop | start      an agent: its voice and its process
//	POST /agents/all/stop                 every agent at once
//	POST /units/<unit>/stop | start       any part: keep it stopped, or run it again
func (s *service) control(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if r.Method == "GET" && len(parts) == 1 && parts[0] == "status" {
		reply(200, s.status())
		return
	}
	if r.Method != "POST" || len(parts) != 3 || (parts[2] != "stop" && parts[2] != "start") {
		reply(404, map[string]string{"error": "GET /status, POST /agents/<name>/stop|start, POST /units/<unit>/stop|start"})
		return
	}
	verb := parts[2]
	// Who asked, as the caller names them: the admin service passes the human
	// it checked, the command line says it is the command line. It is a note
	// for the record, not a permission -- reaching this socket is the permission.
	who := r.URL.Query().Get("by")
	if who == "" {
		who = "Someone on the host"
	}
	switch parts[0] {
	case "agents":
		names := []string{parts[1]}
		if parts[1] == "all" && verb == "stop" {
			names = names[:0]
			for n := range s.agents {
				names = append(names, n)
			}
			sort.Strings(names)
		}
		for _, n := range names {
			if _, ok := s.agents[n]; !ok {
				reply(404, map[string]string{"error": "no such agent: " + n})
				return
			}
		}
		for _, n := range names {
			if err := s.agent(n, verb, who); err != nil {
				reply(502, map[string]string{"error": err.Error()})
				return
			}
		}
		reply(200, map[string]any{"agents": names, "state": verb})
	case "units":
		if !s.knows(parts[1]) {
			reply(404, map[string]string{"error": "no such part: " + parts[1]})
			return
		}
		s.unit(parts[1], verb, who)
		reply(200, map[string]string{"unit": parts[1], "state": verb})
	default:
		reply(404, map[string]string{"error": "agents or units"})
	}
}

func (s *service) knows(unit string) bool {
	for _, u := range listUnits(s.self) {
		if u.Name == unit {
			return true
		}
	}
	return false
}

func (s *service) unit(unit, verb, who string) {
	s.mu.Lock()
	if verb == "stop" {
		s.w.Want[unit] = "stopped"
	} else {
		delete(s.w.Want, unit)
		s.w.forgive(unit)
	}
	s.save()
	s.mu.Unlock()
	err := systemctl(verb, unit)
	word := map[string]string{"stop": "stopped", "start": "started"}[verb]
	s.note("info", unit, fmt.Sprintf("%s %s %s.%s", who, word, unit, errNote(err)))
}

// agent closes or opens an agent's mouth at the hold proxy first, then stops
// or starts its process. In that order for a stop: whatever the process still
// tries on its way down is already refused.
func (s *service) agent(name, verb, who string) error {
	if s.proxyControl != "" {
		resp, err := unixHTTP(s.proxyControl, 10*time.Second).Post("http://unix/agents/"+url.PathEscape(name)+"/"+verb, "application/json", nil)
		if err != nil {
			return fmt.Errorf("the hold proxy did not answer: %w", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("the hold proxy said %s", resp.Status)
		}
	}
	s.unit(s.agents[name], verb, who)
	return nil
}

func (s *service) status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	type unitOut struct {
		unitObs
		Want    string `json:"want"`
		GivenUp bool   `json:"given_up,omitempty"`
		Agent   string `json:"agent,omitempty"`
	}
	agentOf := map[string]string{}
	for n, u := range s.agents {
		agentOf[u] = n
	}
	units := []unitOut{}
	for _, u := range s.units {
		want := "run"
		if s.w.Want[u.Name] == "stopped" {
			want = "stopped"
		}
		units = append(units, unitOut{u, want, s.w.givenUp[u.Name], agentOf[u.Name]})
	}
	ev := s.events
	if len(ev) > 50 {
		ev = ev[len(ev)-50:]
	}
	return map[string]any{
		"at": time.Now(), "units": units, "resources": s.res, "findings": s.limits.judge(s.res),
		"checks": s.checkS, "events": ev, "admin_room": s.room,
	}
}

func unixHTTP(sock string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
}
