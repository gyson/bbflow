package plugin

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxSteps limits the startup steps of one plugin.
	MaxSteps = 8
	// MaxPatternBytes limits the expect and the confirm of a startup step.
	MaxPatternBytes = 500
	// MaxSendBytes limits the send of a startup step.
	MaxSendBytes = 200
)

// StepKind tells what a startup step types.
type StepKind string

const (
	StepInput   StepKind = "input"   // The value of a launch input.
	StepModel   StepKind = "model"   // The chosen model.
	StepMessage StepKind = "message" // The first message of the user.
)

// stepPlaceholder matches each placeholder of a startup step.
var stepPlaceholder = regexp.MustCompile(`\{(message|model|input\.[a-z0-9][a-z0-9-]{0,49})\}`)

// stepTarget is what the send of a step types: its kind, the launch input of a
// StepInput, and the placeholder text.
type stepTarget struct {
	kind        StepKind
	input       InputID
	placeholder string
}

// parseSend reads the send of a startup step. It has one placeholder and no other
// brace. The message placeholder is the whole send, because the message goes to the
// terminal as the message editor sends it.
func parseSend(send string) (stepTarget, error) {
	if send == "" || len(send) > MaxSendBytes || !utf8.ValidString(send) || strings.IndexFunc(send, unicode.IsControl) >= 0 {
		return stepTarget{}, fmt.Errorf("send must be one line of at most %d bytes without control characters", MaxSendBytes)
	}
	found := stepPlaceholder.FindAllString(send, -1)
	if len(found) != 1 || strings.Count(send, "{") != 1 || strings.Count(send, "}") != 1 {
		return stepTarget{}, errors.New("send must have one placeholder, {input.ID}, {model}, or {message}, and no other brace")
	}
	target := stepTarget{placeholder: found[0]}
	switch name := found[0][1 : len(found[0])-1]; name {
	case "message":
		if send != found[0] {
			return stepTarget{}, errors.New("send with {message} must have no other text")
		}
		target.kind = StepMessage
	case "model":
		target.kind = StepModel
	default:
		target.kind, target.input = StepInput, InputID(strings.TrimPrefix(name, "input."))
	}
	return target, nil
}

// compilePattern compiles the expect or the confirm of a startup step. A pattern that
// matches the empty text would match before the CLI printed anything.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	if pattern == "" || len(pattern) > MaxPatternBytes {
		return nil, fmt.Errorf("the pattern must have 1 to %d bytes", MaxPatternBytes)
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	if compiled.MatchString("") {
		return nil, errors.New("the pattern must not match empty text")
	}
	return compiled, nil
}

// confirmPattern compiles the confirm of a step with value in place of the placeholder
// of its send. The value is literal text in the pattern. Another placeholder is an
// error.
func confirmPattern(confirm string, target stepTarget, value string) (*regexp.Regexp, error) {
	for _, found := range stepPlaceholder.FindAllString(confirm, -1) {
		if found != target.placeholder {
			return nil, fmt.Errorf("the pattern can have only the placeholder %s of its send", target.placeholder)
		}
	}
	return compilePattern(strings.ReplaceAll(confirm, target.placeholder, regexp.QuoteMeta(value)))
}

// stepTargets returns the target of each startup step of m. It reports an error only
// for a send that parseSend rejects.
func stepTargets(m Manifest) ([]stepTarget, error) {
	if m.Session == nil {
		return []stepTarget{}, nil
	}
	targets := make([]stepTarget, len(m.Session.Startup))
	for i, step := range m.Session.Startup {
		target, err := parseSend(step.Send)
		if err != nil {
			return nil, fmt.Errorf("session.startup[%d]: %w", i, err)
		}
		targets[i] = target
	}
	return targets, nil
}

// hasMessageStep reports that a startup step of m types the first message.
func hasMessageStep(m Manifest) bool {
	targets, _ := stepTargets(m)
	return len(targets) > 0 && targets[len(targets)-1].kind == StepMessage
}

// TakesFirstMessage reports that a start of the plugin can give the first message to
// the CLI: in the startup command, or with a startup step.
func TakesFirstMessage(m Manifest) bool {
	return m.Session != nil && (m.Session.FirstMessage != nil || hasMessageStep(m))
}

// validateStartup checks the startup steps of a manifest, and that each launch input and
// the model have one way to the CLI: a flag or a step.
func validateStartup(p *problems, m Manifest) {
	steps := m.Session.Startup
	if len(steps) > MaxSteps {
		p.addf("session.startup has at most %d steps", MaxSteps)
	}
	typed := map[string]bool{}
	// parsed tells that each send names its value. Otherwise the checks of the flags
	// below would report a value that a step with a wrong send was meant to type.
	parsed := true
	for i, step := range steps {
		field := fmt.Sprintf("session.startup[%d]", i)
		target, err := parseSend(step.Send)
		repeated := err == nil && typed[target.placeholder]
		switch {
		case err != nil:
			p.addf("%s: %w", field, err)
			parsed = false
		case repeated:
			p.addf("%s: another step already types %s", field, target.placeholder)
		}
		if _, err := compilePattern(step.Expect); err != nil {
			p.addf("%s expect: %w", field, err)
		}
		if err != nil || repeated {
			continue
		}
		typed[target.placeholder] = true
		switch target.kind {
		case StepMessage:
			if i != len(steps)-1 {
				p.addf("%s: the step with {message} must be the last step", field)
			}
			if step.Confirm != "" {
				p.addf("%s: the step with {message} has no confirm", field)
			}
			if m.Session.FirstMessage != nil {
				p.addf("session.firstMessage and a startup step with {message} both give the first message; declare one of them")
			}
			continue
		case StepModel:
			if m.Models == nil {
				p.addf("%s: {model} needs models", field)
			} else if len(m.Models.Flag) > 0 {
				p.addf("models.flag and a startup step with {model} both give the model; declare one of them")
			}
		case StepInput:
			if input, ok := findInput(m.Session.Inputs, target.input); !ok {
				p.addf("%s: session.inputs has no input %q", field, target.input)
			} else if len(input.Flag) > 0 {
				p.addf("the flag of input %q and a startup step both give its value; declare one of them", input.ID)
			}
		}
		if _, err := confirmPattern(step.Confirm, target, "value"); err != nil {
			p.addf("%s confirm: %w", field, err)
		}
	}
	if parsed {
		for _, input := range m.Session.Inputs {
			if len(input.Flag) == 0 && !typed["{input."+string(input.ID)+"}"] {
				p.addf("input %q needs a flag or a startup step", input.ID)
			}
		}
	}
	if m.Models != nil && len(m.Models.Flag) == 0 {
		switch {
		case !typed["{model}"]:
			if parsed {
				p.addf("models needs models.flag or a startup step with {model}")
			}
		case m.Title != nil:
			p.addf("a plugin with title needs models.flag, because a startup step cannot give the model to the title command")
		}
	}
}

// StartupStep is a startup step of one launch, with its value filled in. Label names
// what the step types, for a report to the user. Line is the line that the step types.
// It is empty for the message, which the server composes when the step runs. Confirm is
// nil for the message.
type StartupStep struct {
	Kind    StepKind
	Label   string
	Expect  *regexp.Regexp
	Line    string
	Confirm *regexp.Regexp
}

// StartupSteps returns the startup steps of one launch of a plugin that
// ValidateManifest accepted. model, effort, and inputs are the choices of the launch,
// which ValidateChoices and ValidateInputs accepted. message tells that the launch has a
// first message for the step with {message}. A step without a value is left out: the
// model step without a chosen model, and the message step without a message.
func StartupSteps(m Manifest, model, effort string, inputs map[InputID]string, message bool) ([]StartupStep, error) {
	targets, err := stepTargets(m)
	if err != nil {
		return nil, err
	}
	var steps []StartupStep
	for i, target := range targets {
		spec := m.Session.Startup[i]
		step := StartupStep{Kind: target.kind}
		var value string
		switch target.kind {
		case StepMessage:
			if !message {
				continue
			}
			step.Label = "the message"
		case StepModel:
			if value = modelValue(m, model, effort); value == "" {
				continue
			}
			step.Label = "the model"
		case StepInput:
			input, _ := findInput(m.Session.Inputs, target.input)
			if value = inputs[target.input]; value == "" {
				continue
			}
			step.Label = input.Label
		}
		if step.Expect, err = compilePattern(spec.Expect); err != nil {
			return nil, fmt.Errorf("session.startup[%d] expect: %w", i, err)
		}
		if target.kind != StepMessage {
			step.Line = strings.ReplaceAll(spec.Send, target.placeholder, value)
			if step.Confirm, err = confirmPattern(spec.Confirm, target, value); err != nil {
				return nil, fmt.Errorf("session.startup[%d] confirm: %w", i, err)
			}
		}
		steps = append(steps, step)
	}
	return steps, nil
}
