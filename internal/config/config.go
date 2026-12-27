// Package config reads an installation's settings file, torhaus.yaml, and
// checks it against the schema next to this file. The schema is the one source
// of truth: the admin page's editor shows it as hover help and completion, and
// this package refuses whatever it refuses, before anything is written.
//
// Two kinds of setting live in the file. Those the schema marks with x-env are
// written to config.env, where the installer has always read them. The hermes
// section becomes Hermes' own config when the agent starts; the harness writes
// the fence (model, providers, toolsets, telemetry) after it, so nothing here
// can move the agent's way out.
package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed torhaus.schema.json
var SchemaJSON []byte

// Problem is one thing wrong with a file, at a line a human can find.
type Problem struct {
	Line    int    `json:"line"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Config is a file that passed the check.
type Config struct {
	data  map[string]any // as JSON sees it, numbers as json.Number
	lines map[string]int
}

var schema = func() *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(SchemaJSON))
	if err != nil {
		panic("torhaus.schema.json: " + err.Error())
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("urn:torhaus:config", doc); err != nil {
		panic(err)
	}
	s, err := c.Compile("urn:torhaus:config")
	if err != nil {
		panic(err)
	}
	return s
}()

var printer = message.NewPrinter(language.English)

var yamlLine = regexp.MustCompile(`line (\d+)`)

// Check reads text as torhaus.yaml. The Config is nil whenever there are
// problems: a file is used whole or not at all.
func Check(text []byte) (*Config, []Problem) {
	dec := yaml.NewDecoder(bytes.NewReader(text))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			doc = yaml.Node{} // an empty file is an empty config
		} else {
			return nil, []Problem{yamlProblem(err)}
		}
	}
	var second yaml.Node
	if err := dec.Decode(&second); !errors.Is(err, io.EOF) {
		line := second.Line
		if err != nil {
			return nil, []Problem{yamlProblem(err)}
		}
		return nil, []Problem{{Line: line, Message: "one document only: remove the line with ---"}}
	}

	lines := map[string]int{}
	var value any = map[string]any{}
	if len(doc.Content) > 0 {
		v, err := plain(doc.Content[0], "", lines)
		if err != nil {
			return nil, []Problem{*err}
		}
		value = v
	}
	// Through JSON, so the validator sees exactly what a JSON reader would.
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, []Problem{{Line: 1, Message: err.Error()}}
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, []Problem{{Line: 1, Message: err.Error()}}
	}
	var problems []Problem
	if err := schema.Validate(inst); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return nil, []Problem{{Line: 1, Message: err.Error()}}
		}
		problems = leaves(ve, lines, problems)
	}
	data, _ := inst.(map[string]any)
	c := &Config{data: data, lines: lines}
	if len(problems) == 0 {
		// config.env is read by a shell: a value can be checked by the schema
		// and still be a command there. What cannot be said plainly is refused.
		for _, s := range EnvSettings() {
			if v, ok := c.Env()[s.Env]; ok && !envSafe.MatchString(strings.Trim(v, `"`)) {
				problems = append(problems, Problem{
					Line:    c.line("/" + strings.ReplaceAll(s.Path, ".", "/")),
					Path:    "/" + strings.ReplaceAll(s.Path, ".", "/"),
					Message: "only letters, digits and . _ : / @ , + = - are allowed here",
				})
			}
		}
	}
	if len(problems) > 0 {
		sort.SliceStable(problems, func(i, j int) bool { return problems[i].Line < problems[j].Line })
		return nil, problems
	}
	return c, nil
}

var envSafe = regexp.MustCompile(`^[A-Za-z0-9._:/@,+=-]*$`)

func yamlProblem(err error) Problem {
	line := 1
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		line, _ = strconv.Atoi(m[1])
	}
	return Problem{Line: line, Message: strings.TrimPrefix(err.Error(), "yaml: ")}
}

// plain turns a YAML node into maps, lists and scalars, and notes the line of
// every value by its JSON pointer.
func plain(n *yaml.Node, path string, lines map[string]int) (any, *Problem) {
	lines[path] = n.Line
	switch n.Kind {
	case yaml.MappingNode:
		m := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
				return nil, &Problem{Line: k.Line, Path: path, Message: "keys are plain names"}
			}
			p := path + "/" + escape(k.Value)
			if _, dup := m[k.Value]; dup {
				return nil, &Problem{Line: k.Line, Path: p, Message: fmt.Sprintf("%q is set twice", k.Value)}
			}
			lines[p+"#key"] = k.Line
			x, err := plain(v, p, lines)
			if err != nil {
				return nil, err
			}
			m[k.Value] = x
		}
		return m, nil
	case yaml.SequenceNode:
		l := make([]any, 0, len(n.Content))
		for i, c := range n.Content {
			x, err := plain(c, fmt.Sprintf("%s/%d", path, i), lines)
			if err != nil {
				return nil, err
			}
			l = append(l, x)
		}
		return l, nil
	case yaml.AliasNode:
		return nil, &Problem{Line: n.Line, Path: path, Message: "aliases (*name) are not used here: write the value"}
	default:
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, &Problem{Line: n.Line, Path: path, Message: err.Error()}
		}
		return v, nil
	}
}

func escape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

func leaves(e *jsonschema.ValidationError, lines map[string]int, out []Problem) []Problem {
	path := ""
	for _, t := range e.InstanceLocation {
		path += "/" + escape(t)
	}
	switch k := e.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		for _, p := range k.Properties {
			at := path + "/" + escape(p)
			out = append(out, Problem{Line: lineAt(lines, at+"#key", at), Path: at, Message: fmt.Sprintf("%q is not a setting here", p)})
		}
		return out
	case *kind.PropertyNames:
		at := path + "/" + escape(k.Property)
		return append(out, Problem{Line: lineAt(lines, at+"#key", path), Path: path, Message: fmt.Sprintf("%q may not be set here", k.Property)})
	}
	if len(e.Causes) == 0 {
		return append(out, Problem{Line: lineAt(lines, path), Path: path, Message: e.ErrorKind.LocalizedString(printer)})
	}
	for _, c := range e.Causes {
		out = leaves(c, lines, out)
	}
	return out
}

// lineAt is the line of the first path known, or of the nearest parent.
func lineAt(lines map[string]int, paths ...string) int {
	for _, p := range paths {
		if l, ok := lines[p]; ok {
			return l
		}
	}
	p := paths[len(paths)-1]
	for p != "" {
		p = p[:strings.LastIndex(p, "/")]
		if l, ok := lines[p]; ok {
			return l
		}
	}
	return 1
}

func (c *Config) line(path string) int { return lineAt(c.lines, path+"#key", path) }

// ---- the settings written to config.env -------------------------------------

// Setting is one value the schema sends to config.env.
type Setting struct {
	Path    string // dotted, e.g. model.temperature
	Env     string // e.g. TORHAUS_MODEL_TEMPERATURE
	Type    string
	Applies string // "apply": torhaus config apply; "reinstall": when the part is installed again
}

// EnvSettings are read from the schema, in its order.
var EnvSettings = func() func() []Setting {
	var root yaml.Node // YAML reads JSON and, unlike encoding/json, keeps the order
	if err := yaml.Unmarshal(SchemaJSON, &root); err != nil {
		panic(err)
	}
	var out []Setting
	var walk func(n *yaml.Node, path string)
	walk = func(n *yaml.Node, path string) {
		if n.Kind != yaml.MappingNode {
			return
		}
		var s Setting
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i].Value, n.Content[i+1]
			switch k {
			case "x-env":
				s.Env = v.Value
			case "x-applies":
				s.Applies = v.Value
			case "type":
				s.Type = v.Value
			}
		}
		if s.Env != "" {
			s.Path = strings.TrimPrefix(path, ".")
			out = append(out, s)
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "properties" {
				props := n.Content[i+1]
				for j := 0; j+1 < len(props.Content); j += 2 {
					walk(props.Content[j+1], path+"."+props.Content[j].Value)
				}
			}
		}
	}
	walk(root.Content[0], "")
	return func() []Setting { return out }
}()

func (c *Config) at(dotted string) (any, bool) {
	var v any = c.data
	for _, p := range strings.Split(dotted, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[p]; !ok {
			return nil, false
		}
	}
	return v, true
}

// Env is what the file says for config.env, in the form the installer reads.
func (c *Config) Env() map[string]string {
	env := map[string]string{}
	for _, s := range EnvSettings() {
		v, ok := c.at(s.Path)
		if !ok {
			continue
		}
		switch x := v.(type) {
		case []any:
			parts := make([]string, len(x))
			for i, p := range x {
				parts[i] = fmt.Sprint(p)
			}
			env[s.Env] = `"` + strings.Join(parts, ",") + `"`
		default:
			env[s.Env] = fmt.Sprint(x)
		}
	}
	return env
}

var envLine = regexp.MustCompile(`^([A-Z_][A-Z0-9_]*)=(.*)$`)

// ReadEnv reads config.env the plain way it is written: NAME=value per line.
func ReadEnv(text string) map[string]string {
	env := map[string]string{}
	for _, l := range strings.Split(text, "\n") {
		if m := envLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			env[m[1]] = m[2]
		}
	}
	return env
}

// WriteEnv puts env into config.env's text. Lines the schema owns are
// replaced, or dropped when the file no longer names them, so the installer's
// default applies again; every other line stays as it was.
func WriteEnv(text string, env map[string]string) string {
	owned := map[string]bool{}
	for _, s := range EnvSettings() {
		owned[s.Env] = true
	}
	done := map[string]bool{}
	var out []string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		m := envLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || !owned[m[1]] {
			out = append(out, l)
			continue
		}
		if v, ok := env[m[1]]; ok && !done[m[1]] {
			out = append(out, m[1]+"="+v)
			done[m[1]] = true
		}
	}
	var add []string
	for _, s := range EnvSettings() {
		if v, ok := env[s.Env]; ok && !done[s.Env] {
			add = append(add, s.Env+"="+v)
		}
	}
	if len(add) > 0 {
		out = append(out, "", "# Written by the admin page from torhaus.yaml.")
		out = append(out, add...)
	}
	return strings.Join(out, "\n") + "\n"
}

// Drift names the settings whose value in config.env is not the file's:
// changed by hand or by the installer since the file was saved.
func (c *Config) Drift(env map[string]string) []string {
	mine := c.Env()
	var d []string
	for _, s := range EnvSettings() {
		a, inFile := mine[s.Env]
		b, inEnv := env[s.Env]
		if inFile != inEnv || strings.Trim(a, `"`) != strings.Trim(b, `"`) {
			d = append(d, s.Path)
		}
	}
	return d
}

// FromEnv writes a first torhaus.yaml from config.env, for an installation
// that has none yet. Sections come in the schema's order.
func FromEnv(env map[string]string) string {
	root := &yaml.Node{Kind: yaml.MappingNode}
	section := func(name string) *yaml.Node {
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == name {
				return root.Content[i+1]
			}
		}
		m := &yaml.Node{Kind: yaml.MappingNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name}, m)
		return m
	}
	for _, s := range EnvSettings() {
		v, ok := env[s.Env]
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		parts := strings.Split(s.Path, ".")
		parent := root
		if len(parts) == 2 {
			parent = section(parts[0])
		}
		var val *yaml.Node
		switch s.Type {
		case "array":
			val = &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					val.Content = append(val.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: p})
				}
			}
		case "integer", "number":
			val = &yaml.Node{Kind: yaml.ScalarNode, Value: v}
		default:
			val = &yaml.Node{Kind: yaml.ScalarNode, Value: v, Tag: "!!str"}
			if v == "on" || v == "off" || v == "" {
				val.Style = yaml.DoubleQuotedStyle // YAML 1.1 readers take on/off for booleans
			}
		}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: parts[len(parts)-1]}, val)
	}
	section("hermes").Content = append(section("hermes").Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: "extra"}, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle})
	var b bytes.Buffer
	b.WriteString("# The settings of this Torhaus installation, checked against its schema.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		panic(err)
	}
	return b.String()
}

// ---- Hermes -------------------------------------------------------------------

// Hermes is the hermes section as Hermes reads it: extra first, the named
// settings over it. The harness puts the fence over both.
func (c *Config) Hermes() map[string]any {
	h, _ := c.data["hermes"].(map[string]any)
	out := map[string]any{}
	if extra, ok := h["extra"].(map[string]any); ok {
		merge(out, extra)
	}
	named := map[string]any{}
	for k, v := range h {
		if k != "extra" {
			named[k] = v
		}
	}
	merge(out, named)
	return out
}

// merge copies src into dst; where both hold a map, it goes one level deeper.
func merge(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				merge(dm, sm)
				continue
			}
			cp := map[string]any{}
			merge(cp, sm)
			dst[k] = cp
			continue
		}
		dst[k] = v
	}
}

// Merge is merge for the harness: dst gets src, maps merged.
func Merge(dst, src map[string]any) { merge(dst, src) }

// FenceKeys are Hermes' top-level keys that belong to the fence: the schema
// refuses them in hermes.extra, and the harness drops them from whatever file
// it is given, so a hand-edited file cannot set them either.
var FenceKeys = func() func() []string {
	var s struct {
		Properties map[string]struct {
			Properties map[string]struct {
				PropertyNames struct {
					Not struct {
						Enum []string `json:"enum"`
					} `json:"not"`
				} `json:"propertyNames"`
			} `json:"properties"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(SchemaJSON, &s); err != nil {
		panic(err)
	}
	keys := s.Properties["hermes"].Properties["extra"].PropertyNames.Not.Enum
	if len(keys) == 0 {
		panic("torhaus.schema.json: hermes.extra lists no fence keys")
	}
	return func() []string { return keys }
}()

// ---- git ----------------------------------------------------------------------

// Git is the git section as the git gateway reads it (git.json), or nil when
// the file has none: then the installation has no git gateway.
func (c *Config) Git() map[string]any {
	g, ok := c.data["git"].(map[string]any)
	if !ok {
		return nil
	}
	return g
}
