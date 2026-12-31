package config

import (
	"encoding/json"
	"strings"
	"testing"
)

const good = `# the settings of one installation
inference:
  general:
    base_url: http://127.0.0.1:27010/v1
    model: general
    temperature: 0.3
    thinking: "on"
agents:
  worker:
    inference: general
    harness:
      agent:
        max_turns: 40
      timezone: Europe/Berlin
      extra:
        agent:
          max_turns: 999
          gateway_timeout: 600
        some_new_option: true
  research:
    sites: [wikipedia.org, go.dev]
    lookups: 8
`

func TestAGoodFileHasNoProblems(t *testing.T) {
	_, problems := Check([]byte(good))
	if len(problems) != 0 {
		t.Fatalf("problems in a good file: %+v", problems)
	}
}

func lineOf(problems []Problem, part string) int {
	for _, p := range problems {
		if strings.Contains(p.Message, part) || strings.Contains(p.Path, part) {
			return p.Line
		}
	}
	return -1
}

func TestAnUnknownKeyIsNamedWithItsLine(t *testing.T) {
	_, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    temprature: 0.3\n"))
	if len(problems) == 0 {
		t.Fatal("a misspelt key passed")
	}
	if l := lineOf(problems, "temprature"); l != 5 {
		t.Fatalf("misspelt key reported at line %d, want 5: %+v", l, problems)
	}
}

func TestAWrongTypeIsNamedWithItsLine(t *testing.T) {
	_, problems := Check([]byte("agents:\n  worker:\n    sandbox:\n      cpus: 2\n      memory_gb: lots\n"))
	if l := lineOf(problems, "/agents/worker/sandbox/memory_gb"); l != 5 {
		t.Fatalf("wrong type reported at line %d, want 5: %+v", l, problems)
	}
}

func TestBrokenYAMLIsAProblemNotAPanic(t *testing.T) {
	_, problems := Check([]byte("inference:\n  m: [general\n"))
	if len(problems) == 0 || problems[0].Line == 0 {
		t.Fatalf("broken YAML: %+v", problems)
	}
}

func TestExtraCannotReachTheFence(t *testing.T) {
	for _, key := range []string{"model", "providers", "toolsets", "telemetry", "mcp", "auxiliary"} {
		_, problems := Check([]byte("agents:\n  worker:\n    harness:\n      extra:\n        " + key + ": {}\n"))
		if l := lineOf(problems, "/agents/worker/harness/extra"); l != 5 {
			t.Errorf("extra.%s: reported at line %d, want a refusal at line 5: %+v", key, l, problems)
		}
	}
}

func TestOnlyOneDocument(t *testing.T) {
	_, problems := Check([]byte("firewall: {}\n---\nadmin: {}\n"))
	if len(problems) == 0 {
		t.Fatal("a second document passed unnoticed")
	}
}

func TestEnvValuesComeFromTheSchema(t *testing.T) {
	c, problems := Check([]byte(good))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	env := c.Env()
	want := map[string]string{
		"TORHAUS_MODEL_NAME":        "general",
		"TORHAUS_MODEL_TEMPERATURE": "0.3",
		"TORHAUS_MODEL_THINKING":    "on",
		"TORHAUS_RESEARCH_ALLOW":    `"wikipedia.org,go.dev"`,
		"TORHAUS_RESEARCH_LOOKUPS":  "8",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	if _, ok := env["TORHAUS_AGENT_MEMORY_GB"]; ok {
		t.Error("a setting the file does not name was written")
	}
}

func TestEveryEnvKeyHasAnApplyNote(t *testing.T) {
	for _, s := range EnvSettings() {
		if s.Applies != "apply" && s.Applies != "reinstall" {
			t.Errorf("%s (%s): x-applies is %q", s.Path, s.Env, s.Applies)
		}
	}
	if len(EnvSettings()) < 10 {
		t.Fatalf("only %d settings found in the schema", len(EnvSettings()))
	}
}

func TestHermesExtraIsUnderTheNamedSettings(t *testing.T) {
	c, _ := Check([]byte(good))
	h := c.Hermes("worker")
	agent := h["agent"].(map[string]any)
	if agent["max_turns"] != json.Number("40") && agent["max_turns"] != float64(40) && agent["max_turns"] != 40 {
		t.Errorf("max_turns = %v (%T): the named setting must win over extra", agent["max_turns"], agent["max_turns"])
	}
	if agent["gateway_timeout"] == nil {
		t.Error("extra.agent.gateway_timeout was lost in the merge")
	}
	if h["some_new_option"] != true {
		t.Error("extra.some_new_option was not copied")
	}
	if _, ok := h["extra"]; ok {
		t.Error("the word extra itself reached Hermes")
	}
}

const envFile = `# Torhaus installation config.
TORHAUS_VM_MEM_MB=2048
TORHAUS_MODEL_TEMPERATURE=0
TORHAUS_GUEST_MODEL_BASE_URL=http://10.0.0.1:8080/v1
TORHAUS_RESEARCH_ALLOW="wikipedia.org,arxiv.org"
TORHAUS_REJECT_LIMIT=7
`

func TestWriteEnvChangesOnlyWhatTheSchemaOwns(t *testing.T) {
	c, _ := Check([]byte("inference:\n  general:\n    base_url: http://127.0.0.1:27010/v1\n    model: general\n    temperature: 0.3\nagents:\n  worker:\n    inference: general\n"))
	out := WriteEnv(envFile, c.Env())
	for _, want := range []string{
		"# Torhaus installation config.",
		"TORHAUS_MODEL_TEMPERATURE=0.3\n",
		"TORHAUS_MODEL_NAME=general\n",
		"TORHAUS_GUEST_MODEL_BASE_URL=http://10.0.0.1:8080/v1\n", // not in the schema: kept
		"TORHAUS_VM_MEM_MB=2048\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, gone := range []string{"TORHAUS_REJECT_LIMIT", "TORHAUS_RESEARCH_ALLOW"} {
		if strings.Contains(out, gone) {
			t.Errorf("%s is in the schema but not in the file: it must go, so the installer's default applies\n%s", gone, out)
		}
	}
}

func TestAnEnvValueCannotInjectALine(t *testing.T) {
	_, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: \"general\\nTORHAUS_ADMIN_ACTIONS=open\"\nagents:\n  worker:\n    inference: m\n"))
	if len(problems) == 0 {
		t.Fatal("a value with a line break passed")
	}
}

func TestFirstMakesAFileThatChecks(t *testing.T) {
	text := First(ReadEnv(envFile), nil)
	c, problems := Check([]byte(text))
	if len(problems) != 0 {
		t.Fatalf("%+v\n%s", problems, text)
	}
	env := c.Env()
	if env["TORHAUS_REJECT_LIMIT"] != "7" || env["TORHAUS_MODEL_TEMPERATURE"] != "0" || env["TORHAUS_RESEARCH_ALLOW"] != `"wikipedia.org,arxiv.org"` {
		t.Fatalf("round trip lost values: %v\n%s", env, text)
	}
}

func TestDriftNamesWhatChangedOutsideTheEditor(t *testing.T) {
	c, _ := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    temperature: 0.3\nagents:\n  worker:\n    inference: m\n"))
	d := c.Drift(ReadEnv(envFile))
	got := strings.Join(d, ",")
	if !strings.Contains(got, "agents.worker: temperature") || !strings.Contains(got, "firewall.reject_limit") {
		t.Fatalf("drift = %v", d)
	}
}

const tester = `agents:
  worker:
    task_hours: 12
    sandbox:
      image: developer
packages:
  enabled: true
  cooldown_days: 14
  npm: https://registry.npmjs.org/
  maven: [https://repo.maven.apache.org/maven2/, https://plugins.gradle.org/m2/]
git:
  remotes:
    - name: proj
      url: https://github.com/example/proj.git
      fetch: true
      secret: github/proj
      push:
        branches: [candidate]
        paths: [vault/findings/**, tests/field/]
        hold: always
  review:
    trusted_model: true
keystore:
  enabled: true
`

func TestPackagesAndAgentGoToConfigEnv(t *testing.T) {
	c, problems := Check([]byte(tester))
	if len(problems) != 0 {
		t.Fatalf("%+v", problems)
	}
	env := c.Env()
	want := map[string]string{
		"TORHAUS_AGENT_TASK_HOURS":       "12",
		"TORHAUS_AGENT_IMAGE":            "developer",
		"TORHAUS_PACKAGES":               "true",
		"TORHAUS_PACKAGES_COOLDOWN_DAYS": "14",
		"TORHAUS_PACKAGES_MAVEN":         `"https://repo.maven.apache.org/maven2/,https://plugins.gradle.org/m2/"`,
		"TORHAUS_KEYSTORE":               "true",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
}

func TestGitSectionBecomesGitJSON(t *testing.T) {
	c, _ := Check([]byte(tester))
	g := c.Git()
	if g == nil {
		t.Fatal("no git section")
	}
	b, _ := json.Marshal(g)
	for _, s := range []string{`"name":"proj"`, `"paths":["vault/findings/**","tests/field/"]`, `"hold":"always"`, `"trusted_model":true`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("git.json lacks %s: %s", s, b)
		}
	}
	if c2, _ := Check([]byte(good)); c2.Git() != nil {
		t.Error("a file without a git section gave a git.json")
	}
}

func TestGitRulesAreChecked(t *testing.T) {
	for _, bad := range []string{
		"git:\n  remotes:\n    - name: p\n      url: http://insecure.example/p.git\n",
		"git:\n  remotes:\n    - name: p\n      url: https://x/p.git\n      push:\n        branches: []\n",
		"git:\n  remotes:\n    - name: p\n      url: https://x/p.git\n      push:\n        branches: [a]\n        hold: sometimes\n",
		"git:\n  remotes:\n    - url: https://x/p.git\n",
		"git:\n  remotes:\n    - name: p\n      url: https://x/p.git\n      secret: ghp_realtokenvalue/../x\n",
	} {
		if _, problems := Check([]byte(bad)); len(problems) == 0 {
			t.Errorf("accepted:\n%s", bad)
		}
	}
}

// The model's own generation_config.json is the recommendation for its
// sampling; an installation must be able to pin all three values.
func TestTopKAndTopPReachTheGateway(t *testing.T) {
	c, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    temperature: 1.0\n    top_k: 20\n    top_p: 0.95\nagents:\n  worker:\n    inference: m\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	env := c.Env()
	if env["TORHAUS_MODEL_TOP_K"] != "20" || env["TORHAUS_MODEL_TOP_P"] != "0.95" || env["TORHAUS_MODEL_TEMPERATURE"] != "1" {
		t.Fatalf("%v", env)
	}
	for _, bad := range []string{"1.5", "0"} {
		if _, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    top_p: " + bad + "\n")); len(problems) == 0 {
			t.Fatalf("top_p %s passed", bad)
		}
	}
}

func TestPreserveThinkingAndParallelToolCallsReachTheGateway(t *testing.T) {
	c, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    preserve_thinking: true\n    parallel_tool_calls: false\nagents:\n  worker:\n    inference: m\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	env := c.Env()
	if env["TORHAUS_MODEL_PRESERVE_THINKING"] != "true" || env["TORHAUS_MODEL_PARALLEL_TOOL_CALLS"] != "false" {
		t.Fatalf("%v", env)
	}
}

// Hermes compresses its conversation at 75% of the context the model list
// names, whatever its own threshold says, for every model under 512k. The
// installation sets how much of the model's context the sandbox may fill.
func TestTheContextTheSandboxMayFillReachesTheGateway(t *testing.T) {
	c, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    context_length: 88000\nagents:\n  worker:\n    inference: m\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if env := c.Env(); env["TORHAUS_MODEL_CONTEXT_LENGTH"] != "88000" {
		t.Fatalf("%v", env)
	}
	for _, bad := range []string{"0", "-5", "1000", "\"big\""} {
		if _, problems := Check([]byte("inference:\n  m:\n    base_url: http://x/v1\n    model: m\n    context_length: " + bad + "\n")); len(problems) == 0 {
			t.Errorf("context_length %s was taken", bad)
		}
	}
}

func TestTheConversationSettingsReachTheGateway(t *testing.T) {
	c, ps := Check([]byte("git:\n  remotes: []\n  review:\n    room: false\n    agent:\n      notify: decisions\n      wait_minutes: 0\n      reply: false\n"))
	if c == nil {
		t.Fatal(ps)
	}
	b, _ := json.Marshal(c.Git())
	for _, s := range []string{`"room":false`, `"notify":"decisions"`, `"wait_minutes":0`, `"reply":false`} {
		if !strings.Contains(string(b), s) {
			t.Errorf("git.json lacks %s: %s", s, b)
		}
	}
	if c, _ := Check([]byte("git:\n  review:\n    agent:\n      notify: always\n")); c != nil {
		t.Error("a word that means nothing was taken")
	}
}

// Boris, 2026-12-31: PgBouncer for the tester, "through some configuration, not
// hardcoded", so that the next program comes the same way.
func TestDebianPackagesOfTheSandbox(t *testing.T) {
	file := func(list string) string {
		return "agents:\n  worker:\n    sandbox:\n      image: developer\n      debian_packages: " + list + "\n"
	}
	c, problems := Check([]byte(file("[pgbouncer, haproxy, g++, libstdc++6, python3.13]")))
	if len(problems) != 0 {
		t.Fatalf("%+v", problems)
	}
	if got := c.Env()["TORHAUS_AGENT_DEBIAN_PACKAGES"]; got != `"pgbouncer,haproxy,g++,libstdc++6,python3.13"` {
		t.Errorf("config.env gets %s", got)
	}
	// Each of these would be an option, a removal ("apt-get install x-" removes x),
	// a version or a piece of shell on its way to apt-get.
	for _, bad := range []string{"--allow-unauthenticated", "sudo-", "pgbouncer=1.0", "pgbouncer/sid", "a;id", "$(id)", "a b", "PgBouncer", "../x", "x"} {
		if _, problems := Check([]byte(file(`["` + bad + `"]`))); len(problems) == 0 {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, problems := Check([]byte(file("[haproxy, haproxy]"))); len(problems) == 0 {
		t.Error("the same package twice was accepted")
	}
	if _, problems := Check([]byte("agents:\n  research:\n    sandbox:\n      debian_packages: [curl]\n")); len(problems) == 0 {
		t.Error("the research sandbox has no such setting")
	}
}
