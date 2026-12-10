package plugin

import (
	"context"
	"encoding/json"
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
	for _, reserved := range []ID{"", "custom", "shell", "none", "Codex", "acme/codex", "-codex"} {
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
	// Minimal session-only, title-only, and session+title external manifests are all valid.
	validCases := []string{
		`{"apiVersion":1,"id":"acme/session-only","name":"Session Only","program":"minimal","session":{}}`,
		`{"apiVersion":1,"id":"acme/title-only","name":"Title Only","program":"/usr/local/bin/titler","title":{"argsPrefix":["--short"]}}`,
		`{"apiVersion":1,"id":"acme/both","name":"Both","program":"both","session":{"presetArgs":["-i"]},"title":{"name":"Both Short","argsPrefix":["-p"],"argsSuffix":["-"],"defaultModel":"m1"},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m1","name":"M1"}]}}`,
		`{"apiVersion":1,"id":"acme/suffix","name":"Suffix","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M"}],"effort":{"style":"model-suffix"}}}`,
	}
	for _, body := range validCases {
		if _, err := ParseManifest([]byte(body)); err != nil {
			t.Fatalf("valid manifest %s failed: %v", body, err)
		}
	}

	// Unknown fields and invalid capability combinations are rejected.
	badCases := map[string]string{
		"no capability":    `{"apiVersion":1,"id":"acme/x","name":"X","program":"x"}`,
		"unknown field":    `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"permission":[]}`,
		"bad version":      `{"apiVersion":2,"id":"acme/x","name":"X","program":"x","session":{}}`,
		"bare id":          `{"apiVersion":1,"id":"codex","name":"X","program":"x","session":{}}`,
		"reserved ns":      `{"apiVersion":1,"id":"bbflow/x","name":"X","program":"x","session":{}}`,
		"trailing json":    `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{}} {}`,
		"empty static":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[]}}`,
		"missing cmd":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"command","flag":["--model","{model}"]}}`,
		"bad quote":        `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"presetArgs":["it's"]}}`,
		"bad backslash":    `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"presetArgs":["a\\b"]}}`,
		"bad title quote":  `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","title":{"argsPrefix":["it's"]}}`,
		"title bad model":  `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","title":{"defaultModel":"m1"}}`,
		"usage title-only": `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","title":{},"usage":{"command":"echo ok"}}`,
		"bad program":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"x; id","session":{}}`,
		"rel program":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"./x","session":{}}`,
		"suffix flag":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M"}],"effort":{"style":"model-suffix","flag":["--effort","{effort}"]}}}`,
		"empty usage":      `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"usage":{}}`,
		"bad first":        `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"firstMessage":{"style":"positional"}}}`,
		"bad flag":         `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"firstMessage":{"style":"flag-equals","flag":"prompt"}}}`,
		"spaced name":      `{"apiVersion":1,"id":"acme/x","name":"  X  ","program":"x","session":{}}`,
		"spaced title":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","title":{"name":"X "}}`,
		"spaced label":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"permissions":[{"value":"ask","label":" Ask","args":[]}]}}`,
		"spaced model":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M "}]}}`,
		"effort twice":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M","efforts":["low","low"]}]}}`,
		"choice twice":     `{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M"}],"effort":{"style":"separate","flag":["--effort","{effort}"],"defaultChoices":["high","high"]}}}`,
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
		"--no-alt-screen":             "--no-alt-screen",
		"model_reasoning_effort=high": "model_reasoning_effort=high",
		"":                            `""`,
		"hello world":                 "'hello world'",
		"~/dir":                       "'~/dir'",
		"name=~/x":                    "'name=~/x'",
		"=word":                       "'=word'",
		"a$b":                         "'a$b'",
		"a;b":                         "'a;b'",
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
		"session": {
			"presetArgs": ["--flag", "name=~/x"],
			"permissions": [
				{"value": "read-only", "label": "Read Only", "args": ["--mode", "read only"]}
			],
			"firstMessage": {"style": "flag-equals", "flag": "--prompt"}
		},
		"title": {
			"argsPrefix": ["title", "--no-tools"],
			"argsSuffix": ["-"],
			"defaultModel": "m1",
			"defaultEffort": "low"
		},
		"models": {
			"source": "static",
			"flag": ["--model", "{model}"],
			"items": [{"id": "m1", "name": "M1", "efforts": ["low", "high"], "default": "low"}],
			"effort": {"style": "separate", "flag": ["--effort", "{effort}"], "defaultChoices": ["low", "high"]}
		}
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
	if withMsg := WithMessage(m, full, "'/tmp/msg.txt'"); withMsg != full+` --prompt="$(cat '/tmp/msg.txt')"` {
		t.Fatalf("WithMessage = %q", withMsg)
	}
	if titleCmd := TitleCommand(m, "/opt/demo", "m1", "high"); titleCmd != "/opt/demo title --no-tools --model m1 --effort high -" {
		t.Fatalf("TitleCommand = %q", titleCmd)
	}

	// Title-only plugin ignores any path argument and keeps manifest.Program.
	titleOnly, err := ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/titler",
		"name": "Titler",
		"program": "/usr/local/bin/titler",
		"title": {"argsPrefix": ["--once"]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if cmd := TitleCommand(titleOnly, "/other/bin", "", ""); cmd != "/usr/local/bin/titler --once" {
		t.Fatalf("title-only TitleCommand = %q", cmd)
	}
}

func TestTitlePrompt(t *testing.T) {
	manifest := func(title string) string {
		return `{"apiVersion":1,"id":"acme/puppy","name":"Puppy","program":"puppy","session":{},` +
			`"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"gpt-6-luna","name":"Luna"}],` +
			`"effort":{"style":"separate","flag":["--effort","{effort}"],"defaultChoices":["low"]}},"title":` + title + `}`
	}
	for name, c := range map[string]struct{ title, want string }{
		"flag-equals": {
			`{"argsPrefix":["--no-tools"],"argsSuffix":["--quiet"],"prompt":{"style":"flag-equals","flag":"--prompt"},"defaultModel":"gpt-6-luna"}`,
			`/opt/puppy --no-tools --model gpt-6-luna --effort low --quiet --prompt="$(cat)"`,
		},
		"positional-after-dash": {
			`{"argsPrefix":["run"],"argsSuffix":["--quiet"],"prompt":{"style":"positional-after-dash"}}`,
			`/opt/puppy run --model gpt-6-luna --effort low --quiet -- "$(cat)"`,
		},
	} {
		m, err := ParseManifest([]byte(manifest(c.title)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := TitleCommand(m, "/opt/puppy", "gpt-6-luna", "low"); got != c.want {
			t.Errorf("%s: TitleCommand = %q, want %q", name, got, c.want)
		}
		if !Describe(NewExternal(m)).TitleInArguments {
			t.Errorf("%s: titleInArguments is false", name)
		}
	}

	for name, c := range map[string]struct{ title, want string }{
		"bad flag":        {`{"prompt":{"style":"flag-equals","flag":"prompt"}}`, "title.prompt.flag"},
		"no flag":         {`{"prompt":{"style":"flag-equals"}}`, "title.prompt.flag"},
		"flag positional": {`{"prompt":{"style":"positional-after-dash","flag":"--prompt"}}`, "title.prompt.flag"},
		"unknown style":   {`{"prompt":{"style":"positional"}}`, "title.prompt.style"},
		"unknown field":   {`{"prompt":{"style":"positional-after-dash","quote":true}}`, "quote"},
	} {
		_, err := ParseManifest([]byte(manifest(c.title)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one that names %s", name, err, c.want)
		}
	}

	// Without title.prompt, the request stays on standard input only.
	m, err := ParseManifest([]byte(manifest(`{"argsPrefix":["--no-tools"]}`)))
	if err != nil {
		t.Fatal(err)
	}
	if got := TitleCommand(m, "", "", ""); got != "puppy --no-tools" {
		t.Errorf("TitleCommand = %q", got)
	}
	if Describe(NewExternal(m)).TitleInArguments {
		t.Error("titleInArguments is true without title.prompt")
	}
}

func TestInputs(t *testing.T) {
	manifest := func(inputs string) string {
		return `{"apiVersion":1,"id":"acme/ticket","name":"Ticket","program":"ticket","session":{` +
			`"permissions":[{"value":"auto","label":"Auto","args":["--auto"]}],` +
			`"firstMessage":{"style":"positional-after-dash"},"inputs":` + inputs + `},` +
			`"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m1","name":"M1"}]}}`
	}
	m, err := ParseManifest([]byte(manifest(`[{"id":"issue","label":"Issue","flag":["--issue","{value}"]},{"id":"env","label":"Target","flag":["--target={value}"]}]`)))
	if err != nil {
		t.Fatal(err)
	}
	values := map[InputID]string{"issue": "XYZABCD-123", "env": "stage.eu"}
	command := WithInputs(m, BuildCommand(m, "ticket", "m1", "", "auto"), values)
	if want := "ticket --model m1 --auto --issue XYZABCD-123 --target=stage.eu"; command != want {
		t.Fatalf("WithInputs = %q, want %q", command, want)
	}
	if got := WithMessage(m, command, "'/tmp/msg.txt'"); got != command+` -- "$(cat '/tmp/msg.txt')"` {
		t.Fatalf("WithMessage after the inputs = %q", got)
	}
	if got := WithInputs(m, "ticket ", map[InputID]string{"env": "prod"}); got != "ticket --target=prod" {
		t.Fatalf("an input without a value added a flag: %q", got)
	}
	if got := WithInputs(m, "ticket", nil); got != "ticket" {
		t.Fatalf("WithInputs without values = %q", got)
	}
	d := Describe(NewExternal(m))
	if !reflect.DeepEqual(d.Inputs, []InputDescriptor{{ID: "issue", Label: "Issue"}, {ID: "env", Label: "Target"}}) {
		t.Fatalf("descriptor inputs = %+v", d.Inputs)
	}
	if data, _ := json.Marshal(d); strings.Contains(string(data), "{value}") {
		t.Fatal("the descriptor shows the flag of an input", string(data))
	}
	if positional, err := ParseManifest([]byte(manifest(`[{"id":"issue","label":"Issue","flag":["{value}"]}]`))); err != nil {
		t.Fatal(err)
	} else if got := WithInputs(positional, "ticket", map[InputID]string{"issue": "XYZABCD-1"}); got != "ticket XYZABCD-1" {
		t.Fatalf("positional input = %q", got)
	}

	if err := ValidateInputs(m, values, true); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInputs(m, map[InputID]string{"issue": "XYZABCD-123"}, false); err != nil {
		t.Fatal("a draft can save without each input:", err)
	}
	for name, c := range map[string]struct {
		values   map[InputID]string
		complete bool
		want     string
	}{
		"missing":      {map[InputID]string{"issue": "XYZABCD-123"}, true, "enter Target before you start Ticket"},
		"empty":        {map[InputID]string{"issue": "XYZABCD-123", "env": ""}, true, "enter Target"},
		"unknown":      {map[InputID]string{"other": "x"}, false, `Ticket has no input "other"`},
		"space":        {map[InputID]string{"issue": "XYZ 1"}, false, "Issue has at most 200"},
		"shell":        {map[InputID]string{"issue": "$(id)"}, false, "Issue has at most 200"},
		"leading dash": {map[InputID]string{"issue": "-rf"}, false, "Issue has at most 200"},
		"quote":        {map[InputID]string{"issue": "a'b"}, false, "Issue has at most 200"},
		"too long":     {map[InputID]string{"issue": strings.Repeat("a", 201)}, false, "Issue has at most 200"},
		"no session":   {map[InputID]string{"issue": "x"}, false, "has no input"},
	} {
		target := m
		if name == "no session" {
			target.Session = nil
		}
		if err := ValidateInputs(target, c.values, c.complete); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}

	for name, c := range map[string]struct{ inputs, want string }{
		"bad id":         {`[{"id":"Issue","label":"Issue","flag":["--issue","{value}"]}]`, `invalid input id "Issue"`},
		"duplicate":      {`[{"id":"issue","label":"Issue","flag":["{value}"]},{"id":"issue","label":"Other","flag":["{value}"]}]`, `duplicate input id "issue"`},
		"no label":       {`[{"id":"issue","label":"","flag":["{value}"]}]`, `input "issue" label`},
		"no flag":        {`[{"id":"issue","label":"Issue"}]`, `input "issue" flag is required`},
		"no placeholder": {`[{"id":"issue","label":"Issue","flag":["--issue"]}]`, `input "issue" flag must contain {value} exactly once`},
		"two values":     {`[{"id":"issue","label":"Issue","flag":["{value}","{value}"]}]`, `exactly once`},
		"quote in flag":  {`[{"id":"issue","label":"Issue","flag":["--issue='{value}'"]}]`, "single quotes"},
		"unknown field":  {`[{"id":"issue","label":"Issue","flag":["{value}"],"required":true}]`, `unknown field "required"`},
		"too many":       {`[` + strings.TrimSuffix(strings.Repeat(`{"id":"a","label":"A","flag":["{value}"]},`, MaxInputs+1), ",") + `]`, "at most 8 inputs"},
	} {
		_, err := ParseManifest([]byte(manifest(c.inputs)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
}

type stubRunner struct {
	exec  func(ctx context.Context, command string, extraEnv []string, timeout time.Duration, limit int) (string, error)
	until func(command, input string, done func([]byte) bool, extraEnv []string) (string, error)
}

func (s stubRunner) Exec(ctx context.Context, command string, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	return s.exec(ctx, command, extraEnv, timeout, limit)
}

func (s stubRunner) ExecUntil(_ context.Context, command, input string, done func([]byte) bool, extraEnv []string, _ time.Duration, _ int) (string, error) {
	return s.until(command, input, done, extraEnv)
}

func TestExternalCommandsAndValidation(t *testing.T) {
	m, err := ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/runner",
		"name": "Runner",
		"program": "runner",
		"session": {},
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
	ext := NewExternal(m)

	home, _ := os.UserHomeDir()
	var gotEnv []string
	run := stubRunner{exec: func(_ context.Context, command string, extraEnv []string, _ time.Duration, _ int) (string, error) {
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

	report, err := ext.CheckUsage(context.Background(), run, "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Plan != "pro" || len(report.Groups) != 1 || report.Groups[0].Windows[0].Used != 42.3 {
		t.Fatalf("unexpected usage report: %+v", report)
	}

	// An explicit 0 is valid.
	zeroRun := stubRunner{exec: func(context.Context, string, []string, time.Duration, int) (string, error) {
		return `{"groups":[{"windows":[{"label":"Weekly","used":0}]}]}`, nil
	}}
	if report, err := ext.CheckUsage(context.Background(), zeroRun, ""); err != nil || report.Groups[0].Windows[0].Used != 0 {
		t.Fatalf("used 0: %+v %v", report, err)
	}

	// Out-of-range used values must return an error instead of silently clamping. A
	// window without a number in used would show all of its limit left.
	for _, bad := range []string{
		`{"groups":[{"windows":[{"label":"Weekly"}]}]}`,
		`{"groups":[{"windows":[{"label":"Weekly","used":null}]}]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":4200}]}]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":-1}]}]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":100.1}]}]}`,
		`{"groups":[]}`,
		`{"groups":[{"windows":[{"label":"5-hour","used":10,"resets":"tomorrow"}]}]}`,
	} {
		badRun := stubRunner{exec: func(context.Context, string, []string, time.Duration, int) (string, error) {
			return bad, nil
		}}
		if _, err := ext.CheckUsage(context.Background(), badRun, ""); err == nil {
			t.Errorf("CheckUsage accepted invalid report %s", bad)
		}
	}
}

// The clients read the efforts of each model, so a model list always has the key.
func TestModelListsAlwaysHaveEfforts(t *testing.T) {
	m := Manifest{
		APIVersion: CurrentAPIVersion, ID: "acme/static", Name: "Static", Program: "static", Session: &SessionSpec{},
		Models: &ModelSpec{Source: SourceStatic, Flag: []string{"--model", "{model}"}, Items: []ModelItem{{ID: "m1", Name: "M1"}}},
	}
	catalog, err := json.Marshal(StaticCatalog(m))
	if err != nil || !strings.Contains(string(catalog), `{"id":"m1","name":"M1","efforts":[]}`) {
		t.Fatalf("static list %s %v", catalog, err)
	}
	listed, err := ValidateCatalog(Catalog{Models: []Model{{ID: "m2"}}})
	if err != nil {
		t.Fatal(err)
	}
	if catalog, err = json.Marshal(listed); err != nil || !strings.Contains(string(catalog), `{"id":"m2","name":"m2","efforts":[]}`) {
		t.Fatalf("command list %s %v", catalog, err)
	}
}

// A CLI path can have ~ in a folder name, as before format 30. The shell expands only a ~
// at the start of a word.
func TestValidPathAcceptsATildeInAFolderName(t *testing.T) {
	for _, path := range []string{"/opt/tools~old/claude", "~/bin/claude", "claude"} {
		if err := ValidPath(path); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
	for _, path := range []string{"bin/claude", "/a b/claude", "$HOME/claude"} {
		if err := ValidPath(path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}

// A chat needs its arguments, a first message, one {id} in the resume options, and the
// token {folder} once in the handoff options. Each token follows the rules of the other
// argument lists. Its message spec follows the rules of a first message.
func TestChatSpecIsChecked(t *testing.T) {
	base := func() Manifest {
		return Manifest{
			APIVersion: CurrentAPIVersion, ID: "acme/chat", Name: "Chat", Program: "chat",
			Session: &SessionSpec{
				FirstMessage: &MessageArgSpec{Style: MessageArgPositionalAfterDash},
				Chat:         &ChatSpec{Args: []string{"-p"}, Resume: []string{"--resume", "{id}"}, Handoff: []string{"--add-dir", "{folder}"}},
			},
		}
	}
	if err := ValidateManifest(base(), OriginExternal); err != nil {
		t.Fatalf("a valid chat: %v", err)
	}
	for name, change := range map[string]func(*Manifest){
		"no first message":         func(m *Manifest) { m.Session.FirstMessage = nil },
		"no arguments":             func(m *Manifest) { m.Session.Chat.Args = nil },
		"no id in resume":          func(m *Manifest) { m.Session.Chat.Resume = []string{"--resume"} },
		"two ids in resume":        func(m *Manifest) { m.Session.Chat.Resume = []string{"{id}", "{id}"} },
		"no folder in handoff":     func(m *Manifest) { m.Session.Chat.Handoff = []string{"--add-dir"} },
		"flag-equals without flag": func(m *Manifest) { m.Session.Chat.Message = &MessageArgSpec{Style: MessageArgFlagEquals} },
		"quote in args":            func(m *Manifest) { m.Session.Chat.Args = []string{"-p", "it's"} },
		"quote in resume":          func(m *Manifest) { m.Session.Chat.Resume = []string{"--resume", "'{id}'; id"} },
		"backslash in handoff":     func(m *Manifest) { m.Session.Chat.Handoff = []string{`--add-dir\`, "{folder}"} },
		"folder inside a token":    func(m *Manifest) { m.Session.Chat.Handoff = []string{"--add-dir={folder}"} },
	} {
		m := base()
		chat := *m.Session.Chat
		m.Session.Chat = &chat
		change(&m)
		if err := ValidateManifest(m, OriginExternal); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
