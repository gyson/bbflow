package builtin

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"bbflow/internal/plugin"
)

// Agy is the built-in plugin for Antigravity.
type Agy struct{}

var agyEfforts = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

func (Agy) Origin() plugin.Origin { return plugin.OriginBuiltin }

func (Agy) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		ID:         AgyID,
		Name:       "Antigravity",
		Program:    "agy",
		Session: &plugin.SessionSpec{
			Permissions: []plugin.Permission{
				{Value: "accept-edits", Label: "Accept edits", Args: []string{"--mode", "accept-edits"}},
				{Value: "auto", Label: "Auto", Args: []string{"--mode", "auto"}},
				{Value: "plan", Label: "Plan", Args: []string{"--mode", "plan"}},
				{Value: "skip-permissions", Label: "Skip permissions", Args: []string{"--dangerously-skip-permissions"}},
			},
			FirstMessage: &plugin.FirstMessageSpec{Style: plugin.FirstFlagEquals, Flag: "--prompt-interactive"},
		},
		Models: &plugin.ModelSpec{
			Source: plugin.SourceCommand,
			Flag:   []string{"--model", "{model}"},
			Effort: &plugin.EffortSpec{
				Style: plugin.EffortModelSuffix,
			},
		},
		Usage: &plugin.UsageSpec{},
	}
}

// TrustWorktreeArgs returns the Antigravity --settings flag that trusts a managed
// worktree folder for one session. Inside single quotes, fish reads \\ and \' as escapes,
// so JSON escapes replace both sequences for sh, bash, zsh, and fish compatibility.
func (Agy) TrustWorktreeArgs(workspace string) ([]string, error) {
	settings, err := json.Marshal(struct {
		TrustedWorkspaces []string `json:"trustedWorkspaces"`
	}{[]string{workspace}})
	if err != nil {
		return nil, err
	}
	option := strings.NewReplacer(`\\`, `\u005c`, `'`, `\u0027`).Replace(string(settings))
	return []string{"--settings", "'" + option + "'"}, nil
}

// ListModels runs `agy models` and parses the TSV model catalog.
func (Agy) ListModels(ctx context.Context, run plugin.Runner, program string) (plugin.Catalog, error) {
	exe := plugin.ResolveProgram(Agy{}.Manifest(), program)
	command := exe + " models"
	output, err := run.Exec(ctx, command, "", nil, modelListTimeout, modelListOutput)
	if err != nil {
		return plugin.Catalog{}, fmt.Errorf("Antigravity did not list its models: %w", err)
	}
	catalog, err := ParseAgyModels([]byte(output))
	if err != nil {
		return plugin.Catalog{}, fmt.Errorf("cannot read the output of %s: %w", command, err)
	}
	catalog.Source = command
	return catalog, nil
}

// ParseAgyModels reads the lines of `agy models`.
func ParseAgyModels(output []byte) (plugin.Catalog, error) {
	catalog := plugin.Catalog{Type: AgyID, Source: "agy models", Models: []plugin.Model{}, Efforts: []string{}}
	index := map[string]int{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		id, name, found := strings.Cut(scanner.Text(), "\t")
		id, name = strings.TrimSpace(id), strings.TrimSpace(name)
		if !found || !plugin.ValidModelName(id) {
			continue
		}
		family, familyName, effort := id, name, ""
		for _, e := range agyEfforts {
			if base, ok := strings.CutSuffix(id, "-"+e); ok {
				if label, ok := strings.CutSuffix(name, " ("+agyEffortName(e)+")"); ok {
					family, familyName, effort = base, label, e
				}
				break
			}
		}
		i, seen := index[family]
		if !seen {
			i = len(catalog.Models)
			index[family] = i
			catalog.Models = append(catalog.Models, plugin.Model{ID: family, Name: familyName, Efforts: []string{}})
		}
		if effort != "" && !slices.Contains(catalog.Models[i].Efforts, effort) {
			catalog.Models[i].Efforts = append(catalog.Models[i].Efforts, effort)
		}
	}
	for i := range catalog.Models {
		slices.SortFunc(catalog.Models[i].Efforts, func(a, b string) int {
			return slices.Index(agyEfforts, a) - slices.Index(agyEfforts, b)
		})
	}
	if len(catalog.Models) == 0 {
		return catalog, errors.New("the list has no models")
	}
	return catalog, nil
}

func agyEffortName(effort string) string {
	if effort == "xhigh" {
		return "XHigh"
	}
	return strings.ToUpper(effort[:1]) + effort[1:]
}

// CheckUsage runs `agy -p /usage --output-format json` and parses the model groups.
func (Agy) CheckUsage(ctx context.Context, run plugin.Runner, program string, _ time.Time) (plugin.UsageReport, error) {
	exe := plugin.ResolveProgram(Agy{}.Manifest(), program)
	command := exe + " -p /usage --output-format json"
	output, err := run.Exec(ctx, command, "", nil, usageTimeout, usageOutput)
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	report, err := ParseAgyUsage([]byte(output))
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	return report, nil
}

type agyBucket struct {
	Name      string   `json:"name"`
	Window    string   `json:"window"`
	Remaining *float64 `json:"remaining_fraction"`
	ResetTime string   `json:"reset_time"`
}

type agyOutput struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Command  *struct {
		Data *struct {
			Groups []struct {
				Name    string      `json:"name"`
				Buckets []agyBucket `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

var agyWindows = map[string]struct {
	label string
	order int
}{"5h": {"5-hour", 0}, "weekly": {"Weekly", 1}}

// ParseAgyUsage reads the usage of each model group of Antigravity.
func ParseAgyUsage(output []byte) (plugin.UsageReport, error) {
	var out agyOutput
	if err := json.Unmarshal(bytes.TrimSpace(output), &out); err != nil {
		return plugin.UsageReport{}, fmt.Errorf("cannot read the usage of Antigravity: %w", err)
	}
	if out.Status != "SUCCESS" {
		return plugin.UsageReport{}, fmt.Errorf("Antigravity did not read its usage: %s", cmp.Or(firstLine([]byte(out.Response)), out.Status))
	}
	if out.Command == nil || out.Command.Data == nil {
		return plugin.UsageReport{}, errors.New("Antigravity printed no usage limits")
	}
	var groups []plugin.UsageGroup
	for _, g := range out.Command.Data.Groups {
		group := plugin.UsageGroup{Name: g.Name}
		for _, b := range g.Buckets {
			if b.Remaining == nil {
				return plugin.UsageReport{}, fmt.Errorf("the limit %q of Antigravity has no remaining part", b.Name)
			}
			window := plugin.UsageWindow{Label: b.Name, Used: percent((1 - *b.Remaining) * 100)}
			if known, ok := agyWindows[b.Window]; ok {
				window.Label = known.label
			}
			if b.ResetTime != "" {
				resets, err := time.Parse(time.RFC3339, b.ResetTime)
				if err != nil {
					return plugin.UsageReport{}, fmt.Errorf("cannot read the reset time %q of Antigravity", b.ResetTime)
				}
				window.Resets = resets.UTC().Format(time.RFC3339)
			}
			group.Windows = append(group.Windows, window)
		}
		order := func(w plugin.UsageWindow) int {
			for _, known := range agyWindows {
				if known.label == w.Label {
					return known.order
				}
			}
			return len(agyWindows)
		}
		slices.SortStableFunc(group.Windows, func(a, b plugin.UsageWindow) int { return order(a) - order(b) })
		if len(group.Windows) > 0 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return plugin.UsageReport{}, errors.New("Antigravity printed no usage limits")
	}
	return plugin.UsageReport{Groups: groups}, nil
}
