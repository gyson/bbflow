package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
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

// CheckManifest decodes and validates a JSON external plugin manifest, as ParseManifest
// does. It returns each error of the manifest, not only the first one: each unknown
// field, then each error of ManifestErrors. JSON that is not valid, or that has a value
// of another type than its field, gives that one error, because the other fields can
// then not be read.
func CheckManifest(data []byte) (Manifest, []error) {
	m, strict := DecodeManifest(data)
	if strict == nil {
		if errs := ManifestErrors(m, OriginExternal); len(errs) > 0 {
			return Manifest{}, errs
		}
		return m, nil
	}
	var loose Manifest
	var value any
	if json.Unmarshal(data, &loose) != nil || json.Unmarshal(data, &value) != nil {
		return Manifest{}, []error{strict}
	}
	unknown := unknownFields(value, reflect.TypeFor[Manifest](), "")
	if len(unknown) == 0 {
		return Manifest{}, []error{strict}
	}
	return Manifest{}, append(unknown, ManifestErrors(loose, OriginExternal)...)
}

// unknownFields returns an error for each field of a decoded JSON value that the Go
// type does not have. path names the value in the manifest, or is empty for the
// manifest. A field name matches without regard to case, as in encoding/json.
func unknownFields(value any, typ reflect.Type, path string) []error {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	var errs []error
	switch typ.Kind() {
	case reflect.Struct:
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		for _, key := range slices.Sorted(maps.Keys(object)) {
			var field *reflect.StructField
			for i := range typ.NumField() {
				candidate := typ.Field(i)
				if name, _, _ := strings.Cut(candidate.Tag.Get("json"), ","); strings.EqualFold(name, key) {
					field = &candidate
				}
			}
			switch {
			case field != nil && path == "":
				errs = append(errs, unknownFields(object[key], field.Type, key)...)
			case field != nil:
				errs = append(errs, unknownFields(object[key], field.Type, path+"."+key)...)
			case path == "":
				errs = append(errs, fmt.Errorf("unknown field %q", key))
			default:
				errs = append(errs, fmt.Errorf("%s: unknown field %q", path, key))
			}
		}
	case reflect.Slice:
		list, _ := value.([]any)
		for i, item := range list {
			errs = append(errs, unknownFields(item, typ.Elem(), fmt.Sprintf("%s[%d]", path, i))...)
		}
	case reflect.Map:
		object, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(object)) {
			errs = append(errs, unknownFields(object[key], typ.Elem(), path+"."+key)...)
		}
	default:
		// A value of another kind, such as a text or a number, has no fields.
	}
	return errs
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

// problems collects the errors of a manifest, in the order of its checks.
type problems struct{ errs []error }

func (p *problems) add(err error) {
	if err != nil {
		p.errs = append(p.errs, err)
	}
}

func (p *problems) addf(format string, args ...any) {
	p.errs = append(p.errs, fmt.Errorf(format, args...))
}

// ValidateManifest checks all fields of a plugin Manifest and returns its first error.
// The origin selects the form of the ID.
func ValidateManifest(m Manifest, origin Origin) error {
	if errs := ManifestErrors(m, origin); len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// ManifestErrors checks all fields of a plugin Manifest and returns each error, in the
// order of the checks. The origin selects the form of the ID. A check that needs the
// result of a failed check is left out, so that one mistake gives one error.
func ManifestErrors(m Manifest, origin Origin) []error {
	p := &problems{}
	if m.APIVersion != CurrentAPIVersion {
		p.addf("unsupported plugin apiVersion %d; supported version is %d", m.APIVersion, CurrentAPIVersion)
	}
	p.add(ValidateID(m.ID, origin))
	if err := validManifestName(m.Name); err != nil {
		p.addf("plugin name: %w", err)
	}
	// A command with a part that failed its check has no useful length. program and
	// models tell that these parts have no error.
	before := len(p.errs)
	if m.Program == "" {
		p.addf("plugin program is required")
	} else {
		p.add(ValidPath(m.Program))
	}
	program := len(p.errs) == before
	if m.Session == nil && m.Title == nil {
		p.addf("plugin must declare session, title, or both")
	}
	before = len(p.errs)
	if m.Models != nil {
		validateModelSpec(p, m.Models)
	}
	models := len(p.errs) == before
	if m.Session != nil {
		before = len(p.errs)
		for _, arg := range m.Session.PresetArgs {
			if err := validateArgToken(arg); err != nil {
				p.addf("session.presetArgs: %w", err)
			}
		}
		validateEnv(p, "session.env", m.Session.Env)
		if program && len(p.errs) == before {
			if err := ValidateCommand(BaseCommand(m, "")); err != nil {
				p.addf("base command: %w", err)
			}
		}
		validatePermissions(p, m.Session.Permissions)
		validateInputs(p, m.Session.Inputs)
		if m.Session.FirstMessage != nil {
			p.add(validateMessageArgSpec("firstMessage", m.Session.FirstMessage))
		}
		validateStartup(p, m)
	} else if m.Models != nil && len(m.Models.Flag) == 0 {
		p.addf("models.flag is required")
	}
	if m.Title != nil {
		validateTitleSpec(p, m, program && models)
	}
	if m.Usage != nil {
		if m.Session == nil {
			p.addf("usage requires session support")
		}
		if strings.TrimSpace(m.Usage.Command) == "" {
			p.addf("usage.command is required")
		} else if err := ValidateCommand(m.Usage.Command); err != nil {
			p.addf("usage.command: %w", err)
		}
		if _, known := usageFormats[m.Usage.Format]; m.Usage.Format != "" && !known {
			p.addf("usage.format must be %q, %q, or %q", FormatCodexUsage, FormatClaudeUsage, FormatAgyUsage)
		}
	}
	return p.errs
}

// validateTitleSpec checks the title of a manifest. shared tells that the program and
// the models of the manifest have no error, so the title command has a useful length.
func validateTitleSpec(p *problems, m Manifest, shared bool) {
	spec := m.Title
	before := len(p.errs)
	if spec.Name != "" {
		if err := validManifestName(spec.Name); err != nil {
			p.addf("title.name: %w", err)
		}
	}
	validateEnv(p, "title.env", spec.Env)
	for _, arg := range spec.ArgsPrefix {
		if err := validateArgToken(arg); err != nil {
			p.addf("title.argsPrefix: %w", err)
		}
	}
	for _, arg := range spec.ArgsSuffix {
		if err := validateArgToken(arg); err != nil {
			p.addf("title.argsSuffix: %w", err)
		}
	}
	if spec.Prompt != nil {
		p.add(validateMessageArgSpec("title.prompt", spec.Prompt))
	}
	if err := ValidateChoices(m, spec.DefaultModel, spec.DefaultEffort, ""); err != nil {
		p.addf("title defaults: %w", err)
	}
	if shared && len(p.errs) == before {
		if err := ValidateCommand(TitleCommand(m, "", spec.DefaultModel, spec.DefaultEffort)); err != nil {
			p.addf("title command: %w", err)
		}
	}
}

func validateModelSpec(p *problems, spec *ModelSpec) {
	switch spec.Source {
	case SourceStatic:
		if len(spec.Items) == 0 {
			p.addf("models.items must be non-empty when models.source is static")
		}
		if spec.Command != "" || spec.Format != "" {
			p.addf("models.command and models.format are allowed only when models.source is command")
		}
		seen := map[string]bool{}
		for _, item := range spec.Items {
			switch {
			case !modelPattern.MatchString(item.ID):
				p.addf("invalid model id %q", item.ID)
			case seen[item.ID]:
				p.addf("duplicate model id %q", item.ID)
			}
			seen[item.ID] = true
			if err := validManifestName(item.Name); err != nil {
				p.addf("model %q name: %w", item.ID, err)
			}
			for i, e := range item.Efforts {
				switch {
				case !effortPattern.MatchString(e):
					p.addf("model %q has invalid effort %q", item.ID, e)
				case slices.Contains(item.Efforts[:i], e):
					p.addf("model %q has the effort %q twice", item.ID, e)
				}
			}
			if item.Default != "" && !slices.Contains(item.Efforts, item.Default) {
				p.addf("model %q default effort %q is not in its efforts", item.ID, item.Default)
			}
		}
	case SourceCommand:
		if len(spec.Items) > 0 {
			p.addf("models.items is allowed only when models.source is static")
		}
		if strings.TrimSpace(spec.Command) == "" {
			p.addf("models.command is required when models.source is command")
		} else if err := ValidateCommand(spec.Command); err != nil {
			p.addf("models.command: %w", err)
		}
		if _, known := modelFormats[spec.Format]; spec.Format != "" && !known {
			p.addf("models.format must be %q or %q", FormatCodexModels, FormatAgyModels)
		}
	default:
		p.addf("models.source must be %q or %q", SourceStatic, SourceCommand)
	}
	// A plugin without models.flag needs a startup step with {model}. See validateStartup.
	if len(spec.Flag) > 0 {
		p.add(validateTemplateFlag("models.flag", spec.Flag, "{model}"))
	}
	if spec.Effort != nil {
		switch spec.Effort.Style {
		case EffortSeparate:
			p.add(validateTemplateFlag("models.effort.flag", spec.Effort.Flag, "{effort}"))
		case EffortModelSuffix:
			if len(spec.Effort.Flag) > 0 {
				p.addf("model-suffix effort cannot define flag")
			}
		default:
			p.addf("models.effort.style must be %q or %q", EffortSeparate, EffortModelSuffix)
		}
		for i, e := range spec.Effort.DefaultChoices {
			switch {
			case !effortPattern.MatchString(e):
				p.addf("models.effort.defaultChoices has invalid effort %q", e)
			case slices.Contains(spec.Effort.DefaultChoices[:i], e):
				p.addf("models.effort.defaultChoices has the effort %q twice", e)
			}
		}
	}
}

// validateTemplateFlag checks an argument list with one placeholder. It returns the
// first error of the list.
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

func validatePermissions(p *problems, perms []Permission) {
	seen := map[string]bool{}
	for _, perm := range perms {
		switch {
		case !permissionPattern.MatchString(perm.Value):
			p.addf("invalid permission value %q", perm.Value)
		case seen[perm.Value]:
			p.addf("duplicate permission value %q", perm.Value)
		}
		seen[perm.Value] = true
		if err := validManifestName(perm.Label); err != nil {
			p.addf("permission %q label: %w", perm.Value, err)
		}
		for _, arg := range perm.Args {
			if err := validateArgToken(arg); err != nil {
				p.addf("permission %q args: %w", perm.Value, err)
			}
		}
	}
}

func validateInputs(p *problems, inputs []Input) {
	if len(inputs) > MaxInputs {
		p.addf("session.inputs has at most %d inputs", MaxInputs)
	}
	seen := map[InputID]bool{}
	for _, input := range inputs {
		switch {
		case !inputIDPattern.MatchString(string(input.ID)):
			p.addf("invalid input id %q", input.ID)
		case seen[input.ID]:
			p.addf("duplicate input id %q", input.ID)
		}
		seen[input.ID] = true
		if err := validManifestName(input.Label); err != nil {
			p.addf("input %q label: %w", input.ID, err)
		}
		// An input without a flag needs a startup step. See validateStartup.
		if len(input.Flag) > 0 {
			p.add(validateTemplateFlag(fmt.Sprintf("input %q flag", input.ID), input.Flag, "{value}"))
		}
	}
}

// validateEnv checks the environment variables of the manifest field with the name
// field, in the order of their names. A value has the rules of an argument token.
func validateEnv(p *problems, field string, env map[string]string) {
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if !envNamePattern.MatchString(name) {
			p.addf("%s: invalid variable name %q", field, name)
		}
		if err := validateArgToken(env[name]); err != nil {
			p.addf("%s %s: %w", field, name, err)
		}
	}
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
