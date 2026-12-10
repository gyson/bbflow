package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxManifestBytes limits the size of a single plugin manifest file.
	MaxManifestBytes = 128 << 10
	// MaxExternalPlugins limits the number of installed external plugins.
	MaxExternalPlugins = 50
	// MaxExternalIDBytes ensures `"plugin-" + id` stays within the 100-byte Tool.ID limit.
	MaxExternalIDBytes = 93
	// MaxCommandBytes is the limit of one submitted shell line.
	MaxCommandBytes = 1000
	// MaxNameRunes is the limit of a display name, such as the name of a tool.
	MaxNameRunes = 200
	// MaxInputs limits the launch inputs of one plugin.
	MaxInputs = 8
)

var (
	builtinIDPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	externalIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}/[a-z0-9][a-z0-9-]{0,59}$`)
	programPattern    = regexp.MustCompile(`^[A-Za-z0-9_./~+@-]+$`)
	modelPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,199}$`)
	effortPattern     = regexp.MustCompile(`^[a-z]{1,20}$`)
	permissionPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,49}$`)
	inputIDPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,49}$`)
	flagNamePattern   = regexp.MustCompile(`^-[A-Za-z0-9_-]+$`)
	envNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,99}$`)
)

var (
	reservedBareIDs    = []ID{"custom", "shell", "none"}
	reservedNamespaces = []string{"bbflow", "builtin"}
)

// ParseManifest strictly decodes a JSON external plugin manifest and validates it for
// OriginExternal.
func ParseManifest(data []byte) (Manifest, error) {
	m, err := DecodeManifest(data)
	if err != nil {
		return Manifest{}, err
	}
	if err := ValidateManifest(m, OriginExternal); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// DecodeManifest decodes a JSON plugin manifest. It rejects unknown fields, trailing
// content, and oversized inputs. It does not validate the manifest.
func DecodeManifest(data []byte) (Manifest, error) {
	if len(data) > MaxManifestBytes {
		return Manifest{}, fmt.Errorf("plugin manifest exceeds %d bytes", MaxManifestBytes)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("parse plugin manifest: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Manifest{}, errors.New("plugin manifest must contain one JSON object")
	}
	return m, nil
}

// ValidateID checks a plugin ID of OriginBuiltin or OriginExternal. Built-in IDs are
// bare slugs without "/". External IDs use "<namespace>/<name>", and the pattern keeps
// them within MaxExternalIDBytes.
func ValidateID(id ID, origin Origin) error {
	if origin == OriginBuiltin {
		if slices.Contains(reservedBareIDs, id) || !builtinIDPattern.MatchString(string(id)) {
			return fmt.Errorf("built-in plugin ID %q must be a lowercase slug without /", id)
		}
		return nil
	}
	if !externalIDPattern.MatchString(string(id)) {
		return fmt.Errorf("external plugin ID %q must use <namespace>/<name> in lowercase ASCII (at most %d bytes)", id, MaxExternalIDBytes)
	}
	ns, _, _ := strings.Cut(string(id), "/")
	if slices.Contains(reservedNamespaces, ns) {
		return fmt.Errorf("plugin namespace %q is reserved", ns)
	}
	return nil
}

// ValidPath checks an optional CLI path: empty, a bare program name, or a path starting
// with / or ~/. It permits only characters that the shell does not interpret (except a
// leading ~).
func ValidPath(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > 500 || !programPattern.MatchString(path) {
		return errors.New("a CLI path has at most 500 letters, digits, and the characters _ . / ~ + @ -, without spaces")
	}
	if strings.Contains(path, "/") && !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "~/") {
		return errors.New("a CLI path with a folder must start with / or ~/, because tools run in different folders")
	}
	return nil
}

// ValidName checks a display name: 1 to 200 Unicode characters without control characters.
func ValidName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameRunes || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("name must be 1 to 200 characters without control characters")
	}
	return name, nil
}

// validManifestName checks a name of a manifest. Unlike ValidName, it rejects spaces at
// the start and the end, because bbflow saves and compares the name as it is.
func validManifestName(name string) error {
	if strings.TrimSpace(name) != name {
		return errors.New("name must not start or end with a space")
	}
	_, err := ValidName(name)
	return err
}

// ValidateCommand checks one submitted shell command line.
func ValidateCommand(command string) error {
	if len(command) > MaxCommandBytes || !utf8.ValidString(command) || strings.IndexFunc(command, unicode.IsControl) >= 0 {
		return errors.New("startup command must be one line, at most 1000 bytes, without control characters")
	}
	return nil
}

// ValidModelName checks a model identifier.
func ValidModelName(model string) bool {
	return modelPattern.MatchString(model)
}

// ValidEffortName checks a thinking effort identifier.
func ValidEffortName(effort string) bool {
	return effortPattern.MatchString(effort)
}

// validateArgToken checks one literal argument token for cross-shell safety across sh,
// bash, zsh, and fish. Single quotes and backslashes behave differently inside single
// quotes in fish versus POSIX shells, so both are rejected in manifest tokens.
func validateArgToken(token string) error {
	if !utf8.ValidString(token) || strings.IndexFunc(token, unicode.IsControl) >= 0 {
		return errors.New("argument tokens must be valid UTF-8 without control characters")
	}
	if strings.ContainsAny(token, `'\`) {
		return fmt.Errorf("argument token %q cannot contain single quotes or backslashes", token)
	}
	return nil
}

// ValidateManifest checks all fields of a plugin Manifest. The origin selects the form of
// the ID.
func ValidateManifest(m Manifest, origin Origin) error {
	if m.APIVersion != CurrentAPIVersion {
		return fmt.Errorf("unsupported plugin apiVersion %d; supported version is %d", m.APIVersion, CurrentAPIVersion)
	}
	if err := ValidateID(m.ID, origin); err != nil {
		return err
	}
	if err := validManifestName(m.Name); err != nil {
		return fmt.Errorf("plugin name: %w", err)
	}
	if m.Program == "" {
		return errors.New("plugin program is required")
	}
	if err := ValidPath(m.Program); err != nil {
		return err
	}
	if m.Session == nil && m.Title == nil {
		return errors.New("plugin must declare session, title, or both")
	}
	if m.Models != nil {
		if err := validateModelSpec(m.Models); err != nil {
			return err
		}
	}
	if m.Session != nil {
		for _, arg := range m.Session.PresetArgs {
			if err := validateArgToken(arg); err != nil {
				return fmt.Errorf("session.presetArgs: %w", err)
			}
		}
		if err := validateEnv("session.env", m.Session.Env); err != nil {
			return err
		}
		if err := ValidateCommand(BaseCommand(m, "")); err != nil {
			return fmt.Errorf("base command: %w", err)
		}
		if err := validatePermissions(m.Session.Permissions); err != nil {
			return err
		}
		if err := validateInputs(m.Session.Inputs); err != nil {
			return err
		}
		if m.Session.FirstMessage != nil {
			if err := validateMessageArgSpec("firstMessage", m.Session.FirstMessage); err != nil {
				return err
			}
		}
		if err := validateStartup(m); err != nil {
			return err
		}
	} else if m.Models != nil && len(m.Models.Flag) == 0 {
		return errors.New("models.flag is required")
	}
	if m.Title != nil {
		if err := validateTitleSpec(m); err != nil {
			return err
		}
	}
	if m.Usage != nil {
		if m.Session == nil {
			return errors.New("usage requires session support")
		}
		if strings.TrimSpace(m.Usage.Command) == "" {
			return errors.New("usage.command is required")
		}
		if err := ValidateCommand(m.Usage.Command); err != nil {
			return fmt.Errorf("usage.command: %w", err)
		}
		if _, known := usageFormats[m.Usage.Format]; m.Usage.Format != "" && !known {
			return fmt.Errorf("usage.format must be %q, %q, or %q", FormatCodexUsage, FormatClaudeUsage, FormatAgyUsage)
		}
	}
	return nil
}

func validateTitleSpec(m Manifest) error {
	spec := m.Title
	if spec.Name != "" {
		if err := validManifestName(spec.Name); err != nil {
			return fmt.Errorf("title.name: %w", err)
		}
	}
	if err := validateEnv("title.env", spec.Env); err != nil {
		return err
	}
	for _, arg := range spec.ArgsPrefix {
		if err := validateArgToken(arg); err != nil {
			return fmt.Errorf("title.argsPrefix: %w", err)
		}
	}
	for _, arg := range spec.ArgsSuffix {
		if err := validateArgToken(arg); err != nil {
			return fmt.Errorf("title.argsSuffix: %w", err)
		}
	}
	if spec.Prompt != nil {
		if err := validateMessageArgSpec("title.prompt", spec.Prompt); err != nil {
			return err
		}
	}
	if err := ValidateChoices(m, spec.DefaultModel, spec.DefaultEffort, ""); err != nil {
		return fmt.Errorf("title defaults: %w", err)
	}
	if err := ValidateCommand(TitleCommand(m, "", spec.DefaultModel, spec.DefaultEffort)); err != nil {
		return fmt.Errorf("title command: %w", err)
	}
	return nil
}

func validateModelSpec(spec *ModelSpec) error {
	switch spec.Source {
	case SourceStatic:
		if len(spec.Items) == 0 {
			return errors.New("models.items must be non-empty when models.source is static")
		}
		if spec.Command != "" || spec.Format != "" {
			return errors.New("models.command and models.format are allowed only when models.source is command")
		}
		seen := map[string]bool{}
		for _, item := range spec.Items {
			if !modelPattern.MatchString(item.ID) {
				return fmt.Errorf("invalid model id %q", item.ID)
			}
			if seen[item.ID] {
				return fmt.Errorf("duplicate model id %q", item.ID)
			}
			seen[item.ID] = true
			if err := validManifestName(item.Name); err != nil {
				return fmt.Errorf("model %q name: %w", item.ID, err)
			}
			for i, e := range item.Efforts {
				if !effortPattern.MatchString(e) {
					return fmt.Errorf("model %q has invalid effort %q", item.ID, e)
				}
				if slices.Contains(item.Efforts[:i], e) {
					return fmt.Errorf("model %q has the effort %q twice", item.ID, e)
				}
			}
			if item.Default != "" && !slices.Contains(item.Efforts, item.Default) {
				return fmt.Errorf("model %q default effort %q is not in its efforts", item.ID, item.Default)
			}
		}
	case SourceCommand:
		if len(spec.Items) > 0 {
			return errors.New("models.items is allowed only when models.source is static")
		}
		if strings.TrimSpace(spec.Command) == "" {
			return errors.New("models.command is required when models.source is command")
		}
		if err := ValidateCommand(spec.Command); err != nil {
			return fmt.Errorf("models.command: %w", err)
		}
		if _, known := modelFormats[spec.Format]; spec.Format != "" && !known {
			return fmt.Errorf("models.format must be %q or %q", FormatCodexModels, FormatAgyModels)
		}
	default:
		return fmt.Errorf("models.source must be %q or %q", SourceStatic, SourceCommand)
	}
	// A plugin without models.flag needs a startup step with {model}. See validateStartup.
	if len(spec.Flag) > 0 {
		if err := validateTemplateFlag("models.flag", spec.Flag, "{model}"); err != nil {
			return err
		}
	}
	if spec.Effort != nil {
		switch spec.Effort.Style {
		case EffortSeparate:
			if err := validateTemplateFlag("models.effort.flag", spec.Effort.Flag, "{effort}"); err != nil {
				return err
			}
		case EffortModelSuffix:
			if len(spec.Effort.Flag) > 0 {
				return errors.New("model-suffix effort cannot define flag")
			}
		default:
			return fmt.Errorf("models.effort.style must be %q or %q", EffortSeparate, EffortModelSuffix)
		}
		for i, e := range spec.Effort.DefaultChoices {
			if !effortPattern.MatchString(e) {
				return fmt.Errorf("models.effort.defaultChoices has invalid effort %q", e)
			}
			if slices.Contains(spec.Effort.DefaultChoices[:i], e) {
				return fmt.Errorf("models.effort.defaultChoices has the effort %q twice", e)
			}
		}
	}
	return nil
}

func validateTemplateFlag(field string, tokens []string, placeholder string) error {
	if len(tokens) == 0 {
		return fmt.Errorf("%s is required", field)
	}
	count := 0
	for _, token := range tokens {
		if err := validateArgToken(token); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		count += strings.Count(token, placeholder)
	}
	if count != 1 {
		return fmt.Errorf("%s must contain %s exactly once", field, placeholder)
	}
	return nil
}

func validatePermissions(perms []Permission) error {
	seen := map[string]bool{}
	for _, p := range perms {
		if !permissionPattern.MatchString(p.Value) {
			return fmt.Errorf("invalid permission value %q", p.Value)
		}
		if seen[p.Value] {
			return fmt.Errorf("duplicate permission value %q", p.Value)
		}
		seen[p.Value] = true
		if err := validManifestName(p.Label); err != nil {
			return fmt.Errorf("permission %q label: %w", p.Value, err)
		}
		for _, arg := range p.Args {
			if err := validateArgToken(arg); err != nil {
				return fmt.Errorf("permission %q args: %w", p.Value, err)
			}
		}
	}
	return nil
}

func validateInputs(inputs []Input) error {
	if len(inputs) > MaxInputs {
		return fmt.Errorf("session.inputs has at most %d inputs", MaxInputs)
	}
	seen := map[InputID]bool{}
	for _, input := range inputs {
		if !inputIDPattern.MatchString(string(input.ID)) {
			return fmt.Errorf("invalid input id %q", input.ID)
		}
		if seen[input.ID] {
			return fmt.Errorf("duplicate input id %q", input.ID)
		}
		seen[input.ID] = true
		if err := validManifestName(input.Label); err != nil {
			return fmt.Errorf("input %q label: %w", input.ID, err)
		}
		// An input without a flag needs a startup step. See validateStartup.
		if len(input.Flag) > 0 {
			if err := validateTemplateFlag(fmt.Sprintf("input %q flag", input.ID), input.Flag, "{value}"); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateEnv checks the environment variables of the manifest field with the name
// field. A value has the rules of an argument token.
func validateEnv(field string, env map[string]string) error {
	for name, value := range env {
		if !envNamePattern.MatchString(name) {
			return fmt.Errorf("%s: invalid variable name %q", field, name)
		}
		if err := validateArgToken(value); err != nil {
			return fmt.Errorf("%s %s: %w", field, name, err)
		}
	}
	return nil
}

// validateMessageArgSpec checks the manifest field with the name field.
func validateMessageArgSpec(field string, spec *MessageArgSpec) error {
	switch spec.Style {
	case MessageArgPositionalAfterDash:
		if spec.Flag != "" {
			return fmt.Errorf("%s.flag is not used with positional-after-dash", field)
		}
		return nil
	case MessageArgFlagEquals:
		if !flagNamePattern.MatchString(spec.Flag) {
			return fmt.Errorf("%s.flag %q must be a CLI flag such as --prompt", field, spec.Flag)
		}
		return nil
	}
	return fmt.Errorf("%s.style must be %q or %q", field, MessageArgPositionalAfterDash, MessageArgFlagEquals)
}

// ValidateChoices checks model, effort, and permission selections against a plugin's
// manifest. Empty values select the CLI default.
func ValidateChoices(m Manifest, model, effort, permission string) error {
	if model != "" {
		if m.Models == nil {
			return fmt.Errorf("%s has no model selection", m.Name)
		}
		if !modelPattern.MatchString(model) {
			return errors.New("a model name has at most 200 letters, digits, and the characters . _ : / @ + -")
		}
	}
	if effort != "" {
		if m.Models == nil || m.Models.Effort == nil {
			return fmt.Errorf("%s has no thinking effort selection", m.Name)
		}
		if !effortPattern.MatchString(effort) {
			return errors.New("an effort is one lowercase word")
		}
		if m.Models.Effort.Style == EffortModelSuffix && model == "" {
			return fmt.Errorf("choose a %s model before its effort", m.Name)
		}
	}
	if permission != "" {
		if _, ok := findPermission(m, permission); !ok {
			return fmt.Errorf("%s has no permission mode %q", m.Name, permission)
		}
	}
	return nil
}

// ValidInputValue checks the value of a launch input. It has the rules of a model name,
// so that the value is safe in a shell line without quotes.
func ValidInputValue(value string) bool {
	return modelPattern.MatchString(value)
}

// FilledInputs returns the values that are not empty, or nil when no value is left. An
// empty value is the same as no value.
func FilledInputs(values map[InputID]string) map[InputID]string {
	var filled map[InputID]string
	for id, value := range values {
		if value == "" {
			continue
		}
		if filled == nil {
			filled = map[InputID]string{}
		}
		filled[id] = value
	}
	return filled
}

// ValidateInputs checks the values of the launch inputs of a plugin. Each key must name
// an input of the manifest, and each value must pass ValidInputValue. An empty value is
// the same as no value. With complete, each input must have a value, as a start needs.
func ValidateInputs(m Manifest, values map[InputID]string, complete bool) error {
	var inputs []Input
	if m.Session != nil {
		inputs = m.Session.Inputs
	}
	for id, value := range values {
		input, ok := findInput(inputs, id)
		if !ok {
			return fmt.Errorf("%s has no input %q", m.Name, id)
		}
		if value != "" && !ValidInputValue(value) {
			return fmt.Errorf("%s has at most 200 letters, digits, and the characters . _ : / @ + -, and it starts with a letter or a digit", input.Label)
		}
	}
	if complete {
		for _, input := range inputs {
			if values[input.ID] == "" {
				return fmt.Errorf("enter %s before you start %s", input.Label, m.Name)
			}
		}
	}
	return nil
}

func findInput(inputs []Input, id InputID) (Input, bool) {
	for _, input := range inputs {
		if input.ID == id {
			return input, true
		}
	}
	return Input{}, false
}

// ValidateFirstMessage normalizes and checks the firstMessage setting of a plugin.
// FirstArgument selects the way of the manifest: the startup command, or a startup step.
func ValidateFirstMessage(m Manifest, value string) (string, error) {
	hasFirst := TakesFirstMessage(m)
	switch {
	case value != "" && value != FirstArgument && value != FirstManual:
		return "", errors.New("the first message is argument or manual")
	case !hasFirst && value == FirstArgument:
		return "", fmt.Errorf("%s does not take the first message at its start", m.Name)
	case !hasFirst || value == FirstManual:
		return FirstManual, nil
	}
	return FirstArgument, nil
}

// ValidateCatalog checks and normalizes a model catalog that models.command printed.
func ValidateCatalog(catalog Catalog) (Catalog, error) {
	if len(catalog.Models) == 0 {
		return Catalog{}, errors.New("the list has no models")
	}
	out := Catalog{
		Type:    catalog.Type,
		Source:  strings.TrimSpace(catalog.Source),
		Models:  make([]Model, 0, len(catalog.Models)),
		Efforts: make([]string, 0, len(catalog.Efforts)),
	}
	seen := map[string]bool{}
	for _, item := range catalog.Models {
		if !modelPattern.MatchString(item.ID) {
			return Catalog{}, fmt.Errorf("invalid model id %q", item.ID)
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = item.ID
		}
		if _, err := ValidName(name); err != nil {
			return Catalog{}, fmt.Errorf("model %q name: %w", item.ID, err)
		}
		efforts := make([]string, 0, len(item.Efforts))
		for _, e := range item.Efforts {
			if !effortPattern.MatchString(e) {
				return Catalog{}, fmt.Errorf("model %q has invalid effort %q", item.ID, e)
			}
			if !slices.Contains(efforts, e) {
				efforts = append(efforts, e)
			}
		}
		def := item.Default
		if def != "" && !slices.Contains(efforts, def) {
			return Catalog{}, fmt.Errorf("model %q default effort %q is not in its efforts", item.ID, def)
		}
		out.Models = append(out.Models, Model{ID: item.ID, Name: name, Efforts: efforts, Default: def})
	}
	for _, e := range catalog.Efforts {
		if !effortPattern.MatchString(e) {
			return Catalog{}, fmt.Errorf("invalid effort %q", e)
		}
		if !slices.Contains(out.Efforts, e) {
			out.Efforts = append(out.Efforts, e)
		}
	}
	return out, nil
}

// ValidateUsageReport checks and normalizes a usage report that usage.command printed. A
// report must have finite percentages in [0, 100]. It rejects other values rather than
// clamping them.
func ValidateUsageReport(report UsageReport) (UsageReport, error) {
	if len(report.Groups) == 0 {
		return UsageReport{}, errors.New("usage command printed no usage limits")
	}
	out := UsageReport{
		Plan:   strings.TrimSpace(report.Plan),
		Groups: make([]UsageGroup, 0, len(report.Groups)),
	}
	if out.Plan != "" {
		if _, err := ValidName(out.Plan); err != nil {
			return UsageReport{}, fmt.Errorf("invalid plan name: %w", err)
		}
	}
	for _, g := range report.Groups {
		if len(g.Windows) == 0 {
			continue
		}
		name := strings.TrimSpace(g.Name)
		if name != "" {
			if _, err := ValidName(name); err != nil {
				return UsageReport{}, fmt.Errorf("invalid usage group name: %w", err)
			}
		}
		group := UsageGroup{Name: name, Windows: make([]UsageWindow, 0, len(g.Windows))}
		for _, w := range g.Windows {
			label, err := ValidName(w.Label)
			if err != nil {
				return UsageReport{}, fmt.Errorf("invalid usage window label: %w", err)
			}
			model := strings.TrimSpace(w.Model)
			if model != "" {
				if _, err := ValidName(model); err != nil {
					return UsageReport{}, fmt.Errorf("invalid usage window model: %w", err)
				}
			}
			if math.IsNaN(w.Used) || math.IsInf(w.Used, 0) || w.Used < 0 || w.Used > 100 {
				return UsageReport{}, fmt.Errorf("usage window %q has used %v outside 0..100", label, w.Used)
			}
			used := math.Round(w.Used*10) / 10
			resets := strings.TrimSpace(w.Resets)
			if resets != "" {
				parsed, err := time.Parse(time.RFC3339, resets)
				if err != nil {
					return UsageReport{}, fmt.Errorf("usage window %q has invalid reset time %q", label, resets)
				}
				resets = parsed.UTC().Format(time.RFC3339)
			}
			group.Windows = append(group.Windows, UsageWindow{Label: label, Model: model, Used: used, Resets: resets})
		}
		out.Groups = append(out.Groups, group)
	}
	if len(out.Groups) == 0 {
		return UsageReport{}, errors.New("usage command printed no usage limits")
	}
	return out, nil
}
