package builtin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"bbflow/internal/plugin"
)

// Claude is the built-in plugin for Claude Code.
type Claude struct{}

var claudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}

func (Claude) Origin() plugin.Origin { return plugin.OriginBuiltin }

func (Claude) Manifest() plugin.Manifest {
	items := []plugin.Model{
		{ID: "fable", Name: "fable (latest Fable)"},
		{ID: "opus", Name: "opus (latest Opus)"},
		{ID: "sonnet", Name: "sonnet (latest Sonnet)"},
		{ID: "haiku", Name: "haiku (latest Haiku)"},
		{ID: "claude-fable-5-2", Name: "claude-fable-5-2"},
		{ID: "claude-opus-5-5", Name: "claude-opus-5-5"},
		{ID: "claude-sonnet-5-5", Name: "claude-sonnet-5-5"},
		{ID: "claude-haiku-5-5", Name: "claude-haiku-5-5"},
	}
	for i := range items {
		items[i].Efforts = slices.Clone(claudeEfforts)
	}
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		ID:         ClaudeID,
		Name:       "Claude Code",
		Program:    "claude",
		Session: &plugin.SessionSpec{
			Permissions: []plugin.Permission{
				{Value: "manual", Label: "Manual", Args: []string{"--permission-mode", "manual"}},
				{Value: "accept-edits", Label: "Accept edits", Args: []string{"--permission-mode", "acceptEdits"}},
				{Value: "plan", Label: "Plan", Args: []string{"--permission-mode", "plan"}},
				{Value: "auto", Label: "Auto", Args: []string{"--permission-mode", "auto"}},
				{Value: "dont-ask", Label: "Don't Ask", Args: []string{"--permission-mode", "dontAsk"}},
				{Value: "bypass-permissions", Label: "Bypass Permissions", Args: []string{"--permission-mode", "bypassPermissions"}},
			},
			FirstMessage: &plugin.FirstMessageSpec{Style: plugin.FirstPositionalAfterDash},
		},
		Title: &plugin.TitleSpec{
			Name:         "Claude",
			ArgsPrefix:   []string{"-p"},
			ArgsSuffix:   []string{"--restricted", "--tools", "", "--strict-mcp-config"},
			DefaultModel: "haiku",
		},
		Models: &plugin.ModelSpec{
			Source: plugin.SourceStatic,
			Flag:   []string{"--model", "{model}"},
			Items:  items,
			Effort: &plugin.EffortSpec{
				Style:          plugin.EffortSeparate,
				Flag:           []string{"--effort", "{effort}"},
				DefaultChoices: slices.Clone(claudeEfforts),
			},
		},
		Usage: &plugin.UsageSpec{},
	}
}

// CheckUsage runs `claude -p /usage --no-session-persistence` and parses the usage lines.
func (Claude) CheckUsage(ctx context.Context, run plugin.Runner, program string) (plugin.UsageReport, error) {
	exe := plugin.ResolveProgram(Claude{}.Manifest(), program)
	command := exe + " -p /usage --no-session-persistence"
	output, err := run.Exec(ctx, command, nil, plugin.UsageTimeout, plugin.UsageLimit)
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	report, err := ParseClaudeUsage([]byte(output), time.Now())
	if err != nil {
		return plugin.UsageReport{}, fmt.Errorf("%s: %w", command, err)
	}
	return report, nil
}

var (
	claudeLine  = regexp.MustCompile(`^Current (session|week)(?: \(([^)]*)\))?: ([0-9]+(?:\.[0-9]+)?)% used(?: · resets (.+))?$`)
	claudeReset = regexp.MustCompile(`^(?:([A-Z][a-z]{2}) ([0-9]{1,2}) at )?([0-9]{1,2})(?::([0-9]{2}))?(am|pm)(?: \(([^)]+)\))?$`)
)

// ParseClaudeUsage reads the limit lines of `claude -p /usage`.
func ParseClaudeUsage(output []byte, now time.Time) (plugin.UsageReport, error) {
	var windows []plugin.UsageWindow
	for line := range strings.Lines(string(output)) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Current ") {
			continue
		}
		match := claudeLine.FindStringSubmatch(line)
		if match == nil {
			return plugin.UsageReport{}, fmt.Errorf("cannot read the usage line %q of Claude Code", line)
		}
		window := plugin.UsageWindow{Label: "5-hour"}
		if match[1] == "week" {
			window.Label = "Weekly"
		}
		if match[2] != "" && match[2] != "all models" {
			window.Model = match[2]
		}
		used, err := strconv.ParseFloat(match[3], 64)
		if err != nil {
			return plugin.UsageReport{}, fmt.Errorf("cannot read the usage line %q of Claude Code", line)
		}
		window.Used = percent(used)
		if match[4] != "" {
			resets, err := claudeResetTime(match[4], now)
			if err != nil {
				return plugin.UsageReport{}, fmt.Errorf("cannot read the reset time %q of Claude Code: %w", match[4], err)
			}
			window.Resets = resets.UTC().Format(time.RFC3339)
		}
		windows = append(windows, window)
	}
	if len(windows) == 0 {
		if line := firstLine(output); line != "" {
			return plugin.UsageReport{}, fmt.Errorf("Claude Code printed no usage limits: %s", line)
		}
		return plugin.UsageReport{}, errors.New("Claude Code printed no usage limits")
	}
	return plugin.UsageReport{Groups: []plugin.UsageGroup{{Windows: windows}}}, nil
}

func claudeResetTime(text string, now time.Time) (time.Time, error) {
	match := claudeReset.FindStringSubmatch(text)
	if match == nil {
		return time.Time{}, errors.New("unknown format")
	}
	location := time.Local
	if match[6] != "" {
		var err error
		if location, err = time.LoadLocation(match[6]); err != nil {
			return time.Time{}, err
		}
	}
	hour, _ := strconv.Atoi(match[3])
	minute, _ := strconv.Atoi(cmp.Or(match[4], "0"))
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}, errors.New("invalid time")
	}
	hour %= 12
	if match[5] == "pm" {
		hour += 12
	}
	now = now.In(location)
	if match[1] == "" {
		reset := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, location)
		if reset.Before(now.Add(-time.Hour)) {
			reset = reset.AddDate(0, 0, 1)
		}
		return reset, nil
	}
	day, err := time.Parse("Jan 2", match[1]+" "+match[2])
	if err != nil {
		return time.Time{}, err
	}
	cutoff := now.AddDate(0, 0, -1)
	reset := time.Date(cutoff.Year(), day.Month(), day.Day(), hour, minute, 0, 0, location)
	if reset.Before(cutoff) {
		reset = time.Date(cutoff.Year()+1, day.Month(), day.Day(), hour, minute, 0, 0, location)
	}
	return reset, nil
}
