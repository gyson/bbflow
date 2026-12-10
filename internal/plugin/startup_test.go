package plugin

import (
	"strings"
	"testing"
)

// stepsManifest returns a manifest of a CLI that asks for a ticket and takes its model
// and its first message at its prompt. session and rest are JSON fields of the session
// and of the manifest.
func stepsManifest(session, rest string) string {
	if rest != "" {
		rest = "," + rest
	}
	return `{"apiVersion":1,"id":"acme/steps","name":"Steps","program":"steps","session":{` + session + `}` + rest + `}`
}

const (
	ticketInput = `"inputs":[{"id":"ticket","label":"Ticket"}]`
	ticketStep  = `{"expect":"Ticket ID:","send":"{input.ticket}","confirm":"Tracking ticket: {input.ticket}\\s"}`
	modelStep   = `{"expect":"> Type","send":"/model {model}","confirm":"Model selected: {model}\\s"}`
	messageStep = `{"expect":"> Type","send":"{message}"}`
	fastModels  = `"models":{"source":"static","items":[{"id":"fast","name":"Fast"},{"id":"v1.5","name":"Version 1.5"}]}`
)

func TestStartupStepsOfAManifest(t *testing.T) {
	m, err := ParseManifest([]byte(stepsManifest(ticketInput+`,"startup":[`+ticketStep+`,`+modelStep+`,`+messageStep+`]`, fastModels)))
	if err != nil {
		t.Fatal(err)
	}
	if !TakesFirstMessage(m) {
		t.Error("a manifest with a message step takes no first message")
	}
	if d := Describe(NewExternal(m)); !d.FirstMessage || !d.MessageStep || !d.StartupSteps {
		t.Errorf("descriptor = %+v; want firstMessage, messageStep, and startupSteps", d)
	}
	// The command has no option for the model or the input, because steps type them.
	if got := WithInputs(m, BuildCommand(m, BaseCommand(m, ""), "fast", "", ""), map[InputID]string{"ticket": "ABC-1"}); got != "steps" {
		t.Errorf("startup command = %q; want steps", got)
	}
	steps, err := StartupSteps(m, "v1.5", "", map[InputID]string{"ticket": "ABC-1"}, true)
	if err != nil || len(steps) != 3 {
		t.Fatalf("StartupSteps = %+v, %v", steps, err)
	}
	if steps[0].Kind != StepInput || steps[0].Label != "Ticket" || steps[0].Line != "ABC-1" || !steps[0].Confirm.MatchString("Tracking ticket: ABC-1\n") {
		t.Errorf("input step = %+v", steps[0])
	}
	// The value is literal text in the confirmation, so its dot matches only a dot.
	if steps[1].Kind != StepModel || steps[1].Line != "/model v1.5" || !steps[1].Confirm.MatchString("Model selected: v1.5\n") || steps[1].Confirm.MatchString("Model selected: v1x5\n") {
		t.Errorf("model step = %+v", steps[1])
	}
	if steps[2].Kind != StepMessage || steps[2].Label != "the message" || steps[2].Line != "" || steps[2].Confirm != nil {
		t.Errorf("message step = %+v", steps[2])
	}
	// A step without a value is left out.
	steps, err = StartupSteps(m, "", "", map[InputID]string{"ticket": "ABC-1"}, false)
	if err != nil || len(steps) != 1 || steps[0].Kind != StepInput {
		t.Errorf("steps without a model and a message = %+v, %v", steps, err)
	}

	// With the model-suffix style, the step types the model with its effort.
	suffix, err := ParseManifest([]byte(stepsManifest(`"startup":[`+modelStep+`]`,
		`"models":{"source":"static","items":[{"id":"fast","name":"Fast","efforts":["high"]}],"effort":{"style":"model-suffix"}}`)))
	if err != nil {
		t.Fatal(err)
	}
	if steps, err = StartupSteps(suffix, "fast", "high", nil, false); err != nil || len(steps) != 1 || steps[0].Line != "/model fast-high" {
		t.Errorf("model step with an effort = %+v, %v", steps, err)
	}
	// A manifest without steps has none, and it takes no first message.
	plain, err := ParseManifest([]byte(stepsManifest("", "")))
	if err != nil {
		t.Fatal(err)
	}
	if steps, err = StartupSteps(plain, "", "", nil, true); err != nil || steps != nil || TakesFirstMessage(plain) {
		t.Errorf("steps of a manifest without steps = %+v, %v", steps, err)
	}
}

func TestStartupStepRules(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(ticketStep+",", MaxSteps+1), ",")
	for name, c := range map[string]struct{ session, rest, want string }{
		"too many":             {ticketInput + `,"startup":[` + many + `]`, "", "at most 8 steps"},
		"no expect":            {ticketInput + `,"startup":[{"send":"{input.ticket}","confirm":"ok"}]`, "", "session.startup[0] expect: the pattern must have 1 to 500 bytes"},
		"bad expect":           {ticketInput + `,"startup":[{"expect":"(","send":"{input.ticket}","confirm":"ok"}]`, "", "session.startup[0] expect: error parsing regexp"},
		"empty match":          {ticketInput + `,"startup":[{"expect":"x*","send":"{input.ticket}","confirm":"ok"}]`, "", "must not match empty text"},
		"long expect":          {ticketInput + `,"startup":[{"expect":"` + strings.Repeat("a", MaxPatternBytes+1) + `","send":"{input.ticket}","confirm":"ok"}]`, "", "1 to 500 bytes"},
		"fixed answer":         {`"startup":[{"expect":"Trust this folder\\?","send":"y","confirm":"ok"}]`, "", "send must have one placeholder"},
		"two placeholders":     {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket} {model}","confirm":"ok"}]`, fastModels, "send must have one placeholder"},
		"other brace":          {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket} {x}","confirm":"ok"}]`, "", "send must have one placeholder"},
		"unknown placeholder":  {`"startup":[{"expect":"a","send":"{effort}","confirm":"ok"}]`, "", "send must have one placeholder"},
		"control character":    {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket}\u001b","confirm":"ok"}]`, "", "without control characters"},
		"message with text":    {`"startup":[{"expect":"a","send":"say {message}"}]`, "", "send with {message} must have no other text"},
		"message not last":     {ticketInput + `,"startup":[` + messageStep + `,` + ticketStep + `]`, "", "must be the last step"},
		"message with confirm": {`"startup":[{"expect":"a","send":"{message}","confirm":"ok"}]`, "", "has no confirm"},
		"two message ways":     {`"firstMessage":{"style":"positional-after-dash"},"startup":[` + messageStep + `]`, "", "both give the first message"},
		"model without models": {`"startup":[` + modelStep + `]`, "", "{model} needs models"},
		"two model ways":       {`"startup":[` + modelStep + `]`, `"models":{"source":"static","flag":["--model","{model}"],"items":[{"id":"fast","name":"Fast"}]}`, "both give the model"},
		"no model way":         {``, fastModels, "models needs models.flag or a startup step"},
		"title without flag":   {`"startup":[` + modelStep + `]`, fastModels + `,"title":{}`, "a plugin with title needs models.flag"},
		"unknown input":        {`"startup":[` + ticketStep + `]`, "", `session.inputs has no input "ticket"`},
		"two input ways":       {`"inputs":[{"id":"ticket","label":"Ticket","flag":["--ticket","{value}"]}],"startup":[` + ticketStep + `]`, "", `the flag of input "ticket" and a startup step both give its value`},
		"input twice":          {ticketInput + `,"startup":[` + ticketStep + `,` + ticketStep + `]`, "", "another step already types {input.ticket}"},
		"no confirm":           {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket}"}]`, "", "session.startup[0] confirm: the pattern must have 1 to 500 bytes"},
		"foreign placeholder":  {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket}","confirm":"{model}"}]`, fastModels, "only the placeholder {input.ticket}"},
		"unknown field":        {ticketInput + `,"startup":[{"expect":"a","send":"{input.ticket}","confirm":"ok","reject":"no"}]`, "", `unknown field "reject"`},
	} {
		_, err := ParseManifest([]byte(stepsManifest(c.session, c.rest)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
	// A title-only plugin has no steps, so its models need the flag.
	if _, err := ParseManifest([]byte(`{"apiVersion":1,"id":"acme/titler","name":"Titler","program":"titler","title":{},` + fastModels + `}`)); err == nil || !strings.Contains(err.Error(), "models.flag is required") {
		t.Errorf("a title-only plugin without models.flag: %v", err)
	}
}

func TestSessionAndTitleEnvironment(t *testing.T) {
	m, err := ParseManifest([]byte(`{"apiVersion":1,"id":"acme/env","name":"Env","program":"env-agent",
"session":{"presetArgs":["--tui"],"env":{"ZED":"last","ACME_MODE":"deep work","ACME_EMPTY":""}},
"title":{"env":{"ACME_TITLE":"1"},"argsPrefix":["-p"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	// The variables come before the program, sorted by name. A value with a space has
	// single quotes.
	if got, want := BaseCommand(m, "/opt/env-agent"), `ACME_EMPTY="" ACME_MODE='deep work' ZED=last /opt/env-agent --tui`; got != want {
		t.Errorf("startup command = %q, want %q", got, want)
	}
	if got, want := TitleCommand(m, "", "", ""), "ACME_TITLE=1 env-agent -p"; got != want {
		t.Errorf("title command = %q, want %q", got, want)
	}
	for name, c := range map[string]struct{ fields, want string }{
		"session name":  {`"session":{"env":{"1BAD":"x"}}`, `session.env: invalid variable name "1BAD"`},
		"session dash":  {`"session":{"env":{"BAD-NAME":"x"}}`, `session.env: invalid variable name "BAD-NAME"`},
		"session quote": {`"session":{"env":{"ACME":"it's"}}`, "session.env ACME: argument token"},
		"title name":    {`"title":{"env":{"":"x"}}`, `title.env: invalid variable name ""`},
		"title control": {`"title":{"env":{"ACME":"a\nb"}}`, "title.env ACME: argument tokens must be valid UTF-8 without control characters"},
		"not text":      {`"session":{"env":{"ACME":1}}`, "cannot unmarshal number"},
	} {
		_, err := ParseManifest([]byte(`{"apiVersion":1,"id":"acme/env","name":"Env","program":"env-agent",` + c.fields + `}`))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
}
