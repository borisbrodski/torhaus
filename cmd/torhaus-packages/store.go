package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- the cache ----------------------------------------------------------

// cachePath is where a file of an upstream address is kept. The name is the
// hash of the address, so no name from outside ever becomes a path.
func (m *mirror) cachePath(src string) string {
	h := sha256.Sum256([]byte(src))
	x := hex.EncodeToString(h[:])
	return filepath.Join(m.cache, x[:2], x)
}

type meta struct {
	Src       string    `json:"src"`
	Published time.Time `json:"published"`
	Fetched   time.Time `json:"fetched"`
	Sha256    string    `json:"sha256"`
	Bytes     int64     `json:"bytes"`
}

func (m *mirror) cachedTime(src string) (time.Time, bool) {
	b, err := os.ReadFile(m.cachePath(src) + ".json")
	if err != nil {
		return time.Time{}, false
	}
	var md meta
	if json.Unmarshal(b, &md) != nil || md.Src != src {
		return time.Time{}, false
	}
	return md.Published, true
}

// serveFile hands out a file that does not change once published: from the
// cache, or fetched once and kept.
func (m *mirror) serveFile(w http.ResponseWriter, r *http.Request, _ string, src, eco, name, version string) {
	path := m.cachePath(src)
	if _, err := os.Stat(path); err != nil {
		if err := m.download(src, path); err != nil {
			m.rec.log("package_failed", "ecosystem", eco, "name", name, "version", version, "error", err.Error())
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		m.send(w, r, path, eco, name, version, false)
		return
	}
	m.send(w, r, path, eco, name, version, true)
}

// serveFresh hands out a file that changes, such as a listing of versions,
// fetched again when the kept copy is older than ttl.
func (m *mirror) serveFresh(w http.ResponseWriter, r *http.Request, _ string, src string, ttl time.Duration, eco, what string) {
	path := m.cachePath(src)
	st, err := os.Stat(path)
	if err != nil || time.Since(st.ModTime()) > ttl {
		if err := m.download(src, path); err != nil && st == nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	m.send(w, r, path, eco, what, "", true)
}

func (m *mirror) send(w http.ResponseWriter, r *http.Request, path, eco, name, version string, cached bool) {
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "the kept copy is gone", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/octet-stream")
	m.rec.log("package_served", "ecosystem", eco, "name", name, "version", version, "bytes", fmt.Sprint(st.Size()), "cached", fmt.Sprint(cached))
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// upstreamError is an answer of an upstream that is not the file: a 404 means
// "not here, ask the next one"; anything else means "could not tell".
type upstreamError struct{ code int }

func (e *upstreamError) Error() string { return fmt.Sprintf("the upstream answered %d", e.code) }

func missing(err error) bool {
	var ue *upstreamError
	return errors.As(err, &ue) && (ue.code == 404 || ue.code == 403 || ue.code == 410)
}

// fetch asks an upstream for a file, a few at a time for each upstream, and
// waits and asks again when it says it is busy. Registries limit how fast one
// address may ask, and a build asks for hundreds of files at once.
func (m *mirror) fetch(src string) (*http.Response, error) {
	u, err := url.Parse(src)
	if err != nil {
		return nil, err
	}
	slot := m.slot(u.Host)
	slot <- struct{}{}
	defer func() { <-slot }()
	wait := m.retryWait
	if wait == 0 {
		wait = time.Second
	}
	for try := 0; ; try++ {
		res, err := m.hc.Get(src)
		if err != nil {
			if try < 3 {
				time.Sleep(wait << try)
				continue
			}
			return nil, fmt.Errorf("the upstream did not answer: %v", err)
		}
		switch res.StatusCode {
		case 200:
			return res, nil
		case 429, 502, 503, 504:
			if try < 6 {
				d := wait << try
				if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s >= 0 {
					d = time.Duration(s) * time.Second
				}
				if d > 30*time.Second {
					d = 30 * time.Second
				}
				res.Body.Close()
				m.rec.log("package_upstream_busy", "host", u.Host, "status", fmt.Sprint(res.StatusCode), "try", fmt.Sprint(try+1))
				time.Sleep(d)
				continue
			}
		}
		res.Body.Close()
		return nil, &upstreamError{res.StatusCode}
	}
}

// slot is the place in line for one upstream: four requests at a time.
func (m *mirror) slot(host string) chan struct{} {
	m.slotsMu.Lock()
	defer m.slotsMu.Unlock()
	if m.slots == nil {
		m.slots = map[string]chan struct{}{}
	}
	c := m.slots[host]
	if c == nil {
		c = make(chan struct{}, 4)
		m.slots[host] = c
	}
	return c
}

// download fetches a file into the cache, with its publishing time beside it.
func (m *mirror) download(src, path string) error {
	unlock := m.locks.lock(src)
	defer unlock()
	if _, err := os.Stat(path); err == nil && !strings.Contains(src, "maven-metadata") {
		return nil // another request fetched it meanwhile
	}
	res, err := m.fetch(src)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.ContentLength > m.maxBytes {
		return fmt.Errorf("the file is larger than %d bytes", m.maxBytes)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(res.Body, m.maxBytes+1))
	if err == nil && n > m.maxBytes {
		err = fmt.Errorf("the file is larger than %d bytes", m.maxBytes)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	published, _ := http.ParseTime(res.Header.Get("Last-Modified"))
	md, _ := json.Marshal(meta{Src: src, Published: published, Fetched: time.Now().UTC(), Sha256: hex.EncodeToString(h.Sum(nil)), Bytes: n})
	if err := os.WriteFile(path+".json", md, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// keyLocks lets one request fetch a file while the others for it wait.
type keyLocks struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

func (k *keyLocks) lock(key string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*sync.Mutex{}
	}
	l := k.m[key]
	if l == nil {
		l = &sync.Mutex{}
		k.m[key] = l
	}
	k.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// ---- the record -------------------------------------------------------------

type recorder struct {
	mu   sync.Mutex
	path string
}

func (r *recorder) log(event string, kv ...string) {
	if r == nil {
		return
	}
	rec := map[string]string{"time": time.Now().UTC().Format(time.RFC3339), "event": event}
	for i := 0; i+1 < len(kv); i += 2 {
		rec[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(rec)
	log.Print(string(b))
	if r.path == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}
