package plugin

import "errors"

// manifestV1 is a manifest of apiVersion 1, the format of bbflow 0.0.40 and earlier. In
// that format, session holds the terminal command and the permission modes, session.chat
// adds its arguments to the terminal command, and models holds the arguments of the
// model and of the effort. bbflow reads the format and converts it with upgrade. It
// saves each manifest in the current format.
type manifestV1 struct {
	APIVersion int        `json:"apiVersion"`
	ID         ID         `json:"id"`
	Name       string     `json:"name"`
	Program    string     `json:"program"`
	Session    *sessionV1 `json:"session,omitempty"`
	Title      *titleV1   `json:"title,omitempty"`
	Models     *modelsV1  `json:"models,omitempty"`
	Usage      *UsageSpec `json:"usage,omitempty"`
}

type sessionV1 struct {
	PresetArgs   []string        `json:"presetArgs,omitempty"`
	Permissions  []permissionV1  `json:"permissions,omitempty"`
	FirstMessage *MessageArgSpec `json:"firstMessage,omitempty"`
	Inputs       []inputV1       `json:"inputs,omitempty"`
	Chat         *chatV1         `json:"chat,omitempty"`
}

type permissionV1 struct {
	Value string   `json:"value"`
	Label string   `json:"label"`
	Args  []string `json:"args,omitempty"`
}

type inputV1 struct {
	ID    InputID  `json:"id"`
	Label string   `json:"label"`
	Flag  []string `json:"flag"`
}

type chatV1 struct {
	Args    []string        `json:"args"`
	Resume  []string        `json:"resume"`
	Handoff []string        `json:"handoff,omitempty"`
	Message *MessageArgSpec `json:"message,omitempty"`
}

type titleV1 struct {
	Name          string          `json:"name,omitempty"`
	ArgsPrefix    []string        `json:"argsPrefix,omitempty"`
	ArgsSuffix    []string        `json:"argsSuffix,omitempty"`
	Prompt        *MessageArgSpec `json:"prompt,omitempty"`
	DefaultModel  string          `json:"defaultModel,omitempty"`
	DefaultEffort string          `json:"defaultEffort,omitempty"`
}

type modelsV1 struct {
	Source  ModelSource `json:"source"`
	Flag    []string    `json:"flag"`
	Items   []ModelItem `json:"items,omitempty"`
	Command string      `json:"command,omitempty"`
	Format  Format      `json:"format,omitempty"`
	Effort  *effortV1   `json:"effort,omitempty"`
}

type effortV1 struct {
	Style          EffortStyle `json:"style"`
	Flag           []string    `json:"flag,omitempty"`
	DefaultChoices []string    `json:"defaultChoices,omitempty"`
}

// check returns the errors of the rules of version 1 that the conversion would hide. A
// converted chat gets session.presetArgs and session.firstMessage, so it can pass the
// rules of the current format without session.chat.args, the options of its print mode.
func (v manifestV1) check() []error {
	if v.Session == nil || v.Session.Chat == nil {
		return nil
	}
	var errs []error
	if v.Session.FirstMessage == nil {
		errs = append(errs, errors.New("session.chat requires session.firstMessage"))
	}
	if len(v.Session.Chat.Args) == 0 {
		errs = append(errs, errors.New("session.chat.args is required"))
	}
	return errs
}

// upgrade returns the manifest in the current format. Each command of the result has the
// text of the command of version 1: a chat turn keeps session.presetArgs before its
// options and chat.args after them. A missing chat.message becomes
// session.firstMessage, as version 1 read it.
func (v manifestV1) upgrade() Manifest {
	m := Manifest{APIVersion: CurrentAPIVersion, ID: v.ID, Name: v.Name, Program: v.Program, Usage: v.Usage}
	var model *Binding
	var effort *EffortBinding
	if v.Models != nil {
		m.Models = &ModelSpec{Source: v.Models.Source, Items: v.Models.Items, Command: v.Models.Command, Format: v.Models.Format}
		model = &Binding{Args: v.Models.Flag}
		if v.Models.Effort != nil {
			m.Models.Efforts = v.Models.Effort.DefaultChoices
			effort = &EffortBinding{Style: v.Models.Effort.Style, Args: v.Models.Effort.Flag}
		}
	}
	if s := v.Session; s != nil {
		terminal := ModeSpec{Args: s.PresetArgs, Model: model, Effort: effort, Message: s.FirstMessage}
		if len(s.Permissions) > 0 {
			terminal.Permissions = make(map[string]Binding, len(s.Permissions))
		}
		for _, permission := range s.Permissions {
			m.Permissions = append(m.Permissions, Permission{ID: permission.Value, Label: permission.Label})
			terminal.Permissions[permission.Value] = Binding{Args: permission.Args}
		}
		if len(s.Inputs) > 0 {
			terminal.Inputs = make(map[InputID]Binding, len(s.Inputs))
		}
		for _, input := range s.Inputs {
			m.Inputs = append(m.Inputs, Input{ID: input.ID, Label: input.Label})
			terminal.Inputs[input.ID] = Binding{Args: input.Flag}
		}
		m.Terminal = &TerminalSpec{ModeSpec: terminal}
		if c := s.Chat; c != nil {
			chat := terminal
			chat.ArgsSuffix = c.Args
			if c.Message != nil {
				chat.Message = c.Message
			}
			m.Chat = &ChatSpec{ModeSpec: chat, Resume: c.Resume, Handoff: c.Handoff}
		}
	}
	if t := v.Title; t != nil {
		m.Title = &TitleSpec{
			Name: t.Name, Args: t.ArgsPrefix, Model: model, Effort: effort, ArgsSuffix: t.ArgsSuffix,
			Message: t.Prompt, DefaultModel: t.DefaultModel, DefaultEffort: t.DefaultEffort,
		}
	}
	return m
}
