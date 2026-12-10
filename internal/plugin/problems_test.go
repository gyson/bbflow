package plugin

import (
	"reflect"
	"strings"
	"testing"
)

// texts returns the text of each error.
func texts(errs []error) []string {
	out := make([]string, len(errs))
	for i, err := range errs {
		out[i] = err.Error()
	}
	return out
}

// A manifest with several mistakes gives one error for each mistake, in the order of
// the checks. ValidateManifest and ParseManifest still give the first one.
func TestManifestErrorsReportsEachMistake(t *testing.T) {
	data := `{"apiVersion":2,"id":"Acme","name":" Acme","program":"acme",
"session":{"presetArgs":["it's"],"env":{"1BAD":"x","OK":"a\\b"},
"permissions":[{"value":"Safe","label":"Safe"},{"value":"safe","label":""}],
"inputs":[{"id":"ticket","label":"Ticket"},{"id":"ticket","label":"Again","flag":["--ticket"]}],
"startup":[{"expect":"(","send":"{input.ticket}","confirm":""},{"expect":"> ","send":"{message}","confirm":"ok"}]},
"models":{"source":"static","flag":["--model"],"items":[{"id":"fast","name":""},{"id":"fast","name":"Fast","efforts":["High"],"default":"low"}]},
"usage":{"command":"","format":"other"}}`
	want := []string{
		`unsupported plugin apiVersion 2; supported version is 1`,
		`external plugin ID "Acme" must use <namespace>/<name> in lowercase ASCII (at most 93 bytes)`,
		`plugin name: name must not start or end with a space`,
		`model "fast" name: name must be 1 to 200 characters without control characters`,
		`duplicate model id "fast"`,
		`model "fast" has invalid effort "High"`,
		`model "fast" default effort "low" is not in its efforts`,
		`models.flag must contain {model} exactly once`,
		`session.presetArgs: argument token "it's" cannot contain single quotes or backslashes`,
		`session.env: invalid variable name "1BAD"`,
		`session.env OK: argument token "a\\b" cannot contain single quotes or backslashes`,
		`invalid permission value "Safe"`,
		`permission "safe" label: name must be 1 to 200 characters without control characters`,
		`duplicate input id "ticket"`,
		`input "ticket" flag must contain {value} exactly once`,
		"session.startup[0] expect: error parsing regexp: missing closing ): `(`",
		`session.startup[0] confirm: the pattern must have 1 to 500 bytes`,
		`session.startup[1]: the step with {message} has no confirm`,
		`usage.command is required`,
		`usage.format must be "codex-usage", "claude-usage", or "agy-usage"`,
	}
	m, errs := CheckManifest([]byte(data))
	if got := texts(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !reflect.DeepEqual(m, Manifest{}) {
		t.Errorf("a manifest with errors gave the manifest %+v", m)
	}
	if _, err := ParseManifest([]byte(data)); err == nil || err.Error() != want[0] {
		t.Errorf("ParseManifest = %v, want the first error %q", err, want[0])
	}
}

// One mistake gives one error. A check that needs a part with an error is left out.
func TestManifestErrorsDoNotRepeatOneMistake(t *testing.T) {
	for name, c := range map[string]struct{ manifest, want string }{
		// The base command and the title command have this program.
		"program":         {`{"apiVersion":1,"id":"acme/one","name":"One","program":"a b","session":{},"title":{}}`, "a CLI path has at most 500"},
		"no program":      {`{"apiVersion":1,"id":"acme/one","name":"One","session":{}}`, "plugin program is required"},
		"preset token":    {`{"apiVersion":1,"id":"acme/one","name":"One","program":"one","session":{"presetArgs":["a\u0007"]}}`, "session.presetArgs: argument tokens must be valid UTF-8"},
		"title token":     {`{"apiVersion":1,"id":"acme/one","name":"One","program":"one","title":{"argsPrefix":["a\u0007"]}}`, "title.argsPrefix: argument tokens must be valid UTF-8"},
		"models in title": {`{"apiVersion":1,"id":"acme/one","name":"One","program":"one","title":{},"models":{"source":"static","flag":["{model}\u0007"],"items":[{"id":"fast","name":"Fast"}]}}`, "models.flag: argument tokens must be valid UTF-8"},
		// The step was meant to type the input, so the input needs no second error.
		"send of a step": {`{"apiVersion":1,"id":"acme/one","name":"One","program":"one","session":{"inputs":[{"id":"ticket","label":"Ticket"}],"startup":[{"expect":"ID:","send":"{input.ticket","confirm":"ok"}]}}`, "session.startup[0]: send must have one placeholder"},
		"repeated step":  {`{"apiVersion":1,"id":"acme/one","name":"One","program":"one","session":{"inputs":[{"id":"ticket","label":"Ticket","flag":["{value}"]}],"startup":[{"expect":"ID:","send":"{input.ticket}","confirm":"ok"},{"expect":"ID:","send":"{input.ticket}","confirm":"ok"}]}}`, `the flag of input "ticket" and a startup step both give its value`},
	} {
		_, errs := CheckManifest([]byte(c.manifest))
		got := texts(errs)
		if name == "repeated step" {
			// The second step has its own error, and the flag is reported once.
			if len(got) != 2 || !strings.Contains(got[0], c.want) || got[1] != "session.startup[1]: another step already types {input.ticket}" {
				t.Errorf("%s: errors %q", name, got)
			}
			continue
		}
		if len(got) != 1 || !strings.Contains(got[0], c.want) {
			t.Errorf("%s: errors %q, want one with %q", name, got, c.want)
		}
	}
}

// CheckManifest names each unknown field with its place, and it still checks the other
// fields. JSON that cannot be read gives one error.
func TestCheckManifestReportsEachUnknownField(t *testing.T) {
	data := `{"apiVersion":1,"id":"acme/typo","name":"Typo","program":"typo","verison":2,
"session":{"PresetArgs":["--tui"],"enviroment":{},"inputs":[{"id":"ticket","label":"Ticket","flag":["{value}"],"required":true}],
"startup":[{"expect":"ID:","send":"{input.ticket}","confirm":"ok","reject":"no"}],"env":{"unknown":"a variable name is not a field"}},
"models":{"source":"static","flag":["{model}"],"items":[{"id":"fast","name":"Fast"},{"id":"deep","name":"Deep","effort":"high"}]}}`
	want := []string{
		`models.items[1]: unknown field "effort"`,
		`session: unknown field "enviroment"`,
		`session.inputs[0]: unknown field "required"`,
		`session.startup[0]: unknown field "reject"`,
		`unknown field "verison"`,
		`the flag of input "ticket" and a startup step both give its value; declare one of them`,
	}
	// PresetArgs is no error: a field name matches without regard to case, as in
	// encoding/json. The names of the variables in env are not fields.
	if _, errs := CheckManifest([]byte(data)); !reflect.DeepEqual(texts(errs), want) {
		t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(texts(errs), "\n"), strings.Join(want, "\n"))
	}
	// ParseManifest rejects the same manifest, with its first unknown field.
	if _, err := ParseManifest([]byte(data)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Errorf("ParseManifest = %v", err)
	}
	for name, c := range map[string]struct{ data, want string }{
		"not JSON":    {`{"apiVersion":1,`, "parse plugin manifest: unexpected EOF"},
		"wrong type":  {`{"apiVersion":"1","id":"Acme","name":""}`, "parse plugin manifest: json: cannot unmarshal string"},
		"two objects": {`{"apiVersion":1,"id":"acme/two","name":"Two","program":"two","session":{}} {}`, "plugin manifest must contain one JSON object"},
		"too large":   {`{"name":"` + strings.Repeat("a", MaxManifestBytes) + `"}`, "plugin manifest exceeds"},
		"a list":      {`[]`, "parse plugin manifest: json: cannot unmarshal array"},
	} {
		_, errs := CheckManifest([]byte(c.data))
		if got := texts(errs); len(got) != 1 || !strings.Contains(got[0], c.want) {
			t.Errorf("%s: errors %q, want one with %q", name, got, c.want)
		}
		if _, err := ParseManifest([]byte(c.data)); err == nil || err.Error() != errs[0].Error() {
			t.Errorf("%s: ParseManifest = %v, want %v", name, err, errs[0])
		}
	}
	valid := `{"apiVersion":1,"id":"acme/valid","name":"Valid","program":"valid","session":{}}`
	m, errs := CheckManifest([]byte(valid))
	if parsed, err := ParseManifest([]byte(valid)); len(errs) != 0 || err != nil || !reflect.DeepEqual(m, parsed) {
		t.Errorf("a valid manifest: %+v, %v; ParseManifest %+v, %v", m, errs, parsed, err)
	}
}
