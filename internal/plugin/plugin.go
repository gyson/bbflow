// Package plugin defines the CLI plugin contract, manifest validation, command builder,
// and registry shared by built-in and external agent CLIs.
package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// CurrentAPIVersion is the supported manifest schema version.
const CurrentAPIVersion = 1

// FirstMessage choices for a tool: pass the draft message in the startup command, or keep
// it in the message editor for the user to send.
const (
	FirstArgument = "argument"
	FirstManual   = "manual"
)

// ID identifies a CLI plugin. Built-in plugin IDs are bare lowercase slugs without a
// slash (such as "codex", "claude", "agy", "apple"). External plugin IDs use the
// namespaced form "<namespace>/<name>" (such as "community/code-puppy").
type ID string

// Origin tells where a tool or plugin comes from.
type Origin string

const (
	OriginBuiltin  Origin = "builtin"
	OriginExternal Origin = "external"
)

// InputID identifies a launch input of a plugin, such as "issue". It is unique in its
// manifest.
type InputID string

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
	// EffortModelSuffix appends "-<effort>" to the model ID, as Antigravity names its
	// models.
	EffortModelSuffix EffortStyle = "model-suffix"
)

// MessageArgStyle tells how a command of a plugin receives message text as an argument:
// the first message in the startup command, or the title request in the title command.
// Only dash-safe forms are supported so a message starting with "-" is never parsed as an
// option.
type MessageArgStyle string

const (
	MessageArgPositionalAfterDash MessageArgStyle = "positional-after-dash"
	MessageArgFlagEquals          MessageArgStyle = "flag-equals"
)

// Model is one choice of a model list. Efforts lists its thinking efforts. Default is the
// effort that the CLI uses when bbflow adds no effort option.
type Model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts"`
	Default string   `json:"default,omitempty"`
}

// ModelItem is one model of a static list in a manifest. Unlike Model, its JSON leaves
// out empty efforts, so a saved manifest is not larger than its file.
type ModelItem struct {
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

// UnmarshalJSON requires a number in used. A missing used or null would read as 0, which
// shows as a limit with all of it left.
func (w *UsageWindow) UnmarshalJSON(data []byte) error {
	type plain UsageWindow
	var window struct {
		plain
		Used *float64 `json:"used"`
	}
	if err := json.Unmarshal(data, &window); err != nil {
		return err
	}
	if window.Used == nil {
		return errors.New("a usage window needs a number in used")
	}
	*w = UsageWindow(window.plain)
	w.Used = *window.Used
	return nil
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
// both. Built-in and external plugins use the same format.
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
	PresetArgs   []string        `json:"presetArgs,omitempty"`
	Permissions  []Permission    `json:"permissions,omitempty"`
	FirstMessage *MessageArgSpec `json:"firstMessage,omitempty"`
	Inputs       []Input         `json:"inputs,omitempty"`
	Chat         *ChatSpec       `json:"chat,omitempty"`
}

// ChatFormat names the output format of a chat turn, which the server parses.
type ChatFormat string

// The chat formats.
const (
	// ChatClaudeStreamJSON is the output of claude -p --output-format stream-json --verbose.
	ChatClaudeStreamJSON ChatFormat = "claude-stream-json"
	// ChatCodexJSON is the output of codex exec --json.
	ChatCodexJSON ChatFormat = "codex-json"
	// ChatPiJSON is the output of pi -p --mode json.
	ChatPiJSON ChatFormat = "pi-json"
	// ChatAgyStreamJSON is the output of agy --print --output-format stream-json.
	ChatAgyStreamJSON ChatFormat = "agy-stream-json"
)

// ChatFormats lists the chat formats that the server parses.
var ChatFormats = []ChatFormat{ChatClaudeStreamJSON, ChatCodexJSON, ChatPiJSON, ChatAgyStreamJSON}

// ChatSpec describes chat sessions. Each message of a chat runs the CLI once, without an
// interactive terminal. Args make the CLI print its steps and its result in Format.
// Resume continues the native session of the CLI, and its {id} is the native session ID
// that the earlier turns printed. Handoff gives a turn without Resume read access to the
// handoff folder, and its {folder} is the path of that folder. A chat needs FirstMessage,
// because the message is the prompt argument of each turn. Message replaces
// FirstMessage in a chat turn, for a CLI that takes the prompt of its print mode in
// another way.
type ChatSpec struct {
	Format  ChatFormat      `json:"format"`
	Args    []string        `json:"args"`
	Resume  []string        `json:"resume"`
	Handoff []string        `json:"handoff,omitempty"`
	Message *MessageArgSpec `json:"message,omitempty"`
}

// Input is a text value that each start of the plugin needs, such as the issue that the
// CLI works on. A draft and a new terminal cannot start without it. Flag is an
// argument list with {value} once.
type Input struct {
	ID    InputID  `json:"id"`
	Label string   `json:"label"`
	Flag  []string `json:"flag"`
}

// TitleSpec describes an automatic session title command for a plugin. The server sends
// the request on standard input and parses a line starting with "bbflow-title:" on
// standard output. Model and effort flags from Models are placed between ArgsPrefix and
// ArgsSuffix. With Prompt, the command ends with an argument that reads the request from
// standard input with "$(cat)".
type TitleSpec struct {
	Name          string          `json:"name,omitempty"`
	ArgsPrefix    []string        `json:"argsPrefix,omitempty"`
	ArgsSuffix    []string        `json:"argsSuffix,omitempty"`
	Prompt        *MessageArgSpec `json:"prompt,omitempty"`
	DefaultModel  string          `json:"defaultModel,omitempty"`
	DefaultEffort string          `json:"defaultEffort,omitempty"`
}

// ModelSpec describes model selection and optional thinking effort for a plugin.
type ModelSpec struct {
	Source  ModelSource `json:"source"`
	Flag    []string    `json:"flag"`
	Items   []ModelItem `json:"items,omitempty"`
	Command string      `json:"command,omitempty"`
	Format  Format      `json:"format,omitempty"`
	Effort  *EffortSpec `json:"effort,omitempty"`
}

// EffortSpec describes thinking effort selection for a plugin.
type EffortSpec struct {
	Style          EffortStyle `json:"style"`
	Flag           []string    `json:"flag,omitempty"`
	DefaultChoices []string    `json:"defaultChoices,omitempty"`
}

// Permission is one choice of the Permissions menu of a plugin. Without args, its JSON has
// no args key, so a saved manifest is not larger than its file.
type Permission struct {
	Value string   `json:"value"`
	Label string   `json:"label"`
	Args  []string `json:"args,omitempty"`
}

// MessageArgSpec describes how a command passes message text as its last argument.
type MessageArgSpec struct {
	Style MessageArgStyle `json:"style"`
	Flag  string          `json:"flag,omitempty"`
}

// UsageSpec declares the usage limit check of a plugin. Command prints a UsageReport as
// JSON, or the output of Format.
type UsageSpec struct {
	Command string `json:"command"`
	Format  Format `json:"format,omitempty"`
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

// InputDescriptor is the client-facing view of Input (omitting Flag).
type InputDescriptor struct {
	ID    InputID `json:"id"`
	Label string  `json:"label"`
}

// Descriptor is the client-facing capability summary of an active plugin. Clients use it
// to render menus and controls without hardcoding CLI names or building shell commands.
type Descriptor struct {
	ID               ID                     `json:"id"`
	Name             string                 `json:"name"`
	Origin           Origin                 `json:"origin"`
	Program          string                 `json:"program"`
	HasSession       bool                   `json:"hasSession,omitempty"`
	HasTitle         bool                   `json:"hasTitle,omitempty"`
	TitleUsesPath    bool                   `json:"titleUsesPath,omitempty"`
	TitleInArguments bool                   `json:"titleInArguments,omitempty"`
	Models           *ModelDescriptor       `json:"models,omitempty"`
	Permissions      []PermissionDescriptor `json:"permissions,omitempty"`
	Inputs           []InputDescriptor      `json:"inputs,omitempty"`
	FirstMessage     bool                   `json:"firstMessage,omitempty"`
	Chat             bool                   `json:"chat,omitempty"`
	HasUsage         bool                   `json:"hasUsage,omitempty"`
}

// Describe returns the client-facing Descriptor of a plugin.
func Describe(p *Plugin) Descriptor {
	m := p.Manifest()
	d := Descriptor{
		ID:               m.ID,
		Name:             m.Name,
		Origin:           p.Origin(),
		Program:          m.Program,
		HasSession:       m.HasSession(),
		HasTitle:         m.HasTitle(),
		TitleUsesPath:    m.HasTitle() && m.HasSession(),
		TitleInArguments: m.Title != nil && m.Title.Prompt != nil,
		FirstMessage:     m.Session != nil && m.Session.FirstMessage != nil,
		Chat:             m.Session != nil && m.Session.Chat != nil,
		HasUsage:         m.Usage != nil,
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
	if m.Session != nil && len(m.Session.Inputs) > 0 {
		d.Inputs = make([]InputDescriptor, len(m.Session.Inputs))
		for i, input := range m.Session.Inputs {
			d.Inputs[i] = InputDescriptor{ID: input.ID, Label: input.Label}
		}
	}
	return d
}

// Plugin is an active CLI plugin: a valid manifest and its origin. Its model list and its
// usage check run the commands of its manifest.
type Plugin struct {
	manifest Manifest
	origin   Origin
}

// NewExternal returns the plugin of a manifest that ValidateManifest accepted for
// OriginExternal.
func NewExternal(m Manifest) *Plugin {
	return &Plugin{manifest: m, origin: OriginExternal}
}

func (p *Plugin) Manifest() Manifest { return p.manifest }
func (p *Plugin) Origin() Origin     { return p.origin }

// Runner executes non-interactive CLI commands in an empty temporary folder with the
// server shell environment, timeout, stdout/stderr limits, and process-group cleanup.
type Runner interface {
	Exec(ctx context.Context, command string, extraEnv []string, timeout time.Duration, limit int) (string, error)
	ExecUntil(ctx context.Context, command, input string, done func([]byte) bool, extraEnv []string, timeout time.Duration, limit int) (string, error)
}

// The limits of a model list command and of a usage command.
const (
	ModelListTimeout = 30 * time.Second
	ModelListLimit   = 4 << 20
	UsageTimeout     = 20 * time.Second
	UsageLimit       = 1 << 20
)
