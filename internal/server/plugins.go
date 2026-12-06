package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
)

// serverRunner executes plugin model-list and usage commands through the server's
// existing runCLI and runUntil helpers (empty temporary folder, server shell PATH,
// timeout, output caps, and process-group termination).
type serverRunner struct{}

func (serverRunner) Exec(ctx context.Context, command, input string, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	return runCLIWithEnv(ctx, command, input, extraEnv, timeout, limit)
}

func (serverRunner) ExecUntil(ctx context.Context, command, input string, done func([]byte) bool, timeout time.Duration, limit int) (string, error) {
	return runUntil(ctx, command, input, done, timeout, limit)
}

// cliRunner is the Runner passed to plugin ModelLister and UsageChecker methods. Tests
// may replace it.
var cliRunner plugin.Runner = serverRunner{}

// registry returns the active plugin registry built from built-in plugins and the
// external manifests stored in SQLite.
func (s *Server) registry() (*plugin.Registry, history.Settings, error) {
	if s.store == nil {
		reg, err := builtin.Registry(nil)
		return reg, history.Settings{}, err
	}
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
	reg, _, err := s.registry()
	if err != nil {
		return protocol.PluginList{}, err
	}
	return protocol.PluginList{
		Revision: s.plugins.Load(),
		Plugins:  reg.Descriptors(),
	}, nil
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
		if req.Model != "" || req.Effort != "" || req.Permission != "" {
			return protocol.ToolPreview{Error: "a custom tool or Shell has no model, effort, or permissions; put them in its command"}, nil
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
	plug := reg.Get(plugin.ID(req.ToolType))
	if plug == nil {
		return protocol.ToolPreview{Error: fmt.Sprintf("plugin %q is not installed", req.ToolType)}, nil
	}
	m := plug.Manifest()
	if !m.HasSession() {
		return protocol.ToolPreview{Error: fmt.Sprintf("%s does not support interactive sessions", m.Name)}, nil
	}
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
	command := plugin.BuildCommand(m, base, req.Model, req.Effort, req.Permission)
	if err := plugin.ValidateCommand(command); err != nil {
		return protocol.ToolPreview{Command: command, Error: err.Error()}, nil
	}
	return protocol.ToolPreview{Command: command}, nil
}

// addPlugin installs or updates an external CLI plugin in SQLite, invalidates cached
// models and usage for its ID, and advances the plugin revision for live browser views.
func (s *Server) addPlugin(req *protocol.Request) (protocol.PluginAddResult, error) {
	if req.Plugin == nil {
		return protocol.PluginAddResult{}, errors.New("missing plugin manifest")
	}
	settings, added, err := s.store.AddPlugin(*req.Plugin, req.Enable, req.ResetInvalidDefaults)
	if err != nil {
		return protocol.PluginAddResult{}, err
	}
	kind := string(req.Plugin.ID)
	s.models.clear(kind)
	s.usage.clear(kind)
	rev := s.plugins.Add(1)
	return protocol.PluginAddResult{
		Settings:        settings,
		Added:           added,
		PluginsRevision: rev,
	}, nil
}

// removePlugin uninstalls an external CLI plugin from SQLite, invalidates cached models
// and usage for its ID, and advances the plugin revision for live browser views.
func (s *Server) removePlugin(id plugin.ID) (protocol.PluginRemoveResult, error) {
	settings, name, titleReset, err := s.store.RemovePlugin(id)
	if err != nil {
		return protocol.PluginRemoveResult{}, err
	}
	kind := string(id)
	s.models.clear(kind)
	s.usage.clear(kind)
	rev := s.plugins.Add(1)
	return protocol.PluginRemoveResult{
		Settings:        settings,
		Name:            name,
		TitleReset:      titleReset,
		PluginsRevision: rev,
	}, nil
}
