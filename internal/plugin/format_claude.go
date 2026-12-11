package plugin

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	claudeLine  = regexp.MustCompile(`^Current (session|week)(?: \(([^)]*)\))?: ([0-9]+(?:\.[0-9]+)?)% used$`)
	claudeReset = regexp.MustCompile(`^(?:([A-Z][a-z]{2}) ([0-9]{1,2}) at )?([0-9]{1,2})(?::([0-9]{2}))?(am|pm)(?: \(([^)]+)\))?$`)
)

// parseClaudeUsage reads the limit lines of `claude -p /usage`. It ignores the segments of
// a line other than the usage and the reset time. now resolves a reset time without a date.
func parseClaudeUsage(output []byte, now time.Time) (UsageReport, error) {
	var windows []UsageWindow
	for line := range strings.Lines(string(output)) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Current ") {
			continue
		}
		usage, rest, _ := strings.Cut(line, " · ")
		match := claudeLine.FindStringSubmatch(usage)
		if match == nil {
			return UsageReport{}, fmt.Errorf("cannot read the usage line %q of Claude Code", line)
		}
		window := UsageWindow{Label: "5-hour"}
		if match[1] == "week" {
			window.Label = "Weekly"
		}
		if match[2] != "" && match[2] != "all models" {
			window.Model = match[2]
		}
		used, err := strconv.ParseFloat(match[3], 64)
		if err != nil {
			return UsageReport{}, fmt.Errorf("cannot read the usage line %q of Claude Code", line)
		}
		window.Used = percent(used)
		for segment := range strings.SplitSeq(rest, " · ") {
			text, ok := strings.CutPrefix(segment, "resets ")
			if !ok {
				continue
			}
			resets, err := claudeResetTime(text, now)
			if err != nil {
				return UsageReport{}, fmt.Errorf("cannot read the reset time %q of Claude Code: %w", text, err)
			}
			window.Resets = resets.UTC().Format(time.RFC3339)
		}
		windows = append(windows, window)
	}
	if len(windows) == 0 {
		if line := firstLine(output); line != "" {
			return UsageReport{}, fmt.Errorf("Claude Code printed no usage limits: %s", line)
		}
		return UsageReport{}, errors.New("Claude Code printed no usage limits")
	}
	return UsageReport{Groups: []UsageGroup{{Windows: windows}}}, nil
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
