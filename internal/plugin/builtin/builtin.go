// Package builtin provides the built-in CLI plugins bundled with bbflow: Codex, Claude
// Code, Antigravity, and Apple Foundation Models.
package builtin

import (
	"fmt"
	"math"
	"strings"
	"time"

	"bbflow/internal/plugin"
)

// Built-in plugin IDs.
const (
	CodexID  plugin.ID = "codex"
	ClaudeID plugin.ID = "claude"
	AgyID    plugin.ID = "agy"
	AppleID  plugin.ID = "apple"
)

const (
	modelListTimeout = 30 * time.Second
	modelListOutput  = 4 << 20
	usageTimeout     = 20 * time.Second
	usageOutput      = 1 << 20
)

// All returns the built-in plugins in registration order.
func All() []plugin.Plugin {
	return []plugin.Plugin{
		Codex{},
		Claude{},
		Agy{},
		Apple{},
	}
}

// Registry builds a plugin.Registry containing all built-in plugins and the supplied
// external manifests.
func Registry(externals []plugin.Manifest) (*plugin.Registry, error) {
	return plugin.New(All(), externals)
}

// percent rounds a used part to one decimal and keeps it from 0 to 100.
func percent(used float64) float64 {
	return math.Round(min(max(used, 0), 100)*10) / 10
}

// lengthLabel names a limit by its length in minutes.
func lengthLabel(minutes int) string {
	switch {
	case minutes == 7*24*60:
		return "Weekly"
	case minutes > 0 && minutes%(24*60) == 0:
		return fmt.Sprintf("%d-day", minutes/(24*60))
	case minutes > 0 && minutes%60 == 0:
		return fmt.Sprintf("%d-hour", minutes/60)
	case minutes > 0:
		return fmt.Sprintf("%d-minute", minutes)
	}
	return "Limit"
}

// firstLine returns the first non-empty line of output, truncated to 200 bytes.
func firstLine(output []byte) string {
	for line := range strings.Lines(string(output)) {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 200 {
				line = line[:200] + "…"
			}
			return line
		}
	}
	return ""
}
