package history

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
)

// Tool is a named startup command. Origin is plugin.OriginBuiltin for a bundled CLI
// plugin, plugin.OriginExternal for an installed third-party CLI plugin, or
// plugin.OriginCustom for a user-authored command preset.
//
// For plugin tools (OriginBuiltin or OriginExternal), Type is the plugin.ID, and Model,
// Effort, and Permission are the defaults of new drafts and new terminals. An empty value
// selects the default of the CLI. The server owns Origin, Name, Type, and builds Command
// from Path via plugin.BaseCommand. Enabled turns a tool on or off; a tool that is off is
// not a choice for new drafts and new terminals.
//
// FirstMessage tells what a session start does with the message of the message editor:
// pass it in the startup command ("argument") or keep it in the editor ("manual").
type Tool struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Command      string        `json:"command"`
	Type         string        `json:"type"`
	Origin       plugin.Origin `json:"origin"`
	Model        string        `json:"model"`
	Effort       string        `json:"effort"`
	Permission   string        `json:"permission"`
	Enabled      bool          `json:"enabled"`
	Path         string        `json:"path"`
	FirstMessage string        `json:"firstMessage"`
}

// IsPlugin reports whether the tool is backed by a built-in or external CLI plugin.
func (t Tool) IsPlugin() bool {
	return t.Origin == plugin.OriginBuiltin || t.Origin == plugin.OriginExternal
}

// Prompt is a saved prompt. The ＋ menu of the message editor puts its text at the cursor
// of the draft. It never sends the text. The prompts are global: every session shows the
// same list, in the saved order. The client gives each new prompt its ID. Group is the
// ID of its PromptGroup, or empty for a prompt at the top level of the menu.
type Prompt struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Group string `json:"group"`
}

// PromptGroup is a named group of saved prompts. The ＋ menu shows the prompts without a
// group first, then one item for each group that has prompts, in the saved order of the
// groups. The client gives each new group its ID, so a rename keeps the prompts of the
// group.
type PromptGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Settings struct {
	Revision    int64  `json:"revision"`
	Appearance  string `json:"appearance"`
	DefaultTool string `json:"defaultTool"`
	// ShellOff turns off the built-in Shell, the tool with the empty ID. Shell is then not
	// a choice for new drafts and new terminals, and it cannot be the default tool. A
	// saved settings row without the value has Shell on.
	ShellOff bool   `json:"shellOff"`
	Worktree bool   `json:"worktree"`
	Base     string `json:"base"`
	Tools    []Tool `json:"tools"`
	// Plugins holds installed third-party plugin manifests. Only AddPlugin and
	// RemovePlugin modify this list; SaveSettings always preserves the stored value.
	Plugins []plugin.Manifest `json:"plugins"`
	// TitleTool selects the CLI that makes automatic session titles. It is one of
	// TitleTools. "none" turns automatic titles off. "custom" runs TitleCommand.
	TitleTool string `json:"titleTool"`
	// TitleCommand is the command of the custom title tool. It stays saved when another
	// title tool is selected. The server owns the commands of the other title tools.
	TitleCommand string `json:"titleCommand"`
	// TitleModel and TitleEffort are the model and the thinking effort of a title tool of
	// an agent CLI. An empty value adds no option. Only SetTitleTool changes them.
	TitleModel  string `json:"titleModel"`
	TitleEffort string `json:"titleEffort"`
	// CheckTools tells the server to turn on the built-in tools whose CLI is on PATH, once
	// at its next start. The server owns this flag.
	CheckTools bool `json:"checkTools"`
	// UpdateCheck lets the server read the latest release from GitHub once a day.
	UpdateCheck bool `json:"updateCheck"`
	// Port is the loopback port that the server uses at its next start. 0 selects the
	// automatic port. A change applies only after a server restart.
	Port int `json:"port"`
	// RemoteOn is the switch of remote access. RemoteHost is the Host of the requests that
	// a reverse proxy on this computer, such as Tailscale Serve, forwards to the server.
	// RemoteLogin is the Tailscale login that each of these requests must carry. The
	// switch and the two values are independent. A save of the values does not turn the
	// switch on, and the switch keeps the values when it turns off.
	RemoteOn    bool   `json:"remoteOn"`
	RemoteHost  string `json:"remoteHost"`
	RemoteLogin string `json:"remoteLogin"`
	// Prompts are the saved prompts. Inside the top level and inside each group, the
	// prompts have the order of this list.
	Prompts []Prompt `json:"prompts"`
	// PromptGroups are the groups of the prompts, in the order of the ＋ menu.
	PromptGroups []PromptGroup `json:"promptGroups"`
}

// RemoteAccess tells if the settings admit remote requests. The switch must be on, and
// both values must be set.
func (s Settings) RemoteAccess() bool { return s.RemoteOn && s.RemoteHost != "" && s.RemoteLogin != "" }

// Registry constructs the active plugin registry from built-in plugins and s.Plugins.
func (s Settings) Registry() (*plugin.Registry, error) {
	return builtin.Registry(s.Plugins)
}

// maxCustomTools is the most custom tools that the user can add.
const maxCustomTools = 100

// maxPrompts is the most saved prompts. maxPromptText is the byte limit of the text of
// one prompt. The message limit of the editor is 64 KiB, so a prompt leaves room for
// other text in the same message. maxPromptGroups is the most groups of prompts.
const (
	maxPrompts      = 100
	maxPromptText   = 16 << 10
	maxPromptGroups = 50
)

// validPromptGroups checks the groups of the prompts and returns them with trimmed
// names. Names are unique without regard to case, as the names of prompts are.
func validPromptGroups(groups []PromptGroup) ([]PromptGroup, error) {
	if len(groups) > maxPromptGroups {
		return nil, fmt.Errorf("at most %d prompt groups are supported", maxPromptGroups)
	}
	result := make([]PromptGroup, 0, len(groups))
	ids, names := map[string]bool{}, map[string]bool{}
	for _, group := range groups {
		if group.ID == "" || len(group.ID) > 100 || ids[group.ID] {
			return nil, errors.New("prompt groups need unique IDs")
		}
		ids[group.ID] = true
		name, err := validName(group.Name)
		if err != nil {
			return nil, err
		}
		if names[strings.ToLower(name)] {
			return nil, fmt.Errorf("another prompt group has the name %q; enter a different name", name)
		}
		names[strings.ToLower(name)] = true
		result = append(result, PromptGroup{ID: group.ID, Name: name})
	}
	return result, nil
}

// validPrompts checks the saved prompts and returns them with trimmed names. Names are
// unique without regard to case in all groups, so that a move to another group never
// makes two prompts with the same name. The text keeps its spaces and lines. It can have tabs and newlines, but no
// other control characters, because the editor rejects them at Send. The group of each
// prompt must be one of groups, or empty.
func validPrompts(prompts []Prompt, groups []PromptGroup) ([]Prompt, error) {
	if len(prompts) > maxPrompts {
		return nil, fmt.Errorf("at most %d prompts are supported", maxPrompts)
	}
	result := make([]Prompt, 0, len(prompts))
	ids, names := map[string]bool{}, map[string]bool{}
	for _, prompt := range prompts {
		if prompt.ID == "" || len(prompt.ID) > 100 || ids[prompt.ID] {
			return nil, errors.New("prompts need unique IDs")
		}
		ids[prompt.ID] = true
		name, err := validName(prompt.Name)
		if err != nil {
			return nil, err
		}
		if names[strings.ToLower(name)] {
			return nil, fmt.Errorf("another prompt has the name %q; enter a different name", name)
		}
		names[strings.ToLower(name)] = true
		switch {
		case strings.TrimSpace(prompt.Text) == "":
			return nil, fmt.Errorf("the prompt %q has no text", name)
		case len(prompt.Text) > maxPromptText:
			return nil, fmt.Errorf("the text of the prompt %q is longer than 16 KiB", name)
		case !utf8.ValidString(prompt.Text) || strings.ContainsFunc(prompt.Text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }):
			return nil, fmt.Errorf("the text of the prompt %q has control characters; only tabs and new lines are allowed", name)
		}
		if prompt.Group != "" && !slices.ContainsFunc(groups, func(group PromptGroup) bool { return group.ID == prompt.Group }) {
			return nil, fmt.Errorf("the group of the prompt %q does not exist", name)
		}
		result = append(result, Prompt{ID: prompt.ID, Name: name, Text: prompt.Text, Group: prompt.Group})
	}
	return result, nil
}

// The lowest port that Settings accepts. Lower ports are for system services.
const MinPort = 1024

// blockedPorts lists the ports from MinPort that web browsers refuse to open. They are
// the "bad ports" of the port blocking section of the Fetch Standard.
var blockedPorts = []int{1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679, 6697, 10080}

// TitleTools lists the valid built-in values of Settings.TitleTool plus none and custom.
var TitleTools = builtinTitleTools()

func builtinTitleTools() []string {
	tools := []string{"none"}
	for _, p := range builtin.All() {
		if p.Manifest().HasTitle() {
			tools = append(tools, string(p.Manifest().ID))
		}
	}
	return append(tools, "custom")
}

// TitleToolsFor returns all valid values of Settings.TitleTool for reg: none, every
// built-in and external plugin that declares Title, and custom.
func TitleToolsFor(reg *plugin.Registry) []string {
	if reg == nil {
		return slices.Clone(TitleTools)
	}
	tools := []string{"none"}
	for _, p := range reg.TitlePlugins() {
		tools = append(tools, string(p.Manifest().ID))
	}
	return append(tools, "custom")
}

// TitlePlugin returns the plugin in reg (or the built-in plugins when reg is nil) that
// provides the named automatic title tool, or nil.
func TitlePlugin(reg *plugin.Registry, id string) plugin.Plugin {
	if reg != nil {
		if p := reg.Get(plugin.ID(id)); p != nil && p.Manifest().HasTitle() {
			return p
		}
		return nil
	}
	for _, p := range builtin.All() {
		if string(p.Manifest().ID) == id && p.Manifest().HasTitle() {
			return p
		}
	}
	return nil
}

// TitleHasModels reports whether the title tool accepts model and effort options.
func TitleHasModels(reg *plugin.Registry, id string) bool {
	p := TitlePlugin(reg, id)
	return p != nil && p.Manifest().Models != nil
}

// TitleUsesPath reports whether the title tool uses the session CLI Path of its plugin.
// Title-only plugins (such as Apple, or a title-only external plugin) have no session
// row in settings.tools and return false.
func TitleUsesPath(reg *plugin.Registry, id string) bool {
	p := TitlePlugin(reg, id)
	return p != nil && p.Manifest().HasSession()
}

// TitleType returns the plugin ID of a title tool that accepts a model choice, or empty
// for a title tool without a model choice (such as none, apple, or custom).
func TitleType(reg *plugin.Registry, tool string) string {
	if TitleHasModels(reg, tool) {
		return tool
	}
	return ""
}

// Preparation stores a snapshot of the selected tool. ToolType is the plugin ID,
// "custom", or empty for Shell. Model, Effort, and Permission are the choices of the
// draft. ResolvedOptions snapshots the exact formatted option string produced by
// plugin.BuildOptions when the draft was created or saved, so launch detects manifest
// updates that alter permission or option arguments (even when a permission keeps its
// name). Nil on legacy pre-format-30 drafts.
type Preparation struct {
	Revision        int64            `json:"revision"`
	State           PreparationState `json:"state"`
	ToolID          string           `json:"toolId"`
	ToolName        string           `json:"toolName"`
	ToolType        string           `json:"toolType"`
	Command         string           `json:"command"`
	Model           string           `json:"model"`
	Effort          string           `json:"effort"`
	Permission      string           `json:"permission"`
	ResolvedOptions *string          `json:"resolvedOptions,omitempty"`
	Worktree        bool             `json:"worktree"`
	Base            string           `json:"base"`
	Branch          string           `json:"branch"`
}

type Worktree struct {
	Path       string        `json:"path"`
	Repository string        `json:"repository"`
	Base       string        `json:"base"`
	Commit     string        `json:"commit"`
	Branch     string        `json:"branch"`
	State      WorktreeState `json:"state"`
}

func ValidateCommand(command string) error {
	return plugin.ValidateCommand(command)
}

// FallbackTool returns the default tool after the default tool turns off or leaves the
// list: Shell when it is on, else the first other tool that is on. It returns false when
// no tool is left.
func FallbackTool(settings Settings, leaving string) (string, bool) {
	if !settings.ShellOff && leaving != "" {
		return "", true
	}
	for _, tool := range settings.Tools {
		if tool.Enabled && tool.ID != leaving {
			return tool.ID, true
		}
	}
	return "", false
}

// resolvePreparation validates a draft against reg and computes ResolvedOptions. When
// existing is non-nil and the draft keeps the same tool and option values as before, an
// uninstalled plugin or a removed permission mode stays savable so the user can edit
// unrelated fields (such as the draft name) before switching tools; session-start still
// blocks launch.
func resolvePreparation(reg *plugin.Registry, p *Preparation, existing *Preparation) error {
	if err := ValidateCommand(p.Command); err != nil {
		return err
	}
	if p.ToolType == "" || p.ToolType == plugin.Custom {
		if p.Model != "" || p.Effort != "" || p.Permission != "" {
			return errors.New("a custom tool or Shell has no model, effort, or permissions; put them in its command")
		}
		p.ResolvedOptions = nil
		return nil
	}
	unchangedChoice := existing != nil &&
		existing.ToolID == p.ToolID &&
		existing.ToolType == p.ToolType &&
		existing.Model == p.Model &&
		existing.Effort == p.Effort &&
		existing.Permission == p.Permission
	plug := reg.Get(plugin.ID(p.ToolType))
	if plug == nil {
		if unchangedChoice {
			p.ResolvedOptions = existing.ResolvedOptions
			return nil
		}
		return fmt.Errorf("plugin %q is not installed; choose another tool", p.ToolType)
	}
	m := plug.Manifest()
	if !m.HasSession() {
		if unchangedChoice {
			p.ResolvedOptions = existing.ResolvedOptions
			return nil
		}
		return fmt.Errorf("%s does not support interactive sessions; choose another tool", m.Name)
	}
	if err := plugin.ValidateChoices(m, p.Model, p.Effort, p.Permission); err != nil {
		if unchangedChoice {
			p.ResolvedOptions = existing.ResolvedOptions
			return nil
		}
		return err
	}
	opts := plugin.BuildOptions(m, p.Model, p.Effort, p.Permission)
	p.ResolvedOptions = &opts
	return nil
}

func (s *Store) Settings() (Settings, error) {
	return scanSettings(s.db.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
}

// scanSettings reads the revision and the data of the settings row.
func scanSettings(row *sql.Row) (Settings, error) {
	var settings Settings
	var data string
	var revision int64
	err := row.Scan(&revision, &data)
	if err == nil {
		err = json.Unmarshal([]byte(data), &settings)
	}
	settings.Revision = revision
	if settings.TitleTool == "" {
		settings.TitleTool = "none"
	}
	if settings.Tools == nil {
		settings.Tools = []Tool{}
	}
	if settings.Plugins == nil {
		settings.Plugins = []plugin.Manifest{}
	}
	if settings.Prompts == nil {
		settings.Prompts = []Prompt{}
	}
	if settings.PromptGroups == nil {
		settings.PromptGroups = []PromptGroup{}
	}
	return settings, err
}

func originTier(o plugin.Origin) int {
	switch o {
	case plugin.OriginBuiltin:
		return 0
	case plugin.OriginExternal:
		return 1
	case plugin.OriginCustom:
		return 2
	}
	return 2
}

func sortToolsByOrigin(tools []Tool) {
	slices.SortStableFunc(tools, func(a, b Tool) int {
		return originTier(a.Origin) - originTier(b.Origin)
	})
}

// SaveSettings saves the settings from their current revision. It preserves TitleTool,
// TitleCommand, TitleModel, TitleEffort, CheckTools, and Plugins; only SetTitleTool,
// ReconcileBuiltins, AddPlugin, and RemovePlugin change those fields.
func (s *Store) SaveSettings(settings Settings) (Settings, error) {
	switch settings.Appearance {
	case "":
		settings.Appearance = "system"
	case "system", "light", "dark":
	default:
		return settings, errors.New("appearance must be system, light, or dark")
	}
	saved, err := s.Settings()
	if err != nil {
		return settings, err
	}
	reg, err := saved.Registry()
	if err != nil {
		return settings, err
	}
	protected, known := map[string]Tool{}, map[string]bool{}
	for _, tool := range saved.Tools {
		known[tool.ID] = true
		if tool.IsPlugin() {
			protected[tool.ID] = tool
		}
	}
	// The limit counts custom tools only. Plugin tools do not count against it.
	custom := 0
	for _, tool := range settings.Tools {
		if _, isProtected := protected[tool.ID]; !isProtected {
			custom++
		}
	}
	if custom > maxCustomTools {
		return settings, fmt.Errorf("at most %d custom tools are supported", maxCustomTools)
	}
	seen := map[string]bool{"": true}
	for i := range settings.Tools {
		tool := &settings.Tools[i]
		var err error
		tool.Name, err = validName(tool.Name)
		if err != nil {
			return settings, err
		}
		if tool.ID == "" || len(tool.ID) > 100 || seen[tool.ID] {
			return settings, errors.New("tools need unique IDs")
		}
		seen[tool.ID] = true
		original, isProtected := protected[tool.ID]
		if isProtected {
			if tool.Type != "" && tool.Type != original.Type {
				return settings, fmt.Errorf("the type of the plugin tool %q cannot change", original.Name)
			}
			if err = plugin.ValidPath(tool.Path); err != nil {
				return settings, err
			}
			plug := reg.Get(plugin.ID(original.Type))
			if plug == nil || !plug.Manifest().HasSession() {
				return settings, fmt.Errorf("plugin %q is not available for sessions", original.Type)
			}
			m := plug.Manifest()
			tool.Origin = original.Origin
			tool.Name, tool.Type = original.Name, original.Type
			tool.Command = plugin.BaseCommand(m, tool.Path)
			if err = plugin.ValidateChoices(m, tool.Model, tool.Effort, tool.Permission); err != nil {
				return settings, err
			}
			if tool.FirstMessage, err = plugin.ValidateFirstMessage(m, tool.FirstMessage); err != nil {
				return settings, err
			}
		} else {
			switch {
			case tool.Path != "":
				return settings, errors.New("only a plugin tool has a CLI path; put the path in the startup command")
			case tool.Type != "" && tool.Type != plugin.Custom:
				return settings, errors.New("only a plugin tool has a plugin type; a tool that you add is a Custom tool")
			case tool.Model != "" || tool.Effort != "" || tool.Permission != "":
				return settings, errors.New("a custom tool has no model, effort, or permissions; put them in its command")
			case tool.FirstMessage != "" && tool.FirstMessage != plugin.FirstManual:
				if tool.FirstMessage == plugin.FirstArgument {
					return settings, errors.New("only a plugin tool takes the first message in its startup command")
				}
				return settings, errors.New("the first message is argument or manual")
			}
			tool.Origin = plugin.OriginCustom
			tool.Type = plugin.Custom
			tool.FirstMessage = plugin.FirstManual
		}
		if strings.TrimSpace(tool.Command) == "" {
			return settings, errors.New("tool command is required; use Shell for an empty command")
		}
		if err = ValidateCommand(tool.Command); err != nil {
			return settings, err
		}
		// A new custom tool starts on, also from a client that sends no enabled value.
		if !known[tool.ID] {
			tool.Enabled = true
		}
	}
	// A save cannot remove a built-in or external plugin tool; only RemovePlugin removes an
	// external plugin. Keep any omitted protected tools.
	for _, tool := range saved.Tools {
		if tool.IsPlugin() && !seen[tool.ID] {
			settings.Tools = append(settings.Tools, tool)
			seen[tool.ID] = true
		}
	}
	sortToolsByOrigin(settings.Tools)
	if !seen[settings.DefaultTool] {
		return settings, errors.New("default tool does not exist")
	}
	for _, tool := range settings.Tools {
		if tool.ID == settings.DefaultTool && !tool.Enabled {
			return settings, fmt.Errorf("%q is off; turn it on before you make it the default tool", tool.Name)
		}
	}
	if settings.DefaultTool == "" && settings.ShellOff {
		return settings, errors.New("Shell is off, so it cannot be the default tool; choose another default tool, or turn Shell on")
	}
	if settings.Port != 0 && (settings.Port < MinPort || settings.Port > 65535) {
		return settings, fmt.Errorf("port must be from %d to 65535, or 0 for an automatic port", MinPort)
	}
	if slices.Contains(blockedPorts, settings.Port) {
		return settings, fmt.Errorf("web browsers do not open port %d; choose another port", settings.Port)
	}
	if settings.RemoteHost, err = validRemoteHost(settings.RemoteHost); err != nil {
		return settings, err
	}
	if settings.RemoteLogin, err = validRemoteLogin(settings.RemoteLogin); err != nil {
		return settings, err
	}
	if len(settings.Base) > 250 || strings.ContainsAny(settings.Base, "\x00\r\n") {
		return settings, errors.New("invalid default Git base")
	}
	if settings.Base == "" {
		settings.Base = "HEAD"
	}
	if settings.Tools == nil {
		settings.Tools = []Tool{}
	}
	if settings.PromptGroups, err = validPromptGroups(settings.PromptGroups); err != nil {
		return settings, err
	}
	if settings.Prompts, err = validPrompts(settings.Prompts, settings.PromptGroups); err != nil {
		return settings, err
	}
	// Preserve server-owned fields not writable through settings-save.
	settings.Plugins = saved.Plugins
	settings.TitleTool, settings.TitleCommand, settings.CheckTools = saved.TitleTool, saved.TitleCommand, saved.CheckTools
	settings.TitleModel, settings.TitleEffort = saved.TitleModel, saved.TitleEffort
	data, err := json.Marshal(settings)
	if err != nil {
		return settings, err
	}
	result, err := s.db.Exec("UPDATE settings SET revision=revision+1,data=? WHERE id=1 AND revision=?", string(data), settings.Revision)
	if err = revisionChanged(result, err); err != nil {
		return settings, err
	}
	settings.Revision++
	return settings, nil
}

// freeToolID returns preferred if no existing tool has it, otherwise a fresh random ID.
func freeToolID(tools []Tool, preferred string) string {
	if !slices.ContainsFunc(tools, func(t Tool) bool { return t.ID == preferred }) {
		return preferred
	}
	for {
		candidate := ID()
		if !slices.ContainsFunc(tools, func(t Tool) bool { return t.ID == candidate }) {
			return candidate
		}
	}
}

// freeToolName returns preferred if no other tool (excluding skipID) uses it; otherwise
// adds " (<label>)", " (<label> 2)", etc.
func freeToolName(tools []Tool, preferred, label, skipID string) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(tools, func(t Tool) bool { return t.ID != skipID && t.Name == name })
	}
	if !taken(preferred) {
		return preferred
	}
	candidate := preferred + " (" + label + ")"
	if !taken(candidate) {
		return candidate
	}
	for n := 2; ; n++ {
		candidate = fmt.Sprintf("%s (%s %d)", preferred, label, n)
		if !taken(candidate) {
			return candidate
		}
	}
}

// MissingBuiltins returns the session-capable built-in plugins that do not yet have a
// row in settings.Tools. Title-only built-ins (such as Apple) have no row in Tools.
func MissingBuiltins(settings Settings) []plugin.Plugin {
	have := map[plugin.ID]bool{}
	for _, tool := range settings.Tools {
		if tool.Origin == plugin.OriginBuiltin {
			have[plugin.ID(tool.Type)] = true
		}
	}
	var missing []plugin.Plugin
	for _, p := range builtin.All() {
		if !p.Manifest().HasSession() {
			continue
		}
		if !have[p.Manifest().ID] {
			missing = append(missing, p)
		}
	}
	return missing
}

// ReconcileBuiltins adds rows for any newly bundled built-in plugins missing from
// settings.Tools and, when Settings.CheckTools is true, turns on built-in tools whose CLI
// installed reports. Existing built-in rows always keep their ID, name, path, options,
// order, and already-enabled state. Keeps the settings revision, as FinishToolCheck did.
func (s *Store) ReconcileBuiltins(installed func(id plugin.ID) bool) (Settings, error) {
	for {
		settings, err := s.Settings()
		if err != nil {
			return settings, err
		}
		missing := MissingBuiltins(settings)
		if !settings.CheckTools && len(missing) == 0 {
			return settings, nil
		}
		if settings.CheckTools {
			for i := range settings.Tools {
				tool := &settings.Tools[i]
				if tool.Origin == plugin.OriginBuiltin && !tool.Enabled && installed(plugin.ID(tool.Type)) {
					tool.Enabled = true
				}
			}
		}
		for _, p := range missing {
			m := p.Manifest()
			first, _ := plugin.ValidateFirstMessage(m, "")
			tool := Tool{
				ID:           freeToolID(settings.Tools, "builtin-"+string(m.ID)),
				Name:         freeToolName(settings.Tools, m.Name, "built-in", ""),
				Command:      plugin.BaseCommand(m, ""),
				Type:         string(m.ID),
				Origin:       plugin.OriginBuiltin,
				Enabled:      installed(m.ID),
				FirstMessage: first,
			}
			settings.Tools = append(settings.Tools, tool)
		}
		sortToolsByOrigin(settings.Tools)
		settings.CheckTools = false
		data, err := json.Marshal(settings)
		if err != nil {
			return settings, err
		}
		result, err := s.db.Exec("UPDATE settings SET data=? WHERE id=1 AND revision=?", string(data), settings.Revision)
		if err != nil {
			return settings, err
		}
		if n, err := result.RowsAffected(); err != nil || n == 1 {
			return settings, err
		}
	}
}

// FinishToolCheck is kept as a compatibility helper for tests that pass a string callback.
func (s *Store) FinishToolCheck(installed func(kind string) bool) (Settings, error) {
	return s.ReconcileBuiltins(func(id plugin.ID) bool { return installed(string(id)) })
}

// AddPlugin installs a new third-party plugin manifest or updates an existing one in
// SQLite without requiring a server restart. Session-capable plugins start disabled
// unless enable is true; title-only plugins have no row in settings.Tools and reject
// enable. Updating a manifest preserves any existing tool row's ID, path, enabled state,
// and valid defaults; if the update invalidates saved tool defaults or an active
// automatic title tool configuration, AddPlugin returns an error unless
// resetInvalidDefaults is true.
func (s *Store) AddPlugin(m plugin.Manifest, enable, resetInvalidDefaults bool) (Settings, bool, error) {
	if err := plugin.ValidateManifest(m, plugin.OriginExternal); err != nil {
		return Settings{}, false, err
	}
	if enable && !m.HasSession() {
		return Settings{}, false, errors.New("--enable applies only to plugins with session support")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Settings{}, false, err
	}
	defer tx.Rollback()
	settings, err := scanSettings(tx.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
	if err != nil {
		return Settings{}, false, err
	}
	existingIdx := slices.IndexFunc(settings.Plugins, func(existing plugin.Manifest) bool { return existing.ID == m.ID })
	added := existingIdx < 0
	if added {
		if len(settings.Plugins) >= plugin.MaxExternalPlugins {
			return Settings{}, false, fmt.Errorf("at most %d external plugins are supported", plugin.MaxExternalPlugins)
		}
		settings.Plugins = append(settings.Plugins, m)
	} else {
		settings.Plugins[existingIdx] = m
	}

	toolIdx := slices.IndexFunc(settings.Tools, func(t Tool) bool {
		return t.Origin == plugin.OriginExternal && plugin.ID(t.Type) == m.ID
	})
	if m.HasSession() {
		if toolIdx < 0 {
			first, err := plugin.ValidateFirstMessage(m, "")
			if err != nil {
				return Settings{}, false, err
			}
			settings.Tools = append(settings.Tools, Tool{
				ID:           freeToolID(settings.Tools, "plugin-"+string(m.ID)),
				Name:         freeToolName(settings.Tools, m.Name, "plugin", ""),
				Command:      plugin.BaseCommand(m, ""),
				Type:         string(m.ID),
				Origin:       plugin.OriginExternal,
				Enabled:      enable,
				FirstMessage: first,
			})
		} else {
			row := &settings.Tools[toolIdx]
			row.Name = freeToolName(settings.Tools, m.Name, "plugin", row.ID)
			row.Command = plugin.BaseCommand(m, row.Path)
			if m.Session == nil || m.Session.FirstMessage == nil {
				row.FirstMessage = plugin.FirstManual
			} else if row.FirstMessage == "" {
				row.FirstMessage = plugin.FirstArgument
			}
			if err := plugin.ValidateChoices(m, row.Model, row.Effort, row.Permission); err != nil {
				if !resetInvalidDefaults {
					return Settings{}, false, fmt.Errorf("updated manifest invalidates saved defaults of %q (%w); pass --reset-invalid-defaults to clear them", row.Name, err)
				}
				if m.Models == nil {
					row.Model, row.Effort = "", ""
				} else if m.Models.Effort == nil {
					row.Effort = ""
				} else if m.Models.Effort.Style == plugin.EffortModelSuffix && row.Model == "" {
					row.Effort = ""
				}
				if row.Permission != "" && plugin.ValidateChoices(m, "", "", row.Permission) != nil {
					row.Permission = ""
				}
				if err := plugin.ValidateChoices(m, row.Model, row.Effort, row.Permission); err != nil {
					return Settings{}, false, err
				}
			}
			if enable {
				row.Enabled = true
			}
		}
	} else if toolIdx >= 0 {
		row := settings.Tools[toolIdx]
		hasDefaults := row.Model != "" || row.Effort != "" || row.Permission != "" || row.Path != ""
		if hasDefaults && !resetInvalidDefaults {
			return Settings{}, false, fmt.Errorf("updated manifest removes session support and invalidates saved defaults of %q; pass --reset-invalid-defaults to remove its session tool", row.Name)
		}
		if settings.DefaultTool == row.ID {
			fallback, ok := FallbackTool(settings, row.ID)
			if !ok {
				return Settings{}, false, fmt.Errorf("%q is the only tool that is on; turn on another tool or Shell first", row.Name)
			}
			settings.DefaultTool = fallback
		}
		settings.Tools = append(settings.Tools[:toolIdx], settings.Tools[toolIdx+1:]...)
	}

	if settings.TitleTool == string(m.ID) {
		if !m.HasTitle() {
			if !resetInvalidDefaults {
				return Settings{}, false, fmt.Errorf("updated manifest removes title support while %q is the active automatic title tool; pass --reset-invalid-defaults to reset automatic titles to none", m.Name)
			}
			settings.TitleTool, settings.TitleModel, settings.TitleEffort = "none", "", ""
		} else if err := plugin.ValidateChoices(m, settings.TitleModel, settings.TitleEffort, ""); err != nil {
			if !resetInvalidDefaults {
				return Settings{}, false, fmt.Errorf("updated manifest invalidates saved automatic title options of %q (%w); pass --reset-invalid-defaults to reset them", m.Name, err)
			}
			settings.TitleModel = m.Title.DefaultModel
			settings.TitleEffort = m.Title.DefaultEffort
		}
	}

	sortToolsByOrigin(settings.Tools)
	data, err := json.Marshal(settings)
	if err != nil {
		return Settings{}, false, err
	}
	if _, err = tx.Exec("UPDATE settings SET revision=revision+1,data=? WHERE id=1 AND revision=?", string(data), settings.Revision); err != nil {
		return Settings{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return Settings{}, false, err
	}
	settings.Revision++
	return settings, added, nil
}

// RemovePlugin removes an installed third-party plugin manifest, its row from
// settings.Tools (if session-capable), and resets automatic titles to none if it was the
// active title tool.
func (s *Store) RemovePlugin(id plugin.ID) (Settings, string, bool, error) {
	if err := plugin.ValidateID(id, plugin.OriginBuiltin); err == nil {
		return Settings{}, "", false, fmt.Errorf("built-in plugin %q cannot be removed; turn it off instead", id)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Settings{}, "", false, err
	}
	defer tx.Rollback()
	settings, err := scanSettings(tx.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
	if err != nil {
		return Settings{}, "", false, err
	}
	pluginIdx := slices.IndexFunc(settings.Plugins, func(m plugin.Manifest) bool { return m.ID == id })
	if pluginIdx < 0 {
		return Settings{}, "", false, fmt.Errorf("plugin %q is not installed", id)
	}
	removedName := settings.Plugins[pluginIdx].Name
	settings.Plugins = append(settings.Plugins[:pluginIdx], settings.Plugins[pluginIdx+1:]...)

	toolIdx := slices.IndexFunc(settings.Tools, func(t Tool) bool {
		return t.Origin == plugin.OriginExternal && plugin.ID(t.Type) == id
	})
	if toolIdx >= 0 {
		row := settings.Tools[toolIdx]
		removedName = row.Name
		if settings.DefaultTool == row.ID {
			fallback, ok := FallbackTool(settings, row.ID)
			if !ok {
				return Settings{}, "", false, fmt.Errorf("%q is the only tool that is on; turn on another tool or Shell first", row.Name)
			}
			settings.DefaultTool = fallback
		}
		settings.Tools = append(settings.Tools[:toolIdx], settings.Tools[toolIdx+1:]...)
	}
	titleReset := false
	if settings.TitleTool == string(id) {
		settings.TitleTool, settings.TitleModel, settings.TitleEffort = "none", "", ""
		titleReset = true
	}
	data, err := json.Marshal(settings)
	if err != nil {
		return Settings{}, "", false, err
	}
	if _, err = tx.Exec("UPDATE settings SET revision=revision+1,data=? WHERE id=1 AND revision=?", string(data), settings.Revision); err != nil {
		return Settings{}, "", false, err
	}
	if err = tx.Commit(); err != nil {
		return Settings{}, "", false, err
	}
	settings.Revision++
	return settings, removedName, titleReset, nil
}

// validRemoteHost returns the saved form of Settings.RemoteHost: lower case, without
// surrounding spaces. The host is a DNS name with at least two labels and an optional
// port, in the form that a browser sends in the Host header. An IP address is not a host
// name, and the loopback names are always local.
func validRemoteHost(host string) (string, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", nil
	}
	invalid := errors.New("remote host must be a DNS name such as my-mac.example.ts.net, with an optional port")
	name, port, hasPort := strings.Cut(host, ":")
	if hasPort {
		if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 || strconv.Itoa(number) != port {
			return "", invalid
		}
	}
	labels := strings.Split(name, ".")
	if len(name) > 253 || len(labels) < 2 {
		return "", invalid
	}
	numeric := true
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", invalid
		}
		for _, c := range []byte(label) {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", invalid
			}
			numeric = numeric && c >= '0' && c <= '9'
		}
	}
	if numeric || labels[len(labels)-1] == "localhost" {
		return "", invalid
	}
	return host, nil
}

// validRemoteLogin returns Settings.RemoteLogin without surrounding spaces. Tailscale
// Serve sends a login of printable ASCII characters as it is, so only such a login can
// match.
func validRemoteLogin(login string) (string, error) {
	login = strings.TrimSpace(login)
	if len(login) > 254 || strings.IndexFunc(login, func(r rune) bool { return r <= ' ' || r > '~' }) >= 0 {
		return "", errors.New("Tailscale login must be at most 254 printable ASCII characters, without spaces")
	}
	return login, nil
}

// TitleChoice is a selected title tool, the saved custom command, and the model and the
// effort. Command is empty for a change to a plugin tool or none, because such a change
// keeps the saved custom command.
//
// Path is the CLI path of the session-capable plugin tool that a test ran, and
// TestedCommand is the exact command that passed the test (empty for direct store calls).
type TitleChoice struct {
	Tool          string
	Command       string
	Model         string
	Effort        string
	Path          string
	TestedCommand string
}

// BuiltinPath returns the CLI path of the built-in tool of a plugin ID, or empty.
func (s Settings) BuiltinPath(kind string) string {
	for _, tool := range s.Tools {
		if tool.Origin == plugin.OriginBuiltin && tool.Type == kind {
			return tool.Path
		}
	}
	return ""
}

// PluginPath returns the CLI path of any plugin tool (built-in or external), or empty.
func (s Settings) PluginPath(id plugin.ID) string {
	for _, tool := range s.Tools {
		if tool.IsPlugin() && plugin.ID(tool.Type) == id {
			return tool.Path
		}
	}
	return ""
}

// Choice returns the title tool, the custom command, and the model and effort of the
// settings.
func (s Settings) Choice() TitleChoice {
	return TitleChoice{Tool: s.TitleTool, Command: s.TitleCommand, Model: s.TitleModel, Effort: s.TitleEffort}
}

// ErrTitleChanged reports that another change of the title tool, custom command, CLI
// path, or plugin manifest saved first. SetTitleTool then saves nothing.
var ErrTitleChanged = errors.New("the title tool changed during the test")

// SetTitleTool saves next, with a new revision, and returns the saved settings. It saves
// only while the settings still have the title tool, custom command, model, and effort of
// from. For a plugin title tool, it also verifies that any session CLI path (next.Path)
// and resolved title command (next.TestedCommand, when set) did not change during the test.
func (s *Store) SetTitleTool(next, from TitleChoice) (Settings, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	settings, err := scanSettings(tx.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
	if err != nil {
		return Settings{}, err
	}
	reg, err := settings.Registry()
	if err != nil {
		return Settings{}, err
	}
	validTools := TitleToolsFor(reg)
	if !slices.Contains(validTools, next.Tool) {
		// If the plugin was removed during a test, treat it as a concurrent change when
		// TestedCommand is set; otherwise report the valid tool list.
		if next.TestedCommand != "" {
			return Settings{}, ErrTitleChanged
		}
		return Settings{}, fmt.Errorf("title tool must be one of %s", strings.Join(validTools, ", "))
	}
	plug := TitlePlugin(reg, next.Tool)
	if plug != nil {
		if err := plugin.ValidateChoices(plug.Manifest(), next.Model, next.Effort, ""); err != nil {
			return Settings{}, fmt.Errorf("invalid model or effort for title tool %s: %w", plug.Manifest().TitleDisplayName(), err)
		}
		if next.Command != "" {
			return Settings{}, errors.New("only the custom title tool takes a command")
		}
	} else {
		if next.Model != "" || next.Effort != "" {
			return Settings{}, errors.New("only title tools with model support take a model and an effort")
		}
		if next.Tool == "custom" {
			if err := ValidateTitleCommand(next.Command); err != nil {
				return Settings{}, err
			}
		} else if next.Command != "" {
			return Settings{}, errors.New("only the custom title tool takes a command")
		}
	}
	if settings.Choice() != from {
		return Settings{}, ErrTitleChanged
	}
	if plug != nil {
		m := plug.Manifest()
		if m.HasSession() && settings.PluginPath(m.ID) != next.Path {
			return Settings{}, ErrTitleChanged
		}
		if next.TestedCommand != "" {
			currentCmd, _ := plugin.TitleCommand(m, settings.PluginPath(m.ID), next.Model, next.Effort)
			if currentCmd != next.TestedCommand {
				return Settings{}, ErrTitleChanged
			}
		}
	}
	if next.Tool == "custom" {
		settings.TitleTool = "custom"
		settings.TitleCommand = next.Command
		settings.TitleModel = ""
		settings.TitleEffort = ""
	} else {
		settings.TitleTool = next.Tool
		settings.TitleModel = next.Model
		settings.TitleEffort = next.Effort
	}
	data, err := json.Marshal(settings)
	if err != nil {
		return Settings{}, err
	}
	result, err := tx.Exec("UPDATE settings SET revision=revision+1,data=? WHERE id=1 AND revision=?", string(data), settings.Revision)
	if err != nil {
		return Settings{}, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return Settings{}, err
	} else if n == 0 {
		return Settings{}, ErrTitleChanged
	}
	if err = tx.Commit(); err != nil {
		return Settings{}, err
	}
	settings.Revision++
	return settings, nil
}

// ValidateTitleCommand checks a custom title command. It follows the rules of a tool
// startup command, and it cannot be empty.
func ValidateTitleCommand(command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("enter a command for the custom title tool")
	}
	if len(command) > 1000 || !utf8.ValidString(command) || strings.IndexFunc(command, unicode.IsControl) >= 0 {
		return errors.New("the custom title command must be one line, at most 1000 bytes, without control characters")
	}
	return nil
}

func revisionChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected() //nolint:nilaway // database/sql gives a result when the error is nil.
	if err == nil && n == 0 {
		return errors.New("settings changed or session already started; keep your edits and reload before saving")
	}
	return err
}

func (s *Store) CreatePreparation(title, workspace string, project ProjectID, p Preparation) (Session, error) {
	return s.createPreparation(Session{Title: title, Workspace: workspace, ProjectID: project}, p)
}

// CreateSubPreparation creates a sub-session draft of a top-level session. The draft has
// the project of its parent. Its workspace is the source of a new worktree. Without a
// worktree, the launch uses the workspace of the parent.
func (s *Store) CreateSubPreparation(parent SessionID, workspace string, project ProjectID, p Preparation) (Session, error) {
	if parent == "" {
		return Session{}, errors.New("choose a parent session")
	}
	return s.createPreparation(Session{Workspace: workspace, ProjectID: project, ParentID: parent}, p)
}

// CreateFork creates the draft of a fork of a session, its source. The fork is a
// top-level session. It inherits the history of the source up to the latest event of
// the archive at this time. See Session.ForkSource. The source must have a terminal,
// and it must not be archived. Its workspace is the source of a new worktree. Without a
// worktree, the launch uses the workspace of the source.
func (s *Store) CreateFork(source SessionID, title, workspace string, project ProjectID, p Preparation) (Session, error) {
	if source == "" {
		return Session{}, errors.New("choose a session to fork")
	}
	return s.createPreparation(Session{Title: title, Workspace: workspace, ProjectID: project, ForkSource: source}, p)
}

// checkForkSource accepts a source session that has a terminal and is not archived.
func checkForkSource(tx *sql.Tx, source SessionID) error {
	var archived, started bool
	err := tx.QueryRow("SELECT archived,EXISTS (SELECT 1 FROM runs WHERE session_id=sessions.id) FROM sessions WHERE id=?", source).Scan(&archived, &started)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case archived:
		return errors.New("restore this session before you fork it")
	case !started:
		return errors.New("start this session before you fork it")
	}
	return nil
}

// createPreparation creates a draft from the title, the workspace, the project, the
// parent, and the fork source of session.
func (s *Store) createPreparation(session Session, p Preparation) (Session, error) {
	title, workspace, project, parent := session.Title, session.Workspace, session.ProjectID, session.ParentID
	if project == "" {
		return Session{}, errors.New("choose a project before preparing a session")
	}
	var err error
	if title != "" {
		title, err = validName(title)
		if err != nil {
			return Session{}, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	settings, err := scanSettings(tx.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
	if err != nil {
		return Session{}, err
	}
	reg, err := settings.Registry()
	if err != nil {
		return Session{}, err
	}
	if err = resolvePreparation(reg, &p, nil); err != nil {
		return Session{}, err
	}
	if parent != "" {
		if err = checkParent(tx, parent, sql.NullString{String: string(project), Valid: true}); err != nil {
			return Session{}, err
		}
	}
	session = Session{ID: SessionID(ID()), Title: title, Workspace: workspace, ProjectID: project, ParentID: parent, ForkSource: session.ForkSource, Created: Now()}
	if session.ForkSource != "" {
		if err = checkForkSource(tx, session.ForkSource); err != nil {
			return Session{}, err
		}
		// The store has one connection, so no event can come between this read and the
		// insert. Event sequences only grow, so the cutoff is after each earlier cutoff.
		if err = tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM events").Scan(&session.ForkCutoff); err != nil {
			return Session{}, err
		}
	}
	p.Revision, p.State = 1, PreparationDraft
	data, err := json.Marshal(p)
	if err != nil {
		return session, err
	}
	_, err = tx.Exec("INSERT INTO sessions(id,title,workspace,created,project_id,parent_id,fork_source,fork_cutoff) VALUES(?,?,?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),?)",
		session.ID, title, workspace, session.Created, project, parent, session.ForkSource, session.ForkCutoff)
	if err == nil {
		_, err = tx.Exec("INSERT INTO preparations VALUES(?,1,'draft',?)", session.ID, string(data))
	}
	if err != nil {
		return session, err
	}
	session.Preparation = &p
	return session, tx.Commit()
}

func (s *Store) SavePreparation(id SessionID, title string, p Preparation) (Session, error) {
	if len(title) > 800 || !utf8.ValidString(title) || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return Session{}, errors.New("invalid session name")
	}
	if strings.TrimSpace(title) != "" {
		var err error
		title, err = validName(title)
		if err != nil {
			return Session{}, err
		}
	}
	if len(p.ToolName) > 200 || len(p.Base) > 250 || len(p.Branch) > 250 || strings.ContainsAny(p.Base+p.Branch, "\x00\r\n") {
		return Session{}, errors.New("invalid launch settings")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	settings, err := scanSettings(tx.QueryRow("SELECT revision,data FROM settings WHERE id=1"))
	if err != nil {
		return Session{}, err
	}
	reg, err := settings.Registry()
	if err != nil {
		return Session{}, err
	}
	var existing *Preparation
	var prevData string
	if scanErr := tx.QueryRow("SELECT data FROM preparations WHERE session_id=? AND state='draft'", id).Scan(&prevData); scanErr == nil {
		var prev Preparation
		if json.Unmarshal([]byte(prevData), &prev) == nil {
			existing = &prev
		}
	}
	if err := resolvePreparation(reg, &p, existing); err != nil {
		return Session{}, err
	}
	p.State = PreparationDraft
	data, err := json.Marshal(p)
	if err != nil {
		return Session{}, err
	}
	result, err := tx.Exec("UPDATE preparations SET revision=revision+1,data=? WHERE session_id=? AND revision=? AND state='draft'", string(data), id, p.Revision)
	if err = revisionChanged(result, err); err != nil {
		return Session{}, err
	}
	_, err = tx.Exec("UPDATE sessions SET title=? WHERE id=?", title, id)
	if err != nil {
		return Session{}, err
	}
	if err = tx.Commit(); err != nil {
		return Session{}, err
	}
	return s.Session(id)
}

func (s *Store) launchMetadata(session *Session) error {
	var data string
	var state PreparationState
	var revision int64
	err := s.db.QueryRow("SELECT revision,state,data FROM preparations WHERE session_id=?", session.ID).Scan(&revision, &state, &data)
	if err == nil {
		var p Preparation
		if err = json.Unmarshal([]byte(data), &p); err != nil {
			return err
		}
		p.Revision, p.State = revision, state
		session.Preparation = &p
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var w Worktree
	err = s.db.QueryRow("SELECT path,repository,base,commit_id,branch,state FROM worktrees WHERE session_id=?", session.ID).Scan(&w.Path, &w.Repository, &w.Base, &w.Commit, &w.Branch, &w.State)
	if err == nil {
		session.Worktree = &w
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Store) SetPreparationState(id SessionID, revision int64, from, to PreparationState) error {
	result, err := s.db.Exec("UPDATE preparations SET state=? WHERE session_id=? AND revision=? AND state=?", to, id, revision, from)
	return revisionChanged(result, err)
}

// SetLaunchWorkspace records the launch workspace and the default derived title. Each
// launch sets it, also under a user title.
func (s *Store) SetLaunchWorkspace(id SessionID, autoTitle, workspace string) error {
	_, err := s.db.Exec("UPDATE sessions SET auto_title=?,workspace=? WHERE id=?", autoTitle, workspace, id)
	return err
}

// SetAutoTitle replaces the derived title. It never changes the user title.
func (s *Store) SetAutoTitle(id SessionID, title string) error {
	return changedRow(s.db.Exec("UPDATE sessions SET auto_title=? WHERE id=?", title, id))
}

func (s *Store) SaveWorktree(id SessionID, w Worktree) error {
	_, err := s.db.Exec(`INSERT INTO worktrees VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(session_id) DO UPDATE SET path=excluded.path,repository=excluded.repository,base=excluded.base,commit_id=excluded.commit_id,branch=excluded.branch,state=excluded.state`, id, w.Path, w.Repository, w.Base, w.Commit, w.Branch, w.State)
	return err
}
