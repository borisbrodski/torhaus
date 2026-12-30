package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// push is one push of the sandbox, from the moment the rules let it in until
// it is upstream, refused or overtaken. The admin page shows these.
type push struct {
	ID        int       `json:"id"`
	Remote    string    `json:"remote"`
	Branch    string    `json:"branch"`
	Base      string    `json:"base"` // the upstream tip the push builds on; zero for a new branch
	Tip       string    `json:"tip"`
	Commits   []commit  `json:"commits"`
	Status    string    `json:"status"` // reviewing | held | approved | pushed | refused | superseded | withdrawn | outdated | failed
	Hold      string    `json:"hold"`
	Comments  []comment `json:"comments"`
	ReviewMS  int64     `json:"review_ms,omitempty"`
	DecidedBy string    `json:"decided_by,omitempty"`
	Error     string    `json:"error,omitempty"`
	ReviewNo  int       `json:"review_no,omitempty"`  // its pull request on the review server
	ReviewURL string    `json:"review_url,omitempty"` // and where that is, below the server's own address
	Moved     int       `json:"moved,omitempty"`      // the push whose commits the gateway put on a newer upstream
	Stuck     string    `json:"stuck,omitempty"`      // the upstream commit it conflicts with
	Version   int       `json:"version,omitempty"`    // of its review: each push of the agent makes one
	Added     int       `json:"added,omitempty"`      // commits the version before did not have; the first ones of Commits
	Replaced  int       `json:"replaced,omitempty"`   // the version before had this many commits, and some of them are gone
	Changed   *int      `json:"changed,omitempty"`    // with Replaced: files that differ from the version before; nil when it stood on another upstream
	Closed    bool      `json:"closed,omitempty"`     // withdrawn, and the review server knows it
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

type commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Files   int    `json:"files"`
}

// open says whether a push still waits for something.
func (p *push) open() bool {
	return p.Status == "reviewing" || p.Status == "held" || p.Status == "approved"
}

type store struct{ dir string }

func (s *store) lock() (func(), error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

func (s *store) path(id int) string { return filepath.Join(s.dir, fmt.Sprintf("%06d.json", id)) }

func (s *store) get(id int) (*push, error) {
	b, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var p push
	return &p, json.Unmarshal(b, &p)
}

func (s *store) put(p *push) error {
	p.Updated = time.Now().UTC()
	b, _ := json.MarshalIndent(p, "", "  ")
	tmp := s.path(p.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(p.ID))
}

func (s *store) list() ([]*push, error) {
	es, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []*push
	for _, e := range es {
		n := strings.TrimSuffix(e.Name(), ".json")
		id, err := strconv.Atoi(n)
		if err != nil || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if p, err := s.get(id); err == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// add records a new push and marks an open one on the same branch as
// overtaken: the new push contains it, and is reviewed as a whole.
func (s *store) add(p *push) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.list()
	if err != nil {
		return err
	}
	next := 1
	p.Version = 1
	for _, o := range all { // the newest first
		if o.Remote == p.Remote && o.Branch == p.Branch {
			p.Version = o.next(p)
			break
		}
	}
	for _, o := range all {
		if o.ID >= next {
			next = o.ID + 1
		}
		if o.Remote == p.Remote && o.Branch == p.Branch && o.open() {
			o.Status = "superseded"
			o.Error = fmt.Sprintf("overtaken by push #%d, which contains it", next)
			if err := s.put(o); err != nil {
				return err
			}
		}
	}
	p.ID = next
	p.Created = time.Now().UTC()
	return s.put(p)
}

// next is the version of the push that comes after p on the same branch.
func (p *push) next(q *push) int {
	switch {
	case p.Status == "pushed" || p.Status == "withdrawn":
		return 1 // a new review
	case q.Moved > 0:
		return max(p.Version, 1) // the gateway moved it; the agent did nothing
	}
	return max(p.Version, 1) + 1
}

// number gives pushes from before there were versions their numbers.
func (s *store) number() {
	unlock, err := s.lock()
	if err != nil {
		return
	}
	defer unlock()
	all, _ := s.list()
	last := map[string]*push{}
	for i := len(all) - 1; i >= 0; i-- {
		p := all[i]
		key := p.Remote + " " + p.Branch
		if p.Version == 0 {
			p.Version = 1
			if o := last[key]; o != nil {
				p.Version = o.next(p)
			}
			b, _ := json.MarshalIndent(p, "", "  ")
			if os.WriteFile(s.path(p.ID)+".tmp", b, 0o600) == nil {
				_ = os.Rename(s.path(p.ID)+".tmp", s.path(p.ID)) // not put: when it was last touched stays true
			}
		}
		last[key] = p
	}
}

// openOn returns the open push of a branch, if there is one.
func (s *store) openOn(remote, branch string) *push {
	all, _ := s.list()
	for _, p := range all {
		if p.Remote == remote && p.Branch == branch && p.open() {
			return p
		}
	}
	return nil
}

// update changes one push under the lock.
func (s *store) update(id int, f func(*push) error) (*push, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	p, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if err := f(p); err != nil {
		return p, err
	}
	return p, s.put(p)
}
