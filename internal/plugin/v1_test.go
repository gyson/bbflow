package plugin

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A manifest of apiVersion 1 with each field of that format. ParseManifest must read it
// as this manifest of the current format.
const (
	version1Manifest = `{
		"apiVersion": 1,
		"id": "acme/ticket",
		"name": "Ticket Agent",
		"program": "ticket-agent",
		"session": {
			"presetArgs": ["--tui"],
			"permissions": [
				{"value": "ask", "label": "Ask first", "args": ["--approval", "ask"]},
				{"value": "default", "label": "Default"}
			],
			"firstMessage": {"style": "positional-after-dash"},
			"inputs": [{"id": "issue", "label": "Issue", "flag": ["--issue", "{value}"]}],
			"chat": {
				"args": ["run", "--json"],
				"resume": ["--resume", "{id}"],
				"handoff": ["--add-dir", "{folder}"],
				"message": {"style": "flag-equals", "flag": "--print"}
			}
		},
		"title": {
			"name": "Ticket",
			"argsPrefix": ["title"],
			"argsSuffix": ["-"],
			"prompt": {"style": "flag-equals", "flag": "--prompt"},
			"defaultModel": "deep",
			"defaultEffort": "low"
		},
		"models": {
			"source": "static",
			"flag": ["--model", "{model}"],
			"items": [{"id": "deep", "name": "Deep", "efforts": ["low", "high"], "default": "low"}],
			"effort": {"style": "separate", "flag": ["--effort", "{effort}"], "defaultChoices": ["low", "high"]}
		},
		"usage": {"command": "ticket-agent usage"}
	}`
	currentManifest = `{
		"apiVersion": 2,
		"id": "acme/ticket",
		"name": "Ticket Agent",
		"program": "ticket-agent",
		"models": {
			"source": "static",
			"items": [{"id": "deep", "name": "Deep", "efforts": ["low", "high"], "default": "low"}],
			"efforts": ["low", "high"]
		},
		"permissions": [{"id": "ask", "label": "Ask first"}, {"id": "default", "label": "Default"}],
		"inputs": [{"id": "issue", "label": "Issue"}],
		"terminal": {
			"args": ["--tui"],
			"model": {"args": ["--model", "{model}"]},
			"effort": {"style": "separate", "args": ["--effort", "{effort}"]},
			"permissions": {"ask": {"args": ["--approval", "ask"]}, "default": {}},
			"inputs": {"issue": {"args": ["--issue", "{value}"]}},
			"message": {"style": "positional-after-dash"}
		},
		"chat": {
			"args": ["--tui"],
			"model": {"args": ["--model", "{model}"]},
			"effort": {"style": "separate", "args": ["--effort", "{effort}"]},
			"permissions": {"ask": {"args": ["--approval", "ask"]}, "default": {}},
			"inputs": {"issue": {"args": ["--issue", "{value}"]}},
			"argsSuffix": ["run", "--json"],
			"message": {"style": "flag-equals", "flag": "--print"},
			"resume": ["--resume", "{id}"],
			"handoff": ["--add-dir", "{folder}"]
		},
		"title": {
			"name": "Ticket",
			"args": ["title"],
			"model": {"args": ["--model", "{model}"]},
			"effort": {"style": "separate", "args": ["--effort", "{effort}"]},
			"argsSuffix": ["-"],
			"message": {"style": "flag-equals", "flag": "--prompt"},
			"defaultModel": "deep",
			"defaultEffort": "low"
		},
		"usage": {"command": "ticket-agent usage"}
	}`
)

// A manifest of apiVersion 1 reads as the manifest of the current format with the same
// commands, from a file and from the saved settings.
func TestVersion1ManifestReadsAsTheCurrentFormat(t *testing.T) {
	want, err := ParseManifest([]byte(currentManifest))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseManifest([]byte(version1Manifest))
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, got, want) {
		t.Fatalf("a version 1 file reads as\n%s\nwant\n%s", marshal(t, got), marshal(t, want))
	}
	// The saved settings hold a manifest as JSON. A save writes the current format.
	var saved Manifest
	if err := json.Unmarshal([]byte(version1Manifest), &saved); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, saved, want) || saved.APIVersion != CurrentAPIVersion {
		t.Fatalf("a saved version 1 manifest reads as\n%s", marshal(t, saved))
	}
	if strings.Contains(marshal(t, saved), "presetArgs") || !strings.Contains(marshal(t, saved), `"apiVersion":2`) {
		t.Fatalf("a save keeps the version 1 format: %s", marshal(t, saved))
	}

	// The commands have the text that version 1 built: the options of the choices follow
	// session.presetArgs, and chat.args follow the options.
	inputs := map[InputID]string{"issue": "XYZABCD-123"}
	terminal := WithChoices(got, ModeTerminal, BaseCommand(got, ModeTerminal, ""), "deep", "high", "ask", inputs)
	if want := "ticket-agent --tui --model deep --effort high --approval ask --issue XYZABCD-123"; terminal != want {
		t.Fatalf("terminal command = %q, want %q", terminal, want)
	}
	if got := WithMessage(got, ModeTerminal, terminal, "'/tmp/m'"); got != terminal+` -- "$(cat '/tmp/m')"` {
		t.Fatalf("first message = %q", got)
	}
	chat := WithChat(got, WithChoices(got, ModeChat, BaseCommand(got, ModeChat, ""), "deep", "high", "ask", inputs), "abc", "")
	if want := terminal + " run --json --resume abc"; chat != want {
		t.Fatalf("chat command = %q, want %q", chat, want)
	}
	if got := WithMessage(got, ModeChat, chat, "'/tmp/m'"); got != chat+` --print="$(cat '/tmp/m')"` {
		t.Fatalf("chat message = %q", got)
	}
	if got := TitleCommand(got, "", "deep", "low"); got != `ticket-agent title --model deep --effort low - --prompt="$(cat)"` {
		t.Fatalf("title command = %q", got)
	}
}

// Without chat.message, a chat turn of version 1 took its message as session.firstMessage
// does.
func TestVersion1ChatTakesTheFirstMessageStyle(t *testing.T) {
	m, err := ParseManifest([]byte(`{"apiVersion":1,"id":"acme/chat","name":"Chat","program":"chat","session":{` +
		`"firstMessage":{"style":"flag-equals","flag":"--prompt"},"chat":{"args":["-p"],"resume":["--resume","{id}"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Chat == nil || m.Chat.Message == nil || *m.Chat.Message != *m.Terminal.Message {
		t.Fatalf("chat = %+v", m.Chat)
	}
}

// A version 1 file keeps the checks of its format: unknown fields, trailing content, and
// the rules of the manifest.
func TestVersion1ManifestIsChecked(t *testing.T) {
	head := `{"apiVersion":1,"id":"acme/x","name":"X","program":"x",`
	for name, c := range map[string]struct{ body, want string }{
		"unknown field":     {head + `"session":{},"permission":[]}`, `unknown field "permission"`},
		"current field":     {head + `"terminal":{}}`, `unknown field "terminal"`},
		"trailing json":     {head + `"session":{}} {}`, "one JSON object"},
		"no capability":     {`{"apiVersion":1,"id":"acme/x","name":"X","program":"x"}`, "terminal, title, or both"},
		"usage title-only":  {head + `"title":{},"usage":{"command":"echo ok"}}`, "usage requires terminal"},
		"no model flag":     {head + `"session":{},"models":{"source":"static","items":[{"id":"m","name":"M"}]}}`, "terminal.model.args is required"},
		"suffix flag":       {head + `"session":{},"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"m","name":"M"}],"effort":{"style":"model-suffix","flag":["--effort","{effort}"]}}}`, "model-suffix effort cannot define args"},
		"no input flag":     {head + `"session":{"inputs":[{"id":"issue","label":"Issue"}]}}`, `terminal.inputs "issue" args is required`},
		"chat no message":   {head + `"session":{"chat":{"args":["-p"],"resume":["{id}"]}}}`, "session.chat requires session.firstMessage"},
		"chat no arguments": {head + `"session":{"firstMessage":{"style":"positional-after-dash"},"chat":{"resume":["{id}"]}}}`, "session.chat.args is required"},
		// The terminal arguments and the chat message of a converted chat do not hide
		// these rules.
		"chat with preset arguments": {head + `"session":{"presetArgs":["terminal"],"firstMessage":{"style":"positional-after-dash"},"chat":{"resume":["{id}"]}}}`, "session.chat.args is required"},
		"chat with its own message":  {head + `"session":{"chat":{"args":["-p"],"resume":["{id}"],"message":{"style":"positional-after-dash"}}}}`, "session.chat requires session.firstMessage"},
		"bad quote":                  {head + `"session":{"presetArgs":["it's"]}}`, "single quotes"},
		"permission twice":           {head + `"session":{"permissions":[{"value":"a","label":"A"},{"value":"a","label":"B"}]}}`, `duplicate permission id "a"`},
	} {
		_, err := ParseManifest([]byte(c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
	// The full check reports the rules of version 1 with the other errors, also the other
	// errors of the chat. The rules of the current format do not report the missing
	// message and arguments again.
	check := func(data string, want ...string) {
		t.Helper()
		_, errs := CheckManifest([]byte(data))
		var got []string
		for _, err := range errs {
			got = append(got, err.Error())
		}
		if !slices.Equal(got, want) {
			t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	check(`{"apiVersion":1,"id":"Bad ID","name":"","program":"","session":{"chat":{}}}`,
		`external plugin ID "Bad ID" must use <namespace>/<name> in lowercase ASCII (at most 93 bytes)`,
		"plugin name: name must be 1 to 200 characters without control characters",
		"session.chat requires session.firstMessage", "session.chat.args is required",
		"plugin program is required", "chat.resume must contain {id} once")
	check(`{"apiVersion":1,"id":"acme/x","name":"X","program":"x","session":{"firstMessage":{"style":"positional-after-dash"},`+
		`"chat":{"resume":["--resume"],"handoff":["--allow"],"message":{"style":"unsupported"}}}}`,
		"session.chat.args is required",
		`chat.message.style must be "positional-after-dash" or "flag-equals"`,
		"chat.resume must contain {id} once", "chat.handoff must contain the token {folder} once")
}

func marshal(t *testing.T, m Manifest) string {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// sameJSON tells that two manifests save as the same JSON. An empty list and no list are
// the same in a saved manifest.
func sameJSON(t *testing.T, a, b Manifest) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(marshal(t, a)), &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(marshal(t, b)), &y); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}
