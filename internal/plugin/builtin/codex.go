package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"bbflow/internal/plugin"
)

// Codex is the built-in plugin for the Codex CLI.
type Codex struct{}

var codexEfforts = []string{"low", "medium", "high", "xhigh", "max"}

func (Codex) Origin() plugin.Origin { return plugin.OriginBuiltin }

func (Codex) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		ID:         CodexID,
		Name:       "Codex",
		Program:    "codex",
		Session: &plugin.SessionSpec{
			PresetArgs: []string{"--no-alt-screen"},
			Permissions: []plugin.Permission{
				{Value: "ask", Label: "Ask for approval", Args: []string{"--sandbox", "workspace-write", "--ask-for-approval", "on-request", "-c", "approvals_reviewer=user"}},
				{Value: "approve-for-me", Label: "Approve for me", Args: []string{"--approve-for-me"}},
				{Value: "read-only", Label: "Read Only", Args: []string{"--sandbox", "read-only", "--ask-for-approval", "on-request", "-c", "approvals_reviewer=user"}},
				{Value: "full-access", Label: "Full Access", Args: []string{"--sandbox", "danger-full-access", "--ask-for-approval", "never"}},
			},
			FirstMessage: &plugin.FirstMessageSpec{Style: plugin.FirstPositionalAfterDash},
		},
		Title: &plugin.TitleSpec{
			Name: "Codex",
			ArgsPrefix: []string{
				"exec", "--skip-git-repo-check", "--ephemeral", "--ignore-user-config", "--ignore-rules",
				"--sandbox", "read-only", "--disable", "shell_tool", "--disable", "unified_exec", "--disable", "view_image", "--disable", "code_mode_host",
				"--disable", "apps", "--disable", "plugins", "--disable", "hooks", "--disable", "multi_agent", "--disable", "browser_use", "--disable", "computer_use",
				"--disable", "image_generation", "--disable", "mentions_v2", "-c", "web_search=disabled",
			},
			ArgsSuffix:    []string{"-"},
			DefaultModel:  "gpt-6-luna",
			DefaultEffort: "low",
		},
		Models: &plugin.ModelSpec{
			Source: plugin.SourceCommand,
			Flag:   []string{"--model", "{model}"},
			Effort: &plugin.EffortSpec{
				Style:          plugin.EffortSeparate,
				Flag:           []string{"-c", "model_reasoning_effort={effort}"},
				DefaultChoices: slices.Clone(codexEfforts),
			},
		},
		Usage: &plugin.UsageSpec{},
	}
}

// ListModels runs `codex debug models` and parses the JSON model catalog.
func (Codex) ListModels(ctx context.Context, run plugin.Runner, program string) (plugin.Catalog, error) {
	exe := plugin.ResolveProgram(Codex{}.Manifest(), program)
	command := exe + " debug models"
	output, err := run.Exec(ctx, command, "", nil, modelListTimeout, modelListOutput)
	if err != nil {
		return plugin.Catalog{}, fmt.Errorf("Codex did not list its models: %w", err)
	}
	catalog, err := ParseCodexModels([]byte(output))
	if err != nil {
		return plugin.Catalog{}, fmt.Errorf("cannot read the output of %s: %w", command, err)
	}
	catalog.Source = command
	return catalog, nil
}

// ParseCodexModels reads the JSON catalog of `codex debug models`.
func ParseCodexModels(output []byte) (plugin.Catalog, error) {
	catalog := plugin.Catalog{Type: CodexID, Source: "codex debug models", Models: []plugin.Model{}, Efforts: slices.Clone(codexEfforts)}
	var data struct {
		Models []struct {
			Slug       string `json:"slug"`
			Name       string `json:"display_name"`
			Visibility string `json:"visibility"`
			Default    string `json:"default_reasoning_level"`
			Levels     []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(output, &data); err != nil {
		return catalog, fmt.Errorf("read the Codex model list: %w", err)
	}
	for _, m := range data.Models {
		if m.Visibility != "list" || !plugin.ValidModelName(m.Slug) {
			continue
		}
		model := plugin.Model{ID: m.Slug, Name: m.Slug, Efforts: []string{}}
		for _, level := range m.Levels {
			if plugin.ValidEffortName(level.Effort) {
				model.Efforts = append(model.Efforts, level.Effort)
			}
		}
		if slices.Contains(model.Efforts, m.Default) {
			model.Default = m.Default
		}
		catalog.Models = append(catalog.Models, model)
	}
	if len(catalog.Models) == 0 {
		return catalog, errors.New("the list has no models")
	}
	return catalog, nil
}

const codexUsageRequests = `{"method":"initialize","id":0,"params":{"clientInfo":{"name":"bbflow","version":"1"}}}
{"method":"initialized"}
{"method":"account/rateLimits/read","id":1}
`

// CodexDone accepts the reply of the rate limit request of codexUsageRequests.
func CodexDone(line []byte) bool {
	var reply struct {
		ID json.RawMessage `json:"id"`
	}
	return json.Unmarshal(line, &reply) == nil && string(reply.ID) == "1"
}

// CheckUsage opens a JSON-RPC session with `codex app-server` and reads account rate
// limits.
func (Codex) CheckUsage(ctx context.Context, run plugin.Runner, program string, _ time.Time) (plugin.UsageReport, error) {
	exe := plugin.ResolveProgram(Codex{}.Manifest(), program)
	command := exe + " app-server"
	output, err := run.ExecUntil(ctx, command, codexUsageRequests, CodexDone, usageTimeout, usageOutput)
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	report, err := ParseCodexUsage([]byte(output))
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	return report, nil
}

type codexWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins int     `json:"windowDurationMins"`
	ResetsAt           int64   `json:"resetsAt"`
}

type codexReply struct {
	Result *struct {
		RateLimits *struct {
			Primary   *codexWindow `json:"primary"`
			Secondary *codexWindow `json:"secondary"`
			PlanType  string       `json:"planType"`
		} `json:"rateLimits"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ParseCodexUsage reads the JSON-RPC reply line of account/rateLimits/read.
func ParseCodexUsage(output []byte) (plugin.UsageReport, error) {
	for line := range bytes.Lines(output) {
		if !CodexDone(bytes.TrimSpace(line)) {
			continue
		}
		var reply codexReply
		if err := json.Unmarshal(line, &reply); err != nil {
			return plugin.UsageReport{}, fmt.Errorf("cannot read the rate limits of Codex: %w", err)
		}
		if reply.Error != nil {
			return plugin.UsageReport{}, fmt.Errorf("Codex did not read its rate limits: %s", reply.Error.Message)
		}
		if reply.Result == nil || reply.Result.RateLimits == nil {
			return plugin.UsageReport{}, errors.New("Codex reports no rate limits for this account")
		}
		limits := reply.Result.RateLimits
		var windows []plugin.UsageWindow
		for _, w := range []*codexWindow{limits.Primary, limits.Secondary} {
			if w == nil {
				continue
			}
			window := plugin.UsageWindow{Label: lengthLabel(w.WindowDurationMins), Used: percent(w.UsedPercent)}
			if w.ResetsAt > 0 {
				window.Resets = time.Unix(w.ResetsAt, 0).UTC().Format(time.RFC3339)
			}
			windows = append(windows, window)
		}
		if len(windows) == 0 {
			return plugin.UsageReport{}, errors.New("Codex reports no rate limits for this account")
		}
		plan := limits.PlanType
		if plan == "unknown" {
			plan = ""
		}
		return plugin.UsageReport{Plan: plan, Groups: []plugin.UsageGroup{{Windows: windows}}}, nil
	}
	return plugin.UsageReport{}, errors.New("Codex did not answer the rate limit request")
}
