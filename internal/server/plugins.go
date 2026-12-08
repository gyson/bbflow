package server

import (
	"context"
	"errors"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// CLIRunner runs the commands of plugins with runCLI and runUntil: in an empty temporary
// folder, with /bin/sh, a time limit, an output limit, and a stop of the whole process
// group. bbflow plugin validate --test-commands uses it too.
type CLIRunner struct{}

func (CLIRunner) Exec(ctx context.Context, command string, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	return runCLI(ctx, posixShell, command, "", extraEnv, timeout, limit)
}

func (CLIRunner) ExecUntil(ctx context.Context, command, input string, done func([]byte) bool, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	return runUntil(ctx, command, input, done, extraEnv, timeout, limit)
}

// registry returns the active plugin registry built from built-in plugins and the
// external manifests stored in SQLite.
func (s *Server) registry() (*plugin.Registry, history.Settings, error) {
	settings, err := s.store.Settings()
	if err != nil {
		return nil, history.Settings{}, err
	}
	reg, err := settings.Registry()
	return reg, settings, err
}

// listPlugins returns descriptors for every active built-in and external plugin and the
// server's current plugin revision.
func (s *Server) listPlugins() (protocol.PluginList, error) {
	// The revision comes before the manifests, so old descriptors never get a new revision.
	revision := s.plugins.Load()
	reg, _, err := s.registry()
	if err != nil {
		return protocol.PluginList{}, err
	}
	return protocol.PluginList{Revision: revision, Plugins: reg.Descriptors()}, nil
}

// previewTool builds a startup or title command preview using the server's single Go
// command builder. Input validation errors (such as an invalid CLI path or model name)
// are returned in ToolPreview.Error so forms can show them inline.
func (s *Server) previewTool(req *protocol.Request) (protocol.ToolPreview, error) {
	if req.TitleTool != "" {
		switch req.TitleTool {
		case "none":
			return protocol.ToolPreview{}, nil
		case "custom":
			if err := history.ValidateTitleCommand(req.Base); err != nil {
				return protocol.ToolPreview{Command: req.Base, Error: err.Error()}, nil
			}
			return protocol.ToolPreview{Command: req.Base}, nil
		}
		reg, settings, err := s.registry()
		if err != nil {
			return protocol.ToolPreview{}, err
		}
		tool, err := findTitleToolFor(reg, history.TitleChoice{
			Tool:   req.TitleTool,
			Model:  req.Model,
			Effort: req.Effort,
		}, toolPrograms(settings))
		if err != nil {
			return protocol.ToolPreview{Error: err.Error()}, nil
		}
		return protocol.ToolPreview{Command: tool.Command}, nil
	}
	if req.ToolType == "" || req.ToolType == plugin.Custom {
		if req.Model != "" || req.Effort != "" || req.Permission != "" || len(req.Inputs) > 0 {
			return protocol.ToolPreview{Error: history.ErrToolOptions.Error()}, nil
		}
		if err := plugin.ValidateCommand(req.Base); err != nil {
			return protocol.ToolPreview{Command: req.Base, Error: err.Error()}, nil
		}
		return protocol.ToolPreview{Command: req.Base}, nil
	}
	reg, _, err := s.registry()
	if err != nil {
		return protocol.ToolPreview{}, err
	}
	plug, err := history.SessionPlugin(reg, req.ToolType)
	if err != nil {
		return protocol.ToolPreview{Error: err.Error()}, nil
	}
	m := plug.Manifest()
	base := req.Base
	if base != "" {
		if err := plugin.ValidateCommand(base); err != nil {
			return protocol.ToolPreview{Command: base, Error: err.Error()}, nil
		}
	} else {
		if err := plugin.ValidPath(req.Path); err != nil {
			return protocol.ToolPreview{Error: err.Error()}, nil
		}
		base = plugin.BaseCommand(m, req.Path)
	}
	if err := plugin.ValidateChoices(m, req.Model, req.Effort, req.Permission); err != nil {
		return protocol.ToolPreview{Command: base, Error: err.Error()}, nil
	}
	// A draft can lack the value of an input until its start, so the preview shows the
	// command with the values that it has.
	inputs := plugin.FilledInputs(req.Inputs)
	if err := plugin.ValidateInputs(m, inputs, false); err != nil {
		return protocol.ToolPreview{Command: base, Error: err.Error()}, nil
	}
	command := plugin.WithInputs(m, plugin.BuildCommand(m, base, req.Model, req.Effort, req.Permission), inputs)
	if err := plugin.ValidateCommand(command); err != nil {
		return protocol.ToolPreview{Command: command, Error: err.Error()}, nil
	}
	return protocol.ToolPreview{Command: command}, nil
}

// requestManifest parses the manifest of plugin-check or plugin-add as bbflow plugin
// add parses a file.
func requestManifest(req *protocol.Request) (plugin.Manifest, error) {
	if len(req.Plugin) == 0 {
		return plugin.Manifest{}, errors.New("missing plugin manifest")
	}
	return plugin.ParseManifest(req.Plugin)
}

// checkPlugin tells what plugin-add would do with a manifest. It saves nothing, and it
// runs no command of the manifest.
func (s *Server) checkPlugin(req *protocol.Request) (protocol.PluginCheck, error) {
	m, err := requestManifest(req)
	if err != nil {
		return protocol.PluginCheck{}, err
	}
	settings, err := s.store.Settings()
	if err != nil {
		return protocol.PluginCheck{}, err
	}
	// An update keeps the CLI path of the plugin tool, so the commands use it.
	path := settings.PluginPath(m.ID)
	check := protocol.PluginCheck{Plugin: plugin.Describe(plugin.NewExternal(m))}
	if m.HasSession() {
		check.Session = plugin.BaseCommand(m, path)
	}
	if m.HasTitle() {
		check.Title = plugin.TitleCommand(m, path, m.Title.DefaultModel, m.Title.DefaultEffort)
	}
	if m.Models != nil {
		check.Models = m.Models.Command
	}
	if m.Usage != nil {
		check.Usage = m.Usage.Command
	}
	check.Update, err = s.store.CheckPlugin(m)
	var invalid *history.InvalidDefaultsError
	if errors.As(err, &invalid) {
		check.Reset = invalid.Reason + "; reset invalid defaults to " + invalid.Reset
	} else if err != nil {
		return protocol.PluginCheck{}, err
	}
	return check, nil
}

// addPlugin installs or updates an external CLI plugin in SQLite. The new plugin revision
// drops all cached model lists and usage reports, and it tells the open views.
func (s *Server) addPlugin(req *protocol.Request) (protocol.PluginAddResult, error) {
	m, err := requestManifest(req)
	if err != nil {
		return protocol.PluginAddResult{}, err
	}
	settings, added, err := s.store.AddPlugin(m, req.Enable, req.ResetInvalidDefaults)
	if err != nil {
		return protocol.PluginAddResult{}, err
	}
	rev := s.plugins.Add(1)
	return protocol.PluginAddResult{
		Settings:        settings,
		Added:           added,
		PluginsRevision: rev,
	}, nil
}

// removePlugin uninstalls an external CLI plugin from SQLite. The new plugin revision
// drops all cached model lists and usage reports, and it tells the open views.
func (s *Server) removePlugin(id plugin.ID) (protocol.PluginRemoveResult, error) {
	settings, name, titleReset, err := s.store.RemovePlugin(id)
	if err != nil {
		return protocol.PluginRemoveResult{}, err
	}
	rev := s.plugins.Add(1)
	return protocol.PluginRemoveResult{
		Settings:        settings,
		Name:            name,
		TitleReset:      titleReset,
		PluginsRevision: rev,
	}, nil
}
