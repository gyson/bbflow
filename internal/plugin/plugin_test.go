package plugin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValidateID(t *testing.T) {
	validBuiltin := []ID{"codex", "claude", "agy", "apple", "a", "my-cli-2"}
	for _, id := range validBuiltin {
		if err := ValidateID(id, OriginBuiltin); err != nil {
			t.Errorf("ValidateID(%q, builtin) = %v, want nil", id, err)
		}
		if err := ValidateID(id, OriginExternal); err == nil {
			t.Errorf("ValidateID(%q, external) succeeded for bare ID", id)
		}
	}
	for _, reserved := range []ID{"", Custom, "shell", "none", "Codex", "acme/codex", "-codex"} {
		if err := ValidateID(reserved, OriginBuiltin); err == nil {
			t.Errorf("ValidateID(%q, builtin) succeeded, want error", reserved)
		}
	}

	validExternal := []ID{
		"acme/codex",
		"community/code-puppy",
		"a/b",
		ID(strings.Repeat("a", 32) + "/" + strings.Repeat("b", 60)), // exactly 93 bytes -> "plugin-" + id == 100 bytes
	}
	for _, id := range validExternal {
		if len(id) > MaxExternalIDBytes {
			t.Fatalf("fixture %q exceeds %d bytes", id, MaxExternalIDBytes)
		}
		if err := ValidateID(id, OriginExternal); err != nil {
			t.Errorf("ValidateID(%q, external) = %v, want nil", id, err)
		}
		if err := ValidateID(id, OriginBuiltin); err == nil {
			t.Errorf("ValidateID(%q, builtin) succeeded for namespaced ID", id)
		}
	}
	invalidExternal := []ID{
		"codex",
		"bbflow/codex",
		"builtin/codex",
		"acme/a/b",
		"Acme/codex",
		"acme/Codex",
		"acme/-codex",
		"-acme/codex",
		"acme/",
		"/codex",
		ID(strings.Repeat("a", 32) + "/" + strings.Repeat("b", 61)), // 94 bytes -> "plugin-" + id == 101 bytes
	}
	for _, id := range invalidExternal {
		if err := ValidateID(id, OriginExternal); err == nil {
			t.Errorf("ValidateID(%q, external) succeeded, want error", id)
		}
	}
}

func TestParseManifestStrict(t *testing.T) {
	// Minimal valid external manifest has 4 required fields.
	minimal := `{"apiVersion":1,"id":"acme/minimal","name":"Minimal","program":"minimal"}`
	m, err := ParseManifest([]byte(minimal))
	if err != nil {
		t.Fatalf("minimal manifest failed: %v", err)
	}
	if m.ID != "acme/minimal" || m.Name != "Minimal" || m.Program != "minimal" {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	// Unknown fields are rejected so typos (such as "permission" instead of "permissions")
	// cannot silently drop launch flags.
	badCases := map[string]string{
		"unknown field": `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","permission":[]}`,
		"bad version":   `{"apiVersion":2,"id":"acme/x","name":"X","program":"x"}`,
		"bare id":       `{"apiVersion":1,"id":"codex","name":"X","program":"x"}`,
		"reserved ns":   `{"apiVersion":1,"id":"bbflow/x","name":"X","program":"x"}`,
		"trailing json": `{"apiVersion":1,"id":"acme/x","name":"X","program":"x"} {}`,
		"empty static":  `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","models":{"source":"static","flag":["--model","{model}"],"items":[]}}`,
		"missing cmd":   `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","models":{"source":"command","flag":["--model","{model}"]}}`,
		"bad quote":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","presetArgs":["it's"]}`,
		"bad backslash": `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","presetArgs":["a\\b"]}`,
		"bad program":   `{"apiVersion":1,"id":"acme/x","name":"X","program":"x; id"}`,
		"rel program":   `{"apiVersion":1,"id":"acme/x","name":"X","program":"./x"}`,
		"model-suffix":  `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M"}],"effort":{"style":"model-suffix"}}}`,
		"empty usage":   `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","usage":{}}`,
		"bad first":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","firstMessage":{"style":"positional"}}`,
		"bad flag":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","firstMessage":{"style":"flag-equals","flag":"prompt"}}`,
	}
	for name, body := range badCases {
		if _, err := ParseManifest([]byte(body)); err == nil {
			t.Errorf("%s: ParseManifest succeeded, want error", name)
		}
	}
}

func TestFormatArgCrossShell(t *testing.T) {
	// Verify formatting rules directly.
	cases := map[string]string{
		"--no-alt-screen":              "--no-alt-screen",
		"model_reasoning_effort=high":  "model_reasoning_effort=high",
		"":                             `""`,
		"hello world":                  "'hello world'",
		"~/dir":                        "'~/dir'",
		"name=~/x":                     "'name=~/x'",
		"=word":                        "'=word'",
		"a$b":                          "'a$b'",
		"a;b":                          "'a;b'",
	}
	for token, want := range cases {
		if got := FormatArg(token); got != want {
			t.Errorf("FormatArg(%q) = %q, want %q", token, got, want)
		}
	}

	// Verify real POSIX shells and zsh pass the exact same token text for every formatted arg.
	shells := []string{"/bin/sh"}
	for _, name := range []string{"bash", "zsh"} {
		if path, err := exec.LookPath(name); err == nil {
			shells = append(shells, path)
		}
	}
	tokens := []string{"--no-alt-screen", "model_reasoning_effort=high", "", "hello world", "~/dir", "name=~/x", "=word", "a$HOME", "a; echo bad"}
	for _, shell := range shells {
		for _, token := range tokens {
			formatted := FormatArg(token)
			cmd := exec.Command(shell, "-c", "printf '%s' "+formatted)
			out, err := cmd.Output()
			if err != nil {
				t.Errorf("%s failed on %q (%s): %v", shell, token, formatted, err)
				continue
			}
			if string(out) != token {
				t.Errorf("%s passed %q for token %q (%s)", shell, string(out), token, formatted)
			}
		}
	}
}

func TestBuildCommandAndWithMessage(t *testing.T) {
	m, err := ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/demo",
		"name": "Demo",
		"program": "demo",
		"presetArgs": ["--flag", "name=~/x"],
		"models": {
			"source": "static",
			"flag": ["--model", "{model}"],
			"items": [{"id": "m1", "name": "M1", "efforts": ["low", "high"], "default": "low"}],
			"effort": {"style": "separate", "flag": ["--effort", "{effort}"], "defaultChoices": ["low", "high"]}
		},
		"permissions": [
			{"value": "read-only", "label": "Read Only", "args": ["--mode", "read only"]}
		],
		"firstMessage": {"style": "flag-equals", "flag": "--prompt"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	base := BaseCommand(m, "")
	if base != "demo --flag 'name=~/x'" {
		t.Fatalf("BaseCommand = %q", base)
	}
	full := BuildCommand(m, base, "m1", "high", "read-only")
	if want := "demo --flag 'name=~/x' --model m1 --effort high --mode 'read only'"; full != want {
		t.Fatalf("BuildCommand = %q, want %q", full, want)
	}
	withMsg, ok := WithMessage(m, full, "'/tmp/msg.txt'")
	if !ok || withMsg != full+` --prompt="$(cat '/tmp/msg.txt')"` {
		t.Fatalf("WithMessage = %q, %v", withMsg, ok)
	}
}

type stubRunner struct {
	exec func(ctx context.Context, command, input string, extraEnv []string, timeout time.Duration, limit int) (string, error)
}

func (s stubRunner) Exec(ctx context.Context, command, input string, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	return s.exec(ctx, command, input, extraEnv, timeout, limit)
}

func (s stubRunner) ExecUntil(context.Context, string, string, func([]byte) bool, time.Duration, int) (string, error) {
	return "", nil
}

func TestExternalCommandsAndValidation(t *testing.T) {
	m, err := ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/runner",
		"name": "Runner",
		"program": "runner",
		"models": {
			"source": "command",
			"flag": ["--model", "{model}"],
			"command": "echo models"
		},
		"usage": {
			"command": "echo usage"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	ext, err := NewExternal(m)
	if err != nil {
		t.Fatal(err)
	}

	home, _ := os.UserHomeDir()
	var gotEnv []string
	run := stubRunner{exec: func(_ context.Context, command, _ string, extraEnv []string, _ time.Duration, _ int) (string, error) {
		gotEnv = extraEnv
		if command == "echo models" {
			return `{"source":"runner models","models":[{"id":"m1","name":"Model 1","efforts":["low","high"],"default":"low"}],"efforts":["low","high"]}`, nil
		}
		return `{"plan":"pro","groups":[{"windows":[{"label":"5-hour","used":42.26,"resets":"2026-12-05T20:00:00Z"}]}]}`, nil
	}}

	catalog, err := ext.ListModels(context.Background(), run, "~/bin/runner")
	if err != nil {
		t.Fatal(err)
	}
	wantProgram := "BBFLOW_PROGRAM=" + filepath.Join(home, "bin/runner")
	if !reflect.DeepEqual(gotEnv, []string{"BBFLOW_PLUGIN_API=1", "BBFLOW_PLUGIN_ID=acme/runner", wantProgram}) {
		t.Fatalf("unexpected env: %#v", gotEnv)
	}
	if len(catalog.Models) != 1 || catalog.Models[0].ID != "m1" || catalog.Type != "acme/runner" {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}

	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	report, err := ext.CheckUsage(context.Background(), run, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Plan != "pro" || len(report.Groups) != 1 || report.Groups[0].Windows[0].Used != 42.3 {
		t.Fatalf("unexpected usage report: %+v", report)
	}

	// Out-of-range used values must return an error instead of silently clamping.
	for _, bad := range []string{
		`{"groups":[{"windows":[{"label":"5-hour","used":4200}]}]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":-1}]}]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":100.1}]}]}`,
		`{"groups":[]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":10,"resets":"tomorrow"}]}]}`,
	} {
		badRun := stubRunner{exec: func(context.Context, string, string, []string, time.Duration, int) (string, error) {
			return bad, nil
		}}
		if _, err := ext.CheckUsage(context.Background(), badRun, "", now); err == nil {
			t.Errorf("CheckUsage accepted invalid report %s", bad)
		}
	}
}
