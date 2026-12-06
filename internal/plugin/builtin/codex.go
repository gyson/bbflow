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

// parseCodexModels reads the JSON catalog of `codex debug models`. The efforts of the
// list are the default choices of the manifest.
func parseCodexModels(output []byte) (plugin.Catalog, error) {
	catalog := plugin.Catalog{Models: []plugin.Model{}}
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

// codexDone accepts the reply of the rate limit request of codexUsageRequests.
func codexDone(line []byte) bool {
	var reply struct {
		ID json.RawMessage `json:"id"`
	}
	return json.Unmarshal(line, &reply) == nil && string(reply.ID) == "1"
}

// codexUsage opens a JSON-RPC session with `codex app-server` and reads the rate limits
// of the account. program is the Codex CLI.
func codexUsage(ctx context.Context, run plugin.Runner, program string) (plugin.UsageReport, error) {
	command := plugin.FormatArg(program) + " app-server"
	output, err := run.ExecUntil(ctx, command, codexUsageRequests, codexDone, plugin.UsageTimeout, plugin.UsageLimit)
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	report, err := parseCodexUsage([]byte(output))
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

// parseCodexUsage reads the JSON-RPC reply line of account/rateLimits/read.
func parseCodexUsage(output []byte) (plugin.UsageReport, error) {
	for line := range bytes.Lines(output) {
		if !codexDone(bytes.TrimSpace(line)) {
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
