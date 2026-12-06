// Package plugin defines the CLI plugin contract, manifest validation, command builder,
// and registry shared by built-in and third-party agent CLIs.
package plugin

import (
	"context"
	"time"
)

// CurrentAPIVersion is the supported manifest schema version.
const CurrentAPIVersion = 1

// Custom is the tool type of user-authored custom shell commands.
const Custom = "custom"

// FirstMessage choices for a tool: pass the draft message in the startup command, or keep
// it in the message editor for the user to send.
const (
	FirstArgument = "argument"
	FirstManual   = "manual"
)

// ID identifies a CLI plugin. Built-in plugin IDs are bare lowercase slugs without a
// slash (such as "codex", "claude", "agy", "apple"). Third-party plugin IDs use the
// namespaced form "<namespace>/<name>" (such as "community/code-puppy").
type ID string

// Origin tells where a tool or plugin comes from.
type Origin string

const (
	OriginBuiltin  Origin = "builtin"
	OriginExternal Origin = "external"
	OriginCustom   Origin = "custom"
)

// ModelSource tells how a plugin supplies its model list.
type ModelSource string

const (
	SourceStatic  ModelSource = "static"
	SourceCommand ModelSource = "command"
)

// EffortStyle tells how a plugin attaches a thinking effort to its startup command.
type EffortStyle string

const (
	// EffortSeparate passes the effort through EffortSpec.Flag.
	EffortSeparate EffortStyle = "separate"
	// EffortModelSuffix appends "-<effort>" to the model ID (Antigravity).
	EffortModelSuffix EffortStyle = "model-suffix"
)

// FirstMessageStyle tells how a plugin receives the first message in its startup command.
// Only dash-safe forms are supported so a message starting with "-" is never parsed as an
// option.
type FirstMessageStyle string

const (
	FirstPositionalAfterDash FirstMessageStyle = "positional-after-dash"
	FirstFlagEquals          FirstMessageStyle = "flag-equals"
)

// Model is one choice of a model list. Efforts lists its thinking efforts. Default is the
// effort that the CLI uses when bbflow adds no effort option.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"`
	Default string   `json:"default,omitempty"`
}

// Catalog is the model list of a plugin. Source names the command that printed it, or is
// empty for a static list. Efforts lists the efforts that the CLI accepts with any model,
// including the CLI default model.
type Catalog struct {
	Type    ID       `json:"type"`
	Source  string   `json:"source"`
	Models  []Model  `json:"models"`
	Efforts []string `json:"efforts"`
}

// UsageWindow is one usage limit of a plan, such as the 5-hour limit.
type UsageWindow struct {
	Label  string  `json:"label"`
	Model  string  `json:"model,omitempty"`
	Used   float64 `json:"used"`
	Resets string  `json:"resets,omitempty"`
}

// UsageGroup is a set of models that share their limits. A group without a name applies
// to all models of the CLI.
type UsageGroup struct {
	Name    string        `json:"name,omitempty"`
	Windows []UsageWindow `json:"windows"`
}

// UsageReport is the usage of the account of one CLI.
type UsageReport struct {
	Plan   string       `json:"plan,omitempty"`
	Groups []UsageGroup `json:"groups"`
}

// Manifest declares the metadata, capabilities, launch options, title command, and
// optional dynamic commands of a CLI plugin. A plugin must declare session, title, or
// both. Built-in-only managed-worktree trust stays a Go interface (WorktreeTruster).
type Manifest struct {
	APIVersion int          `json:"apiVersion"`
	ID         ID           `json:"id"`
	Name       string       `json:"name"`
	Program    string       `json:"program"`
	Session    *SessionSpec `json:"session,omitempty"`
	Title      *TitleSpec   `json:"title,omitempty"`
	Models     *ModelSpec   `json:"models,omitempty"`
	Usage      *UsageSpec   `json:"usage,omitempty"`
}

// HasSession reports whether the plugin can run interactive sessions.
func (m Manifest) HasSession() bool { return m.Session != nil }

// HasTitle reports whether the plugin can generate automatic session titles.
func (m Manifest) HasTitle() bool { return m.Title != nil }

// TitleDisplayName returns the display name used for the plugin in Automatic titles.
func (m Manifest) TitleDisplayName() string {
	if m.Title != nil && m.Title.Name != "" {
		return m.Title.Name
	}
	return m.Name
}

// SessionSpec describes interactive session launch options for a plugin.
type SessionSpec struct {
	PresetArgs   []string          `json:"presetArgs,omitempty"`
	Permissions  []Permission      `json:"permissions,omitempty"`
	FirstMessage *FirstMessageSpec `json:"firstMessage,omitempty"`
}

// TitleSpec describes an automatic session title command for a plugin. The server sends
// the prompt on standard input and parses a line starting with "bbflow-title:" on
// standard output. Model and effort flags from Models are placed between ArgsPrefix and
// ArgsSuffix.
type TitleSpec struct {
	Name          string   `json:"name,omitempty"`
	ArgsPrefix    []string `json:"argsPrefix,omitempty"`
	ArgsSuffix    []string `json:"argsSuffix,omitempty"`
	DefaultModel  string   `json:"defaultModel,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

// ModelSpec describes model selection and optional thinking effort for a plugin.
type ModelSpec struct {
	Source  ModelSource `json:"source"`
	Flag    []string    `json:"flag"`
	Items   []Model     `json:"items,omitempty"`
	Command string      `json:"command,omitempty"`
	Effort  *EffortSpec `json:"effort,omitempty"`
}

// EffortSpec describes thinking effort selection for a plugin.
type EffortSpec struct {
	Style          EffortStyle `json:"style"`
	Flag           []string    `json:"flag,omitempty"`
	DefaultChoices []string    `json:"defaultChoices,omitempty"`
}

// Permission is one choice of the Permissions menu of a plugin.
type Permission struct {
	Value string   `json:"value"`
	Label string   `json:"label"`
	Args  []string `json:"args"`
}

// FirstMessageSpec describes how the startup command passes the first draft message.
type FirstMessageSpec struct {
	Style FirstMessageStyle `json:"style"`
	Flag  string            `json:"flag,omitempty"`
}

// UsageSpec declares that a plugin supports usage limit checks. External plugins specify
// Command; built-in plugins implement UsageChecker directly in Go.
type UsageSpec struct {
	Command string `json:"command,omitempty"`
}

// ModelDescriptor is the client-facing view of ModelSpec (omitting Command and Items).
type ModelDescriptor struct {
	Source ModelSource       `json:"source"`
	Effort *EffortDescriptor `json:"effort,omitempty"`
}

// EffortDescriptor is the client-facing view of EffortSpec.
type EffortDescriptor struct {
	Style          EffortStyle `json:"style"`
	DefaultChoices []string    `json:"defaultChoices,omitempty"`
}

// PermissionDescriptor is the client-facing view of Permission (omitting Args).
type PermissionDescriptor struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Descriptor is the client-facing capability summary of an active plugin. Clients use it
// to render menus and controls without hardcoding CLI names or building shell commands.
type Descriptor struct {
	ID            ID                     `json:"id"`
	Name          string                 `json:"name"`
	Origin        Origin                 `json:"origin"`
	Program       string                 `json:"program"`
	HasSession    bool                   `json:"hasSession,omitempty"`
	HasTitle      bool                   `json:"hasTitle,omitempty"`
	TitleUsesPath bool                   `json:"titleUsesPath,omitempty"`
	Models        *ModelDescriptor       `json:"models,omitempty"`
	Permissions   []PermissionDescriptor `json:"permissions,omitempty"`
	FirstMessage  bool                   `json:"firstMessage,omitempty"`
	HasUsage      bool                   `json:"hasUsage,omitempty"`
}

// Describe returns the client-facing Descriptor of a plugin.
func Describe(p Plugin) Descriptor {
	m := p.Manifest()
	d := Descriptor{
		ID:            m.ID,
		Name:          m.Name,
		Origin:        p.Origin(),
		Program:       m.Program,
		HasSession:    m.HasSession(),
		HasTitle:      m.HasTitle(),
		TitleUsesPath: m.HasTitle() && m.HasSession(),
		FirstMessage:  m.Session != nil && m.Session.FirstMessage != nil,
		HasUsage:      m.Usage != nil,
	}
	if m.Models != nil {
		md := &ModelDescriptor{Source: m.Models.Source}
		if m.Models.Effort != nil {
			md.Effort = &EffortDescriptor{
				Style:          m.Models.Effort.Style,
				DefaultChoices: m.Models.Effort.DefaultChoices,
			}
		}
		d.Models = md
	}
	if m.Session != nil && len(m.Session.Permissions) > 0 {
		d.Permissions = make([]PermissionDescriptor, len(m.Session.Permissions))
		for i, perm := range m.Session.Permissions {
			d.Permissions[i] = PermissionDescriptor{Value: perm.Value, Label: perm.Label}
		}
	}
	return d
}

// Plugin is the base interface implemented by every built-in and external CLI plugin.
type Plugin interface {
	Manifest() Manifest
	Origin() Origin
}

// ModelLister is implemented by plugins with dynamic model discovery.
type ModelLister interface {
	ListModels(ctx context.Context, run Runner, program string) (Catalog, error)
}

// UsageChecker is implemented by plugins that can query account usage limits.
type UsageChecker interface {
	CheckUsage(ctx context.Context, run Runner, program string) (UsageReport, error)
}

// WorktreeTruster is a built-in-only interface for Antigravity managed-worktree folder
// trust. External plugins must not implement it. TrustWorktreeArgs returns the formatted
// options that trust the workspace for one session.
type WorktreeTruster interface {
	TrustWorktreeArgs(workspace string) string
}

// Runner executes non-interactive CLI commands in an empty temporary folder with the
// server shell environment, timeout, stdout/stderr limits, and process-group cleanup.
type Runner interface {
	Exec(ctx context.Context, command string, extraEnv []string, timeout time.Duration, limit int) (string, error)
	ExecUntil(ctx context.Context, command, input string, done func([]byte) bool, timeout time.Duration, limit int) (string, error)
}

// The limits of a model list command and of a usage command.
const (
	ModelListTimeout = 30 * time.Second
	ModelListLimit   = 4 << 20
	UsageTimeout     = 20 * time.Second
	UsageLimit       = 1 << 20
)
