package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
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

func (m *mirror) download(src, path string) error {
	unlock := m.locks.lock(src)
	defer unlock()
	if _, err := os.Stat(path); err == nil {
		if st, _ := os.Stat(path); st != nil && !strings.HasSuffix(src, ".xml") && !strings.Contains(src, "maven-metadata") {
			return nil // another request fetched it meanwhile
		}
	}
	res, err := m.hc.Get(src)
	if err != nil {
		return fmt.Errorf("the upstream did not answer: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("the upstream answered %d", res.StatusCode)
	}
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
