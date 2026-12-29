package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ---- which model, used how ----------------------------------------------------

// users are the parts that use a model, and how their values are called in
// config.env. The trusted model's name has had its own form from the start.
var users = []struct{ path, prefix, name string }{
	{"agents.worker", "TORHAUS_MODEL_", "TORHAUS_MODEL_NAME"},
	{"agents.research", "TORHAUS_RESEARCH_MODEL_", "TORHAUS_RESEARCH_MODEL_NAME"},
	{"trusted", "TORHAUS_TRUSTED_", "TORHAUS_TRUSTED_MODEL"},
}

// modelSettings lists the values of every user's model, from the schema's
// definition model_settings.
func modelSettings(root *yaml.Node) []Setting {
	get := func(n *yaml.Node, keys ...string) *yaml.Node {
		for _, k := range keys {
			n = child(n, k)
			if n == nil {
				panic("torhaus.schema.json: no definitions.model_settings")
			}
		}
		return n
	}
	props := get(root, "definitions", "model_settings", "properties")
	var out []Setting
	for _, u := range users {
		out = append(out,
			Setting{Path: u.path + ": base_url", Env: u.prefix + "BASE_URL", Type: "string", Applies: "apply", user: u.path, key: "base_url"},
			Setting{Path: u.path + ": model", Env: u.name, Type: "string", Applies: "apply", user: u.path, key: "model"})
		for i := 0; i+1 < len(props.Content); i += 2 {
			k := props.Content[i].Value
			out = append(out, Setting{Path: u.path + ": " + k, Env: u.prefix + get(props.Content[i+1], "x-pin").Value,
				Type: get(props.Content[i+1], "type").Value, Applies: "apply", user: u.path, key: k})
		}
	}
	return out
}

// modelValue is one value of the model a part uses, and where the file says it:
// the part's own override first, then the model it names. at is "" when the
// file says nothing.
func (c *Config) modelValue(user, key string) (v any, at string) {
	if v, ok := c.at(user + ".model." + key); ok {
		return v, "/" + strings.ReplaceAll(user, ".", "/") + "/model/" + key
	}
	n, ok := c.at(user + ".inference")
	if !ok {
		return nil, ""
	}
	name := fmt.Sprint(n)
	if name == "" { // no trusted model: said, not left open
		if key == "base_url" {
			return "", "/" + strings.ReplaceAll(user, ".", "/") + "/inference"
		}
		return nil, ""
	}
	models, _ := c.data["inference"].(map[string]any)
	m, _ := models[name].(map[string]any)
	if v, ok := m[key]; ok {
		return v, "/inference/" + escape(name) + "/" + key
	}
	return nil, ""
}

// references checks what the schema cannot: that every name leads to a model.
func (c *Config) references() []Problem {
	var out []Problem
	models, _ := c.data["inference"].(map[string]any)
	names := make([]string, 0, len(models))
	for n := range models {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, u := range users {
		at := "/" + strings.ReplaceAll(u.path, ".", "/")
		n, ok := c.at(u.path + ".inference")
		if !ok {
			if _, has := c.at(u.path + ".model"); has {
				out = append(out, Problem{Line: c.line(at + "/model"), Path: at + "/model", Message: "these settings need a model: name one with `inference:`"})
			}
			continue
		}
		name := fmt.Sprint(n)
		if _, ok := models[name]; ok || name == "" {
			continue
		}
		msg := fmt.Sprintf("the section inference has no model %q", name)
		if len(names) > 0 {
			msg += "; it has " + strings.Join(names, ", ")
		}
		out = append(out, Problem{Line: c.line(at + "/inference"), Path: at + "/inference", Message: msg})
	}
	return out
}

// ---- the files made from the settings ------------------------------------------

// Texts are the settings that are a text of their own, with the file that the
// running parts read.
var Texts = map[string]string{
	"constitution":           "constitution.md",
	"agents.worker.prompt":   "agent-prompt.md",
	"agents.research.prompt": "agent-prompt-research.md",
}

// Files are the files next to torhaus.yaml that are made from it. An empty
// git.json means: no such file. A text the file does not name is left alone.
func (c *Config) Files() map[string]string {
	out := map[string]string{}
	for path, file := range Texts {
		if v, ok := c.at(path); ok {
			out[file] = fmt.Sprint(v)
		}
	}
	for agent, file := range map[string]string{"worker": "hermes.json", "research": "hermes-research.json"} {
		b, _ := json.MarshalIndent(c.Hermes(agent), "", "  ")
		out[file] = string(b) + "\n"
	}
	out["git.json"] = ""
	if g := c.Git(); g != nil {
		b, _ := json.MarshalIndent(g, "", "  ")
		out["git.json"] = string(b) + "\n"
	}
	return out
}

// Write puts the settings into force as files: config.env and the files above.
// It returns the names of those that changed.
func (c *Config) Write(dir string) ([]string, error) {
	files := c.Files()
	env, _ := os.ReadFile(filepath.Join(dir, "config.env"))
	files["config.env"] = WriteEnv(string(env), c.Env())
	var changed []string
	for name, text := range files {
		path := filepath.Join(dir, name)
		old, err := os.ReadFile(path)
		if text == "" && name == "git.json" {
			if err == nil {
				changed = append(changed, name)
				if err := os.Remove(path); err != nil {
					return changed, err
				}
			}
			continue
		}
		if err == nil && string(old) == text {
			continue
		}
		changed = append(changed, name)
		if err := WriteFile(path, []byte(text)); err != nil {
			return changed, err
		}
	}
	sort.Strings(changed)
	return changed, nil
}

// ReadTexts reads the text files of an installation, for First and Migrate.
func ReadTexts(dir string) map[string]string {
	out := map[string]string{}
	for _, f := range Texts {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
			out[f] = string(b)
		}
	}
	return out
}

// WriteFile replaces a file whole, readable by this user only.
func WriteFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ---- building and changing a file ------------------------------------------------

func child(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// take removes a key and returns it with its value.
func take(n *yaml.Node, key string) (k, v *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			k, v = n.Content[i], n.Content[i+1]
			n.Content = append(n.Content[:i:i], n.Content[i+2:]...)
			return k, v
		}
	}
	return nil, nil
}

func put(n *yaml.Node, key string, v *yaml.Node) {
	if v == nil {
		return
	}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }

func scalar(s string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
	if strings.Contains(s, "\n") {
		n.Style = yaml.LiteralStyle
	}
	return n
}

// place finds the node at a dotted path and makes the maps on the way.
func place(root *yaml.Node, dotted string) (parent *yaml.Node, key string) {
	parts := strings.Split(dotted, ".")
	n := root
	for _, p := range parts[:len(parts)-1] {
		c := child(n, p)
		if c == nil || c.Kind != yaml.MappingNode {
			take(n, p)
			c = mapping()
			put(n, p, c)
		}
		n = c
	}
	return n, parts[len(parts)-1]
}

// order puts the top sections in the schema's order.
func order(root *yaml.Node) {
	var schema yaml.Node
	if yaml.Unmarshal(SchemaJSON, &schema) != nil {
		return
	}
	props := child(schema.Content[0], "properties")
	var out []*yaml.Node
	for i := 0; i+1 < len(props.Content); i += 2 {
		if k, v := take(root, props.Content[i].Value); k != nil {
			out = append(out, k, v)
		}
	}
	root.Content = append(out, root.Content...)
}

func encode(doc *yaml.Node) string {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		panic(err)
	}
	// One empty line before each section: the file is read by people.
	return regexp.MustCompile(`(?m)\n+((?:#[^\n]*\n)*[a-z_]+:)`).ReplaceAllStringFunc(b.String(), func(s string) string {
		return "\n\n" + strings.TrimLeft(s, "\n")
	})
}

// SetText puts a text (the constitution, a prompt) into the file and leaves
// everything else, comments included, as it is.
func SetText(file, dotted, text string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(file), &doc); err != nil {
		return "", err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping()}}
	}
	root := doc.Content[0]
	parent, key := place(root, dotted)
	if old := child(parent, key); old != nil {
		*old = *scalar(text)
	} else {
		put(parent, key, scalar(text))
		order(root)
	}
	return encode(&doc), nil
}

var notInName = regexp.MustCompile(`[^a-z0-9._-]+`)

func modelName(m *yaml.Node, fallback, taken string) string {
	name := ""
	if v := child(m, "model"); v != nil {
		name = v.Value
	}
	name = strings.Trim(notInName.ReplaceAllString(strings.ToLower(filepath.Base(name)), "-"), "-._")
	if name == "" || name == taken {
		name = fallback
	}
	return name
}

// Migrate turns a file from before 29 December 2026 (one model, one agent
// section, vm) into today's form. files are the texts that now live in it too.
// Comments stay. A file in today's form comes back unchanged.
func Migrate(text string, files map[string]string) (string, bool) {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return text, false
	}
	root := doc.Content[0]
	old := false
	for _, k := range []string{"model", "trusted_model", "agent", "research", "vm", "hermes"} {
		old = old || child(root, k) != nil
	}
	if !old {
		return text, false
	}
	head := ""
	if len(root.Content) > 0 { // the comment above the first section is the file's own
		head, root.Content[0].HeadComment = root.Content[0].HeadComment, ""
	}
	if doc.HeadComment == "" {
		doc.HeadComment = head
	}
	inference, agents, worker, research := mapping(), mapping(), mapping(), mapping()
	if _, m := take(root, "model"); m != nil && len(m.Content) > 0 {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == "name" {
				m.Content[i].Value = "model"
			}
		}
		complete(m, "http://127.0.0.1:27010/v1", "general")
		name := modelName(m, "agents", "")
		put(inference, name, m)
		put(worker, "inference", scalar(name))
		put(research, "inference", scalar(name))
	}
	if _, m := take(root, "trusted_model"); m != nil {
		trusted, name := mapping(), ""
		if u := child(m, "base_url"); u == nil || u.Value != "" {
			complete(m, "http://127.0.0.1:27008/v1", "gemma-4-26b-moe")
			taken := ""
			if len(inference.Content) > 0 {
				taken = inference.Content[0].Value
			}
			name = modelName(m, "trusted", taken)
			put(inference, name, m)
		}
		n := scalar(name)
		if name == "" {
			n.Style = yaml.DoubleQuotedStyle
		}
		put(trusted, "inference", n)
		put(root, "trusted", trusted)
	}
	if t := files["agent-prompt.md"]; strings.TrimSpace(t) != "" {
		put(worker, "prompt", scalar(t))
	}
	if t := files["agent-prompt-research.md"]; strings.TrimSpace(t) != "" {
		put(research, "prompt", scalar(t))
	}
	if _, a := take(root, "agent"); a != nil {
		sandbox := mapping()
		for _, k := range []string{"image", "memory_gb"} {
			if kn, v := take(a, k); v != nil {
				sandbox.Content = append(sandbox.Content, kn, v)
			}
		}
		if len(sandbox.Content) > 0 {
			put(worker, "sandbox", sandbox)
		}
		worker.Content = append(worker.Content, a.Content...)
	}
	if _, r := take(root, "research"); r != nil {
		for i := 0; i+1 < len(r.Content); i += 2 {
			if r.Content[i].Value == "allow" {
				r.Content[i].Value = "sites"
			}
		}
		research.Content = append(research.Content, r.Content...)
	}
	if _, h := take(root, "hermes"); h != nil {
		if e := child(h, "extra"); e != nil && len(e.Content) == 0 {
			take(h, "extra")
		}
		if len(h.Content) > 0 { // it was for both agents
			put(worker, "harness", h)
			put(research, "harness", clone(h))
		}
	}
	take(root, "vm")
	if len(inference.Content) > 0 {
		put(root, "inference", inference)
	}
	if len(worker.Content) > 0 {
		put(agents, "worker", worker)
	}
	if len(research.Content) > 0 {
		put(agents, "research", research)
	}
	if len(agents.Content) > 0 {
		put(root, "agents", agents)
	}
	if t := files["constitution.md"]; strings.TrimSpace(t) != "" && child(root, "constitution") == nil {
		put(root, "constitution", scalar(t))
	}
	order(root)
	return encode(&doc), true
}

// complete gives a model what it must have; the values were the installer's.
func complete(m *yaml.Node, url, model string) {
	for _, kv := range [][2]string{{"model", model}, {"base_url", url}} {
		if v := child(m, kv[0]); v == nil {
			m.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Value: kv[0]}, scalar(kv[1])}, m.Content...)
		}
	}
}

func clone(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = nil
	for _, x := range n.Content {
		c.Content = append(c.Content, clone(x))
	}
	return &c
}

// First writes a first torhaus.yaml from config.env and the texts, for an
// installation that has none yet.
func First(env, files map[string]string) string {
	root := mapping()
	models, seen := mapping(), map[string]*yaml.Node{}
	for _, u := range users {
		m := mapping()
		for _, s := range EnvSettings() {
			if v, ok := env[s.Env]; ok && s.user == u.path {
				put(m, s.key, typed(s, v))
			}
		}
		if len(m.Content) == 0 {
			continue
		}
		parent, key := place(root, u.path+".inference")
		if v := child(m, "base_url"); u.path == "trusted" && v != nil && v.Value == "" {
			n := scalar("")
			n.Style = yaml.DoubleQuotedStyle
			put(parent, key, n)
			continue
		}
		if u.path == "trusted" {
			complete(m, "http://127.0.0.1:27008/v1", "gemma-4-26b-moe")
		} else {
			complete(m, "http://127.0.0.1:27010/v1", "general")
		}
		name := modelName(m, strings.TrimPrefix(u.path, "agents."), "")
		if o := seen[name]; o != nil && encode(o) != encode(m) {
			name = strings.TrimPrefix(u.path, "agents.")
		}
		if seen[name] == nil {
			seen[name] = m
			put(models, name, m)
		}
		put(parent, key, scalar(name))
	}
	if len(models.Content) > 0 {
		put(root, "inference", models)
	}
	// Without a model of its own, the research agent used the worker's.
	if child(child(root, "agents"), "research") == nil {
		if w, ok := childAt(root, "agents.worker.inference"); ok {
			parent, key := place(root, "agents.research.inference")
			put(parent, key, scalar(w.Value))
		}
	}
	for _, s := range EnvSettings() {
		if v, ok := env[s.Env]; ok && s.user == "" {
			parent, key := place(root, s.Path)
			put(parent, key, typed(s, v))
		}
	}
	paths := make([]string, 0, len(Texts))
	for p := range Texts {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if t := files[Texts[p]]; strings.TrimSpace(t) != "" {
			parent, key := place(root, p)
			put(parent, key, scalar(t))
		}
	}
	order(root)
	return encode(&yaml.Node{Kind: yaml.DocumentNode, HeadComment: "# The settings of this Torhaus installation, checked against its schema.", Content: []*yaml.Node{root}})
}

func childAt(n *yaml.Node, dotted string) (*yaml.Node, bool) {
	for _, p := range strings.Split(dotted, ".") {
		if n = child(n, p); n == nil {
			return nil, false
		}
	}
	return n, true
}

func typed(s Setting, v string) *yaml.Node {
	v = strings.Trim(v, `"'`)
	switch s.Type {
	case "array":
		n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				n.Content = append(n.Content, scalar(p))
			}
		}
		return n
	case "integer", "number", "boolean":
		return &yaml.Node{Kind: yaml.ScalarNode, Value: v}
	}
	n := scalar(v)
	if v == "on" || v == "off" || v == "" {
		n.Style = yaml.DoubleQuotedStyle // YAML 1.1 readers take on/off for booleans
	}
	return n
}

// Known says whether the schema has a setting or a section at a dotted path.
func Known(dotted string) bool {
	var root yaml.Node
	if yaml.Unmarshal(SchemaJSON, &root) != nil {
		return false
	}
	n := root.Content[0]
	for _, p := range strings.Split(dotted, ".") {
		if n = child(child(n, "properties"), p); n == nil {
			return false
		}
	}
	return true
}

// Endpoints is every address under inference, each once.
func (c *Config) Endpoints() []string {
	v, _ := c.at("inference")
	m, _ := v.(map[string]any)
	seen := map[string]bool{}
	var out []string
	for _, x := range m {
		one, _ := x.(map[string]any)
		if u, _ := one["base_url"].(string); u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	sort.Strings(out)
	return out
}
