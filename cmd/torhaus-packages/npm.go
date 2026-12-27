package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// npm names: "name" or "@scope/name", lower case, url-safe.
var npmName = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)

// packument is what the registry says about one package, as far as the mirror
// needs it. The rest of the document is kept as it was.
type packument struct {
	raw      map[string]json.RawMessage
	times    map[string]time.Time
	tarballs map[string]string // file name -> version
	fetched  time.Time
}

type packumentCache struct {
	mu sync.Mutex
	m  map[string]*packument
}

const packumentTTL = 10 * time.Minute

// serveNPM answers "/npm/<name>" with the package's document and
// "/npm/<name>/-/<file>.tgz" with a tarball.
func (m *mirror) serveNPM(w http.ResponseWriter, r *http.Request, p string) {
	name, file := p, ""
	if i := strings.Index(p, "/-/"); i >= 0 {
		name, file = p[:i], p[i+3:]
	}
	if un, err := url.PathUnescape(name); err == nil {
		name = un
	}
	if !npmName.MatchString(name) || strings.Contains(file, "/") {
		http.Error(w, "not a package the mirror knows", http.StatusNotFound)
		return
	}
	pk, err := m.packument(name)
	if err != nil {
		code := http.StatusBadGateway
		if strings.Contains(err.Error(), "404") {
			code = http.StatusNotFound
		}
		m.rec.log("package_missing", "ecosystem", "npm", "name", name, "error", err.Error())
		http.Error(w, err.Error(), code)
		return
	}
	if file == "" {
		m.servePackument(w, name, pk)
		return
	}
	version, ok := pk.tarballs[file]
	if !ok {
		http.Error(w, "no such file in "+name, http.StatusNotFound)
		return
	}
	if m.tooNew("npm", name, version, pk.times[version]) {
		m.heldAnswer(w, "npm", name, version, pk.times[version])
		return
	}
	src := m.npm + name + "/-/" + file
	m.serveFile(w, r, "npm/"+name+"/"+file, src, "npm", name, version)
}

func (m *mirror) packument(name string) (*packument, error) {
	m.packuments.mu.Lock()
	if m.packuments.m == nil {
		m.packuments.m = map[string]*packument{}
	}
	pk := m.packuments.m[name]
	m.packuments.mu.Unlock()
	if pk != nil && m.now().Sub(pk.fetched) < packumentTTL && time.Since(pk.fetched) < packumentTTL {
		return pk, nil
	}
	unlock := m.locks.lock("packument:" + name)
	defer unlock()
	esc := name
	if strings.HasPrefix(name, "@") {
		esc = strings.Replace(name, "/", "%2f", 1)
	}
	req, _ := http.NewRequest("GET", m.npm+esc, nil)
	// The full document: the short one has no publishing times.
	req.Header.Set("Accept", "application/json")
	res, err := m.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the registry did not answer: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the registry answered %d for %s", res.StatusCode, name)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 200<<20))
	if err != nil {
		return nil, err
	}
	pk = &packument{times: map[string]time.Time{}, tarballs: map[string]string{}, fetched: time.Now()}
	if err := json.Unmarshal(body, &pk.raw); err != nil {
		return nil, fmt.Errorf("the registry's document for %s is not JSON", name)
	}
	var times map[string]string
	_ = json.Unmarshal(pk.raw["time"], &times)
	for v, s := range times {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			pk.times[v] = t
		}
	}
	var versions map[string]struct {
		Dist struct {
			Tarball string `json:"tarball"`
		} `json:"dist"`
	}
	_ = json.Unmarshal(pk.raw["versions"], &versions)
	for v, d := range versions {
		if i := strings.LastIndex(d.Dist.Tarball, "/"); i >= 0 {
			pk.tarballs[d.Dist.Tarball[i+1:]] = v
		}
	}
	m.packuments.mu.Lock()
	m.packuments.m[name] = pk
	m.packuments.mu.Unlock()
	return pk, nil
}

// servePackument hands out the document without the versions that wait for a
// human, with "latest" moved back and every tarball pointing at the mirror.
func (m *mirror) servePackument(w http.ResponseWriter, name string, pk *packument) {
	var versions map[string]map[string]json.RawMessage
	_ = json.Unmarshal(pk.raw["versions"], &versions)
	var times map[string]string
	_ = json.Unmarshal(pk.raw["time"], &times)
	kept := map[string]map[string]json.RawMessage{}
	for v, doc := range versions {
		if m.tooNew("npm", name, v, pk.times[v]) {
			delete(times, v)
			continue
		}
		var dist map[string]json.RawMessage
		if json.Unmarshal(doc["dist"], &dist) == nil {
			var tb string
			_ = json.Unmarshal(dist["tarball"], &tb)
			if i := strings.LastIndex(tb, "/"); i >= 0 {
				nb, _ := json.Marshal(m.self + "/npm/" + name + "/-/" + tb[i+1:])
				dist["tarball"] = nb
				doc["dist"], _ = json.Marshal(dist)
			}
		}
		kept[v] = doc
	}
	// dist-tags: a tag on a hidden version moves to the newest one that is kept,
	// by publishing time; npm needs "latest" to name something it was given.
	var tags map[string]string
	_ = json.Unmarshal(pk.raw["dist-tags"], &tags)
	var order []string
	for v := range kept {
		order = append(order, v)
	}
	sort.Slice(order, func(i, j int) bool { return pk.times[order[i]].Before(pk.times[order[j]]) })
	newest := ""
	for _, v := range order {
		if !strings.Contains(v, "-") { // a pre-release is not "latest"
			newest = v
		}
	}
	if newest == "" && len(order) > 0 {
		newest = order[len(order)-1]
	}
	for tag, v := range tags {
		if _, ok := kept[v]; !ok {
			if tag == "latest" && newest != "" {
				tags[tag] = newest
			} else {
				delete(tags, tag)
			}
		}
	}
	out := map[string]json.RawMessage{}
	for k, v := range pk.raw {
		out[k] = v
	}
	out["versions"], _ = json.Marshal(kept)
	out["time"], _ = json.Marshal(times)
	out["dist-tags"], _ = json.Marshal(tags)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(buf.Bytes())
	m.rec.log("packument_served", "ecosystem", "npm", "name", name, "versions", fmt.Sprint(len(kept)), "hidden", fmt.Sprint(len(versions)-len(kept)))
}
