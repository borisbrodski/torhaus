package config

import (
	"strings"
	"testing"
)

const two = `# my installation
inference:
  qwen:
    base_url: http://127.0.0.1:27010/v1
    model: general
    temperature: 1.0
    thinking: "on"
    thinking_budget: 24576
  gemma:
    base_url: http://127.0.0.1:27008/v1
    model: gemma-4-26b-moe
    temperature: 0
agents:
  worker:
    inference: qwen
    prompt: |
      You are the tester.
      Be brief.
    sandbox:
      memory_gb: 10
    harness:
      agent:
        max_turns: 400
  research:
    inference: qwen
    model:
      thinking_budget: 1000
    prompt: You look things up.
    sites: [go.dev]
trusted:
  inference: gemma
constitution: |
  1. No credentials.
`

func must(t *testing.T, text string) *Config {
	t.Helper()
	c, problems := Check([]byte(text))
	if len(problems) != 0 {
		t.Fatalf("%+v\n%s", problems, text)
	}
	return c
}

func TestAnAgentTakesItsModelAndMayOverrideAnyValue(t *testing.T) {
	env := must(t, two).Env()
	for k, want := range map[string]string{
		"TORHAUS_MODEL_BASE_URL":                 "http://127.0.0.1:27010/v1",
		"TORHAUS_MODEL_NAME":                     "general",
		"TORHAUS_MODEL_THINKING_BUDGET":          "24576",
		"TORHAUS_RESEARCH_MODEL_NAME":            "general",
		"TORHAUS_RESEARCH_MODEL_THINKING_BUDGET": "1000",
		"TORHAUS_RESEARCH_MODEL_TEMPERATURE":     "1",
		"TORHAUS_TRUSTED_MODEL":                  "gemma-4-26b-moe",
		"TORHAUS_TRUSTED_BASE_URL":               "http://127.0.0.1:27008/v1",
		"TORHAUS_TRUSTED_TEMPERATURE":            "0",
		"TORHAUS_AGENT_MEMORY_GB":                "10",
		"TORHAUS_RESEARCH_ALLOW":                 `"go.dev"`,
	} {
		if env[k] != want {
			t.Errorf("%s = %q, want %q", k, env[k], want)
		}
	}
}

func TestANameThatNoModelHasIsAProblemAtItsLine(t *testing.T) {
	_, problems := Check([]byte("inference:\n  qwen:\n    base_url: http://x/v1\n    model: m\nagents:\n  worker:\n    inference: quen\n"))
	if len(problems) != 1 || problems[0].Line != 7 || !strings.Contains(problems[0].Message, "qwen") {
		t.Fatalf("%+v", problems)
	}
	_, problems = Check([]byte("agents:\n  worker:\n    model:\n      top_k: 5\n"))
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "inference") {
		t.Errorf("overrides without a model: %+v", problems)
	}
}

func TestEveryAgentHasItsOwnPromptAndHarnessSettings(t *testing.T) {
	f := must(t, two).Files()
	if f["agent-prompt.md"] != "You are the tester.\nBe brief.\n" || f["agent-prompt-research.md"] != "You look things up." {
		t.Errorf("prompts: %q %q", f["agent-prompt.md"], f["agent-prompt-research.md"])
	}
	if f["constitution.md"] != "1. No credentials.\n" {
		t.Errorf("constitution: %q", f["constitution.md"])
	}
	if !strings.Contains(f["hermes.json"], "400") || strings.Contains(f["hermes-research.json"], "400") {
		t.Errorf("harness: %s / %s", f["hermes.json"], f["hermes-research.json"])
	}
	if _, ok := must(t, "firewall:\n  reject_limit: 5\n").Files()["constitution.md"]; ok {
		t.Error("a file without a constitution would delete the one in force")
	}
}

const before = `# The settings of this installation.
# Since December: the tester.
model:
  base_url: http://127.0.0.1:27010/v1
  name: general
  temperature: 1.0 # as Qwen says
  thinking: "on"
trusted_model:
  base_url: http://127.0.0.1:27008/v1
  model: gemma-4-26b-moe
firewall:
  reject_limit: 50
research:
  allow: [wikipedia.org]
  lookups: 80
agent:
  task_hours: 12
  image: developer
  memory_gb: 10
keystore:
  enabled: true
vm:
  memory_mb: 2048
hermes:
  agent:
    max_turns: 400
  extra: {}
`

func TestAnOldFileIsConvertedWithoutLosingAnything(t *testing.T) {
	text, changed := Migrate(before, map[string]string{"constitution.md": "# Rules\n\n1. No keys.\n", "agent-prompt.md": "You test.\n"})
	if !changed {
		t.Fatal("not converted")
	}
	c := must(t, text)
	env := c.Env()
	for k, want := range map[string]string{
		"TORHAUS_MODEL_NAME": "general", "TORHAUS_MODEL_TEMPERATURE": "1", "TORHAUS_MODEL_THINKING": "on",
		"TORHAUS_TRUSTED_MODEL": "gemma-4-26b-moe", "TORHAUS_REJECT_LIMIT": "50", "TORHAUS_RESEARCH_LOOKUPS": "80",
		"TORHAUS_AGENT_TASK_HOURS": "12", "TORHAUS_AGENT_IMAGE": "developer", "TORHAUS_AGENT_MEMORY_GB": "10", "TORHAUS_KEYSTORE": "true",
	} {
		if env[k] != want {
			t.Errorf("%s = %q, want %q\n%s", k, env[k], want, text)
		}
	}
	f := c.Files()
	if f["constitution.md"] != "# Rules\n\n1. No keys.\n" || f["agent-prompt.md"] != "You test.\n" || !strings.Contains(f["hermes.json"], "400") || !strings.Contains(f["hermes-research.json"], "400") {
		t.Errorf("%v\n%s", f, text)
	}
	for _, s := range []string{"Since December: the tester", "as Qwen says", "constitution: |"} {
		if !strings.Contains(text, s) {
			t.Errorf("lost %q:\n%s", s, text)
		}
	}
	if again, changed := Migrate(text, nil); changed || again != text {
		t.Error("a new file is converted again")
	}
}

func TestAFirstFileIsMadeFromWhatIsInstalled(t *testing.T) {
	env := ReadEnv("TORHAUS_VM_MEM_MB=2048\nTORHAUS_MODEL_BASE_URL=http://127.0.0.1:27010/v1\nTORHAUS_MODEL_NAME=general\nTORHAUS_MODEL_TEMPERATURE=0\nTORHAUS_TRUSTED_BASE_URL=http://t/v1\nTORHAUS_TRUSTED_MODEL=gemma-4\nTORHAUS_RESEARCH_ALLOW=\"wikipedia.org,arxiv.org\"\nTORHAUS_ADMIN_ACTIONS=login\n")
	text := First(env, map[string]string{"constitution.md": "1. Nothing secret.\n"})
	c := must(t, text)
	got := c.Env()
	if got["TORHAUS_MODEL_TEMPERATURE"] != "0" || got["TORHAUS_TRUSTED_MODEL"] != "gemma-4" || got["TORHAUS_RESEARCH_ALLOW"] != `"wikipedia.org,arxiv.org"` || got["TORHAUS_ADMIN_ACTIONS"] != "login" {
		t.Fatalf("%v\n%s", got, text)
	}
	if d := c.Drift(env); len(d) != 0 {
		t.Errorf("a file just made from config.env already differs: %v", d)
	}
}

func TestTheSameNumberWrittenOtherwiseIsNoDrift(t *testing.T) {
	c := must(t, two)
	env := c.Env()
	env["TORHAUS_MODEL_TEMPERATURE"] = "1.0"
	if d := c.Drift(env); len(d) != 0 {
		t.Errorf("1.0 is 1: %v", d)
	}
	env["TORHAUS_MODEL_TEMPERATURE"] = "0.7"
	if d := c.Drift(env); len(d) != 1 || d[0] != "agents.worker: temperature" {
		t.Errorf("%v", d)
	}
}

func TestOneTextIsReplacedAndTheRestStays(t *testing.T) {
	out, err := SetText(two, "constitution", "1. New.\n2. Rules.\n")
	if err != nil {
		t.Fatal(err)
	}
	c := must(t, out)
	if f := c.Files(); f["constitution.md"] != "1. New.\n2. Rules.\n" || f["agent-prompt.md"] != "You are the tester.\nBe brief.\n" {
		t.Errorf("%v", f)
	}
	if !strings.Contains(out, "# my installation") {
		t.Error("the comment is gone")
	}
	out, err = SetText("firewall:\n  reject_limit: 5\n", "agents.worker.prompt", "Hi.\n")
	if err != nil || must(t, out).Files()["agent-prompt.md"] != "Hi.\n" {
		t.Errorf("a new place: %v\n%s", err, out)
	}
}
