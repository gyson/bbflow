package plugin

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// safeUnquotedArg matches argument tokens that sh, bash, zsh, and fish all pass unchanged
// without quotes. It excludes "~" anywhere (bash expands name=~/x) and leading "=" (zsh
// expands =word as a command path).
var safeUnquotedArg = regexp.MustCompile(`^[A-Za-z0-9_./:@+,-][A-Za-z0-9_./:@+=,-]*$`)

// FormatArg formats one manifest argument token for sh, bash, zsh, and fish. Tokens are
// assumed to have passed validateArgToken (no control characters, single quotes, or
// backslashes).
func FormatArg(token string) string {
	if token == "" {
		return `""`
	}
	if safeUnquotedArg.MatchString(token) {
		return token
	}
	return "'" + token + "'"
}

// FormatArgs formats a slice of manifest argument tokens into a space-separated fragment.
func FormatArgs(args []string) string {
	parts := make([]string, len(args))
	for i, arg := range args {
		parts[i] = FormatArg(arg)
	}
	return strings.Join(parts, " ")
}

// ResolveProgram returns the configured CLI path when non-empty, or the plugin's default
// program.
func ResolveProgram(m Manifest, path string) string {
	if path != "" {
		return path
	}
	return m.Program
}

// formatEnv returns the NAME=value words of env, sorted by name.
func formatEnv(env map[string]string) []string {
	names := slices.Sorted(maps.Keys(env))
	words := make([]string, len(names))
	for i, name := range names {
		words[i] = name + "=" + FormatArg(env[name])
	}
	return words
}

// withEnv puts the NAME=value words of env before command. sh, bash, zsh, and fish 3.1
// set these variables for the one command.
func withEnv(env map[string]string, command string) string {
	return strings.Join(append(formatEnv(env), command), " ")
}

// BaseCommand returns the startup command of a plugin with sessions before model,
// effort, and permission options: the environment variables of the session, its CLI path
// (or default program), and its fixed preset arguments.
func BaseCommand(m Manifest, path string) string {
	program := ResolveProgram(m, path)
	if m.Session == nil {
		return program
	}
	if len(m.Session.PresetArgs) > 0 {
		program += " " + FormatArgs(m.Session.PresetArgs)
	}
	return withEnv(m.Session.Env, program)
}

func findPermission(m Manifest, value string) (Permission, bool) {
	if m.Session == nil {
		return Permission{}, false
	}
	for _, perm := range m.Session.Permissions {
		if perm.Value == value {
			return perm, true
		}
	}
	return Permission{}, false
}

// modelValue returns the value of {model} for a chosen model and effort. With the
// model-suffix style, the effort is a part of the value.
func modelValue(m Manifest, model, effort string) string {
	if model != "" && effort != "" && m.Models != nil && m.Models.Effort != nil && m.Models.Effort.Style == EffortModelSuffix {
		return model + "-" + effort
	}
	return model
}

// BuildOptions returns the formatted option fragment for model, effort, and permission
// choices, without the base command. An empty choice adds no option. A plugin without
// Models.Flag adds no model option, because a startup step types the model.
func BuildOptions(m Manifest, model, effort, permission string) string {
	var parts []string
	if m.Models != nil {
		if model != "" && len(m.Models.Flag) > 0 {
			parts = append(parts, formatTemplate(m.Models.Flag, "{model}", modelValue(m, model, effort)))
		}
		if effort != "" && m.Models.Effort != nil && m.Models.Effort.Style != EffortModelSuffix {
			parts = append(parts, formatTemplate(m.Models.Effort.Flag, "{effort}", effort))
		}
	}
	if permission != "" {
		if perm, ok := findPermission(m, permission); ok && len(perm.Args) > 0 {
			parts = append(parts, FormatArgs(perm.Args))
		}
	}
	return strings.Join(parts, " ")
}

func formatTemplate(tokens []string, placeholder, value string) string {
	expanded := make([]string, len(tokens))
	for i, token := range tokens {
		expanded[i] = strings.ReplaceAll(token, placeholder, value)
	}
	return FormatArgs(expanded)
}

// BuildCommand appends the formatted model, effort, and permission options to base.
func BuildCommand(m Manifest, base, model, effort, permission string) string {
	options := BuildOptions(m, model, effort, permission)
	if options == "" {
		return base
	}
	if base == "" {
		return options
	}
	return strings.TrimRight(base, " ") + " " + options
}

// WithInputs appends the flags of the launch inputs to command, in the order of the
// manifest. An input without a value adds nothing. An input without a flag adds
// nothing, because a startup step types its value.
func WithInputs(m Manifest, command string, values map[InputID]string) string {
	if m.Session == nil {
		return command
	}
	var parts []string
	for _, input := range m.Session.Inputs {
		if value := values[input.ID]; value != "" && len(input.Flag) > 0 {
			parts = append(parts, formatTemplate(input.Flag, "{value}", value))
		}
	}
	if len(parts) == 0 {
		return command
	}
	base := strings.TrimRight(command, " ")
	if base == "" {
		return strings.Join(parts, " ")
	}
	return base + " " + strings.Join(parts, " ")
}

// WithMessage appends the first draft message to the end of the startup command of a
// plugin with Session.FirstMessage. quotedFile is the shell-quoted path of a private
// file holding the message.
func WithMessage(m Manifest, command, quotedFile string) string {
	return withMessageArg(*m.Session.FirstMessage, command, "cat "+quotedFile)
}

// withMessageArg appends to command the argument of spec, with the output of reader as
// its value. reader is a shell command such as "cat" or "cat FILE".
func withMessageArg(spec MessageArgSpec, command, reader string) string {
	argument := `"$(` + reader + `)"`
	base := strings.TrimRight(command, " ")
	if spec.Style == MessageArgFlagEquals {
		return base + " " + spec.Flag + "=" + argument
	}
	return base + " -- " + argument
}

// TitleCommand builds the automatic title command of a plugin with Title. It starts
// with the environment variables of Title.Env. With Title.Prompt, its last argument
// reads the request from standard input. A plugin without Session capability (such as
// Apple or a title-only external plugin) ignores program and always runs m.Program.
func TitleCommand(m Manifest, program, model, effort string) string {
	exe := m.Program
	if m.HasSession() {
		exe = ResolveProgram(m, program)
	}
	prefix := withEnv(m.Title.Env, exe)
	if len(m.Title.ArgsPrefix) > 0 {
		prefix += " " + FormatArgs(m.Title.ArgsPrefix)
	}
	command := BuildCommand(m, prefix, model, effort, "")
	if len(m.Title.ArgsSuffix) > 0 {
		command += " " + FormatArgs(m.Title.ArgsSuffix)
	}
	if m.Title.Prompt != nil {
		command = withMessageArg(*m.Title.Prompt, command, "cat")
	}
	return command
}

// StaticCatalog returns the model catalog of a plugin whose Models.Source is
// SourceStatic. Each model has an efforts list, also when its item has none.
func StaticCatalog(m Manifest) Catalog {
	efforts := []string{}
	if m.Models.Effort != nil {
		efforts = append(efforts, m.Models.Effort.DefaultChoices...)
	}
	models := make([]Model, len(m.Models.Items))
	for i, item := range m.Models.Items {
		models[i] = Model(item)
		if models[i].Efforts == nil {
			models[i].Efforts = []string{}
		}
	}
	return Catalog{Type: m.ID, Models: models, Efforts: efforts}
}
