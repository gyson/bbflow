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
	// MaxPatternBytes limits the expect and the confirm of a startup step, as the
	// manifest has them. A value in place of a placeholder can make a confirm longer.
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

// compilePattern compiles the expect or the confirm of a startup step.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	if err := patternSize(pattern); err != nil {
		return nil, err
	}
	return compileRegexp(pattern)
}

// patternSize checks the size of a pattern of the manifest.
func patternSize(pattern string) error {
	if pattern == "" || len(pattern) > MaxPatternBytes {
		return fmt.Errorf("the pattern must have 1 to %d bytes", MaxPatternBytes)
	}
	return nil
}

// compileRegexp compiles a pattern of a step. A pattern that matches the empty text would
// match before the CLI printed anything.
func compileRegexp(pattern string) (*regexp.Regexp, error) {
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
	if err := patternSize(confirm); err != nil {
		return nil, err
	}
	for _, found := range stepPlaceholder.FindAllString(confirm, -1) {
		if found != target.placeholder {
			return nil, fmt.Errorf("the pattern can have only the placeholder %s of its send", target.placeholder)
		}
	}
	return compileRegexp(strings.ReplaceAll(confirm, target.placeholder, regexp.QuoteMeta(value)))
}

// stepTargets returns the target of each startup step of m. It reports an error only
// for a send that parseSend rejects.
func stepTargets(m Manifest) ([]stepTarget, error) {
	if m.Terminal == nil {
		return []stepTarget{}, nil
	}
	targets := make([]stepTarget, len(m.Terminal.Startup))
	for i, step := range m.Terminal.Startup {
		target, err := parseSend(step.Send)
		if err != nil {
			return nil, fmt.Errorf("terminal.startup[%d]: %w", i, err)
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

// TakesFirstMessage reports that a start of a terminal of the plugin can give the first
// message to the CLI: in the startup command, or with a startup step.
func TakesFirstMessage(m Manifest) bool {
	return m.Terminal != nil && (m.Terminal.Message != nil || hasMessageStep(m))
}

// TakesMessage reports that a command of a mode of the plugin can give its message to
// the CLI. A chat turn always passes its message: in its command, or over ACP.
func TakesMessage(m Manifest, mode Mode) bool {
	switch mode {
	case ModeTerminal:
		return TakesFirstMessage(m)
	case ModeChat:
		return m.Chat != nil
	case ModeTitle:
		return m.Title != nil
	}
	return false
}

// validateStartup checks the startup steps of a terminal, and that each launch input,
// the model, and the first message have one way to the CLI in a terminal: a binding or a
// step. It returns the choices that a step types, so that validateMode does not require
// their bindings: the inputs by ID, and the model.
func validateStartup(p *problems, m Manifest) (inputs map[InputID]bool, model bool) {
	inputs = map[InputID]bool{}
	steps := m.Terminal.Startup
	if len(steps) > MaxSteps {
		p.addf("terminal.startup has at most %d steps", MaxSteps)
	}
	typed := map[string]bool{}
	for i, step := range steps {
		field := fmt.Sprintf("terminal.startup[%d]", i)
		target, err := parseSend(step.Send)
		repeated := err == nil && typed[target.placeholder]
		switch {
		case err != nil:
			p.addf("%s: %w", field, err)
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
			if m.Terminal.Message != nil {
				p.addf("terminal.message and a startup step with {message} both give the first message; declare one of them")
			}
			continue
		case StepModel:
			model = true
			if m.Models == nil {
				p.addf("%s: {model} needs models", field)
			} else if m.Terminal.Model != nil {
				p.addf("terminal.model and a startup step with {model} both give the model; declare one of them")
			}
		case StepInput:
			inputs[target.input] = true
			if _, ok := findInput(m.Inputs, target.input); !ok {
				p.addf("%s: inputs has no input %q", field, target.input)
			} else if _, bound := m.Terminal.Inputs[target.input]; bound {
				p.addf("terminal.inputs and a startup step both give the value of the input %q; declare one of them", target.input)
			}
		}
		if _, err := confirmPattern(step.Confirm, target, "value"); err != nil {
			p.addf("%s confirm: %w", field, err)
		}
	}
	return inputs, model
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
		spec := m.Terminal.Startup[i]
		step := StartupStep{Kind: target.kind}
		var value string
		switch target.kind {
		case StepMessage:
			if !message {
				continue
			}
			step.Label = "the message"
		case StepModel:
			if value = modelValue(&m.Terminal.ModeSpec, model, effort); value == "" {
				continue
			}
			step.Label = "the model"
		case StepInput:
			input, _ := findInput(m.Inputs, target.input)
			if value = inputs[target.input]; value == "" {
				continue
			}
			step.Label = input.Label
		}
		if step.Expect, err = compilePattern(spec.Expect); err != nil {
			return nil, fmt.Errorf("terminal.startup[%d] expect: %w", i, err)
		}
		if target.kind != StepMessage {
			step.Line = strings.ReplaceAll(spec.Send, target.placeholder, value)
			if step.Confirm, err = confirmPattern(spec.Confirm, target, value); err != nil {
				return nil, fmt.Errorf("terminal.startup[%d] confirm: %w", i, err)
			}
		}
		steps = append(steps, step)
	}
	return steps, nil
}
