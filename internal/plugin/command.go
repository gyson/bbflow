package plugin

import (
	"regexp"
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
	if len(args) == 0 {
		return ""
	}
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

// BaseCommand returns the startup command of a session-capable plugin before model,
// effort, and permission options: its CLI path (or default program) followed by its fixed
// preset arguments.
func BaseCommand(m Manifest, path string) string {
	program := ResolveProgram(m, path)
	if m.Session == nil || len(m.Session.PresetArgs) == 0 {
		return program
	}
	return program + " " + FormatArgs(m.Session.PresetArgs)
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

// BuildOptions returns the formatted option fragment for model, effort, and permission
// choices, without the base command. An empty choice adds no option.
func BuildOptions(m Manifest, model, effort, permission string) string {
	var parts []string
	if m.Models != nil {
		if m.Models.Effort != nil && m.Models.Effort.Style == EffortModelSuffix {
			if model != "" {
				value := model
				if effort != "" {
					value += "-" + effort
				}
				parts = append(parts, formatTemplate(m.Models.Flag, "{model}", value))
			}
		} else {
			if model != "" {
				parts = append(parts, formatTemplate(m.Models.Flag, "{model}", model))
			}
			if effort != "" && m.Models.Effort != nil {
				parts = append(parts, formatTemplate(m.Models.Effort.Flag, "{effort}", effort))
			}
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

// WithMessage appends the first draft message to the end of a startup command. quotedFile
// is the shell-quoted path of a private file holding the message.
func WithMessage(m Manifest, command, quotedFile string) (string, bool) {
	if m.Session == nil || m.Session.FirstMessage == nil {
		return command, false
	}
	argument := `"$(cat ` + quotedFile + `)"`
	base := strings.TrimRight(command, " ")
	switch m.Session.FirstMessage.Style {
	case FirstPositionalAfterDash:
		return base + " -- " + argument, true
	case FirstFlagEquals:
		return base + " " + m.Session.FirstMessage.Flag + "=" + argument, true
	}
	return command, false
}

// TitleCommand builds the automatic title command of a plugin that declares Title. When
// the plugin has no Session capability (such as Apple or a title-only external plugin),
// program is ignored and m.Program is always used.
func TitleCommand(m Manifest, program, model, effort string) (string, bool) {
	if m.Title == nil {
		return "", false
	}
	exe := m.Program
	if m.HasSession() {
		exe = ResolveProgram(m, program)
	}
	prefix := exe
	if len(m.Title.ArgsPrefix) > 0 {
		prefix += " " + FormatArgs(m.Title.ArgsPrefix)
	}
	command := prefix
	if m.Models != nil {
		command = BuildCommand(m, prefix, model, effort, "")
	}
	if len(m.Title.ArgsSuffix) > 0 {
		command += " " + FormatArgs(m.Title.ArgsSuffix)
	}
	return command, true
}

// StaticCatalog returns the static model catalog of a plugin whose Models.Source is
// SourceStatic.
func StaticCatalog(m Manifest) Catalog {
	if m.Models == nil || m.Models.Source != SourceStatic {
		return Catalog{Type: m.ID, Models: []Model{}, Efforts: []string{}}
	}
	items := make([]Model, len(m.Models.Items))
	for i, item := range m.Models.Items {
		efforts := make([]string, len(item.Efforts))
		copy(efforts, item.Efforts)
		items[i] = Model{ID: item.ID, Name: item.Name, Efforts: efforts, Default: item.Default}
	}
	var efforts []string
	if m.Models.Effort != nil && len(m.Models.Effort.DefaultChoices) > 0 {
		efforts = make([]string, len(m.Models.Effort.DefaultChoices))
		copy(efforts, m.Models.Effort.DefaultChoices)
	} else {
		efforts = []string{}
	}
	return Catalog{Type: m.ID, Models: items, Efforts: efforts}
}
