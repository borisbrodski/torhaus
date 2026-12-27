// Package holds keeps the packages that the package mirror holds for a human,
// and the humans' decisions about them. The mirror writes a file per held
// package; the admin page lists them and writes the decision; the mirror reads
// the decisions before it answers. Files, so that neither needs the other running.
package holds

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Package is one package that waits for a human.
type Package struct {
	Ecosystem string    `json:"ecosystem"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	AgeDays   int       `json:"age_days"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Asked     int       `json:"asked"`
}

var mu sync.Mutex

func file(dir, eco, name, version string) string {
	h := sha256.Sum256([]byte(eco + "\x00" + name + "\x00" + version))
	return filepath.Join(dir, hex.EncodeToString(h[:8])+".json")
}

// Hold records that a package was asked for and is held; asked again, it is counted.
func Hold(dir, eco, name, version string, age int, now time.Time) error {
	mu.Lock()
	defer mu.Unlock()
	path := file(dir, eco, name, version)
	hp := Package{Ecosystem: eco, Name: name, Version: version, FirstSeen: now.UTC()}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &hp)
	}
	hp.AgeDays, hp.LastSeen = age, now.UTC()
	hp.Asked++
	b, _ := json.MarshalIndent(hp, "", "  ")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// List returns the held packages, the oldest first.
func List(dir string) ([]Package, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Package
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var hp Package
		if json.Unmarshal(b, &hp) == nil {
			out = append(out, hp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FirstSeen.Before(out[j].FirstSeen) })
	return out, nil
}

// Decide writes a human's verdict, "allow" or "refuse", and takes the package
// off the held list. The decisions file has one line per decision:
// "allow npm lodash 4.17.21"; a later line wins.
func Decide(decisions, dir, verdict, eco, name, version string) error {
	if verdict != "allow" && verdict != "refuse" {
		return fmt.Errorf("a verdict is allow or refuse, not %q", verdict)
	}
	for _, s := range []string{eco, name, version} {
		if s == "" || strings.ContainsAny(s, " \t\r\n") {
			return fmt.Errorf("not a package: %q", s)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	f, err := os.OpenFile(decisions, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s %s %s %s\n", verdict, eco, name, version)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = os.Remove(file(dir, eco, name, version))
	return nil
}

// Decisions reads the decisions file again only when it changed.
type Decisions struct {
	mu    sync.Mutex
	Path  string
	mtime time.Time
	size  int64
	m     map[string]string
}

// Of is "allow", "refuse" or "" for a package.
func (d *Decisions) Of(eco, name, version string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	st, err := os.Stat(d.Path)
	if err != nil {
		return ""
	}
	if d.m == nil || !st.ModTime().Equal(d.mtime) || st.Size() != d.size {
		d.m = map[string]string{}
		if f, err := os.Open(d.Path); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				fs := strings.Fields(sc.Text())
				if len(fs) == 4 && (fs[0] == "allow" || fs[0] == "refuse") {
					d.m[fs[1]+" "+fs[2]+" "+fs[3]] = fs[0]
				}
			}
			f.Close()
		}
		d.mtime, d.size = st.ModTime(), st.Size()
	}
	return d.m[eco+" "+name+" "+version]
}
