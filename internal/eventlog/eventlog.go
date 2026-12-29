// Package eventlog keeps what every part of an installation writes to its log
// in one searchable place. The journal is the source and stays the truth; this
// is an index over it (SQLite, FTS5), which can be thrown away and made again.
package eventlog

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

// Entry is one thing one part said.
type Entry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Origin string    `json:"origin"` // the part, as its unit is called: gateway, git, harness-proxy
	Level  string    `json:"level"`  // info | warn | error
	Event  string    `json:"event"`
	Text   string    `json:"text"`
	Raw    string    `json:"raw"`
}

type Log struct{ db *sql.DB }

const tables = `
CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, origin TEXT NOT NULL, level TEXT NOT NULL, event TEXT NOT NULL, text TEXT NOT NULL, raw TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_at ON events(at);
CREATE INDEX IF NOT EXISTS events_origin ON events(origin, id);
CREATE VIRTUAL TABLE IF NOT EXISTS words USING fts5(raw, content='events', content_rowid='id', tokenize='unicode61 remove_diacritics 2', prefix='2 3');
CREATE TRIGGER IF NOT EXISTS events_in AFTER INSERT ON events BEGIN INSERT INTO words(rowid, raw) VALUES (new.id, new.raw); END;
CREATE TRIGGER IF NOT EXISTS events_out AFTER DELETE ON events BEGIN INSERT INTO words(words, rowid, raw) VALUES ('delete', old.id, old.raw); END;
CREATE TABLE IF NOT EXISTS place (one INTEGER PRIMARY KEY CHECK (one = 1), cursor TEXT NOT NULL);
`

func Open(path string) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(wal)&_pragma=synchronous(normal)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(tables); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return &Log{db}, nil
}

func (l *Log) Close() error { return l.db.Close() }

// Add stores entries and, with them, how far the journal has been read.
func (l *Log) Add(es []Entry, cursor string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.Prepare(`INSERT INTO events(at, origin, level, event, text, raw) VALUES (?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, e := range es {
		if _, err := st.Exec(e.At.UnixMicro(), e.Origin, e.Level, e.Event, e.Text, e.Raw); err != nil {
			return err
		}
	}
	if cursor != "" {
		if _, err := tx.Exec(`INSERT INTO place(one, cursor) VALUES (1, ?) ON CONFLICT(one) DO UPDATE SET cursor = excluded.cursor`, cursor); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (l *Log) Cursor() string {
	var c string
	_ = l.db.QueryRow(`SELECT cursor FROM place`).Scan(&c)
	return c
}

// Prune forgets what is older than before.
func (l *Log) Prune(before time.Time) error {
	_, err := l.db.Exec(`DELETE FROM events WHERE at < ?`, before.UnixMicro())
	return err
}

// Query says which events are wanted. Everything left empty asks for all.
type Query struct {
	Text     string // words or their beginnings; all of them must be there
	Origins  []string
	Levels   []string
	From, To time.Time
	Before   int64 // older than this event: the next page
	After    int64 // newer than this event: what came since
	Limit    int
}

func (l *Log) Find(q Query) ([]Entry, error) {
	where, args := []string{"1=1"}, []any{}
	add := func(s string, a ...any) { where = append(where, s); args = append(args, a...) }
	oneOf := func(col string, vs []string) {
		if len(vs) == 0 {
			return
		}
		as := make([]any, len(vs))
		for i, v := range vs {
			as[i] = v
		}
		add(col+" IN (?"+strings.Repeat(",?", len(vs)-1)+")", as...)
	}
	if m := match(q.Text); m != "" {
		add("id IN (SELECT rowid FROM words WHERE words MATCH ?)", m)
	} else if strings.TrimSpace(q.Text) != "" {
		return []Entry{}, nil // only signs, no word
	}
	oneOf("origin", q.Origins)
	oneOf("level", q.Levels)
	if !q.From.IsZero() {
		add("at >= ?", q.From.UnixMicro())
	}
	if !q.To.IsZero() {
		add("at <= ?", q.To.UnixMicro())
	}
	if q.Before > 0 {
		add("id < ?", q.Before)
	}
	if q.After > 0 {
		add("id > ?", q.After)
	}
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	rows, err := l.db.Query(`SELECT id, at, origin, level, event, text, raw FROM events WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT `+strconv.Itoa(q.Limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Origin, &e.Level, &e.Event, &e.Text, &e.Raw); err != nil {
			return nil, err
		}
		e.At = time.UnixMicro(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Origins are the parts that have said something, by name.
func (l *Log) Origins() ([]string, error) {
	rows, err := l.db.Query(`SELECT DISTINCT origin FROM events ORDER BY origin`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// match turns what a human typed into a query for FTS5: every word, or its
// beginning, must be there. Nothing in it is an operator.
func match(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) })
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// ---- reading a line -------------------------------------------------------------

var (
	stamp  = regexp.MustCompile(`^\d{4}[-/]\d\d[-/]\d\d[T ]\d\d:\d\d:\d\d\S*( [+-]\d{4} \S+ m=\S+)?\s*`)
	level  = regexp.MustCompile(`(?:\[| - )(DEBUG|INFO|WARN|WARNING|ERROR|CRITICAL)\b(?:\]| - )\s*`)
	failed = regexp.MustCompile(`(^|_)(failed|error|unreachable)($|_)`)
	alert  = regexp.MustCompile(`(^|_)(refused|denied|rejected|stopped|held|loop|missing)($|_)`)
)

// Parse reads one line of a part's log. Torhaus' own parts write JSON; what
// others write is kept as it is.
func Parse(unit, msg string, at time.Time) Entry {
	origin := strings.TrimSuffix(strings.TrimPrefix(unit, "torhaus-"), ".service")
	e := Entry{At: at, Origin: origin, Level: "info", Raw: strings.TrimSpace(msg)}
	body := stamp.ReplaceAllString(e.Raw, "")
	var m map[string]any
	if strings.HasPrefix(body, "{") && json.Unmarshal([]byte(body), &m) == nil {
		text := func(k string) string { s, _ := m[k].(string); return s }
		e.Event = text("event")
		if e.Event == "" {
			e.Event = text("what")
		}
		if l := text("level"); l != "" {
			e.Level = plain(l)
		} else if failed.MatchString(e.Event) || text("error") != "" {
			e.Level = "error"
		} else if alert.MatchString(e.Event) {
			e.Level = "warn"
		}
		if t := text("text"); t != "" {
			e.Text = t
			return e
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			if k != "event" && k != "time" && k != "at" && k != "level" && k != "what" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			if v := fmt.Sprint(m[k]); v != "" {
				parts = append(parts, k+" "+v)
			}
		}
		e.Text = strings.Join(parts, " · ")
		return e
	}
	if l := level.FindStringSubmatch(body); l != nil {
		e.Level = plain(l[1])
		body = strings.Replace(body, l[0], " ", 1)
	}
	e.Text = strings.TrimSpace(body)
	return e
}

func plain(l string) string {
	switch strings.ToLower(l) {
	case "warn", "warning":
		return "warn"
	case "error", "critical", "alarm", "fatal":
		return "error"
	}
	return "info"
}

// Noise is what the parts say because this page is open, or because a request
// came in at all: thousands of lines an hour that no human ever looks for.
func Noise(e Entry) bool {
	switch {
	case e.Raw == "":
		return true
	case e.Event == "admin_client" || e.Event == "client_cert_accepted":
		return true
	case e.Event == "edge_request":
		return strings.Contains(e.Raw, `"method":"GET"`) || strings.Contains(e.Raw, `/_matrix/client/v3/sync`)
	case e.Origin == "edge" && strings.Contains(e.Raw, "TLS handshake error"):
		return true // a browser that was not told to trust this installation, many times a minute
	case e.Origin == "demo-synapse":
		return e.Level == "info" || strings.Contains(e.Raw, "x-forwarded-proto")
	}
	return false
}

// ---- following the journal --------------------------------------------------------

// Follow reads the journal of this user's torhaus units into the log, from where
// it stopped last time (the first time: from keep ago, but not from before the
// installation was born), until ctx ends.
func (l *Log) Follow(ctx context.Context, keep time.Duration, born time.Time, say func(string)) {
	go func() {
		for {
			if err := l.Prune(time.Now().Add(-keep)); err != nil {
				say("prune: " + err.Error())
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(6 * time.Hour):
			}
		}
	}()
	for ctx.Err() == nil {
		if err := l.follow(ctx, first(time.Now(), keep, born)); err != nil && ctx.Err() == nil {
			say(err.Error())
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// first is how far back a new log reads.
func first(now time.Time, keep time.Duration, born time.Time) time.Duration {
	if age := now.Sub(born); !born.IsZero() && age >= 0 && age < keep {
		return age
	}
	return keep
}

func (l *Log) follow(ctx context.Context, back time.Duration) error {
	args := []string{"--user", "-u", "torhaus-*", "-o", "json", "--output-fields=_SYSTEMD_USER_UNIT,USER_UNIT,MESSAGE", "--no-pager", "--follow"}
	if c := l.Cursor(); c != "" {
		args = append(args, "--no-tail", "--after-cursor="+c)
	} else {
		args = append(args, "--no-tail", "--since=-"+strconv.Itoa(int(back.Seconds()))+"s")
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines := make(chan []byte, 1024)
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
	}()
	var batch []Entry
	cursor, seen := "", 0
	flush := func() error {
		if cursor == "" {
			return nil
		}
		err := l.Add(batch, cursor)
		batch, cursor, seen = batch[:0], "", 0
		return err
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case b, ok := <-lines:
			if !ok {
				if err := flush(); err != nil {
					return err
				}
				if err := cmd.Wait(); err != nil {
					return fmt.Errorf("journalctl: %w", err)
				}
				return nil
			}
			var j struct {
				Unit    string `json:"_SYSTEMD_USER_UNIT"`
				About   string `json:"USER_UNIT"` // what systemd says about a unit
				Message any    `json:"MESSAGE"`
				Cursor  string `json:"__CURSOR"`
				At      string `json:"__REALTIME_TIMESTAMP"`
			}
			if json.Unmarshal(b, &j) != nil {
				continue
			}
			cursor = j.Cursor
			seen++
			unit := j.Unit
			if j.About != "" {
				unit = j.About
			}
			us, _ := strconv.ParseInt(j.At, 10, 64)
			if msg, ok := j.Message.(string); ok {
				if e := Parse(unit, msg, time.UnixMicro(us)); !Noise(e) {
					batch = append(batch, e)
				}
			}
			if seen >= 2000 {
				if err := flush(); err != nil {
					cmd.Process.Kill()
					cmd.Wait()
					return err
				}
			}
		case <-tick.C:
			if err := flush(); err != nil {
				cmd.Process.Kill()
				cmd.Wait()
				return err
			}
		}
	}
}
