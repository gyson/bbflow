// Package builtin provides the built-in CLI plugins of bbflow: Codex, Claude Code,
// Antigravity, and Apple Foundation Models. Each one is a manifest file in the format of
// a third-party plugin. Their commands read the output of each CLI with the support
// commands of Run.
package builtin

import (
	"embed"
	"fmt"
	"math"
	"slices"
	"strings"

	"bbflow/internal/plugin"
)

// Built-in plugin IDs.
const (
	CodexID  plugin.ID = "codex"
	ClaudeID plugin.ID = "claude"
	AgyID    plugin.ID = "agy"
	AppleID  plugin.ID = "apple"
)

//go:embed *.json
var files embed.FS

// manifests are the built-in manifests in registration order.
var manifests = load(CodexID, ClaudeID, AgyID, AppleID)

// load reads and validates the manifest file of each ID. It panics for an invalid file.
func load(ids ...plugin.ID) []plugin.Manifest {
	out := make([]plugin.Manifest, len(ids))
	for i, id := range ids {
		data, err := files.ReadFile(string(id) + ".json")
		if err == nil {
			out[i], err = plugin.DecodeManifest(data)
		}
		if err == nil {
			err = plugin.ValidateManifest(out[i], plugin.OriginBuiltin)
		}
		if err == nil && out[i].ID != id {
			err = fmt.Errorf("the file has the ID %q", out[i].ID)
		}
		if err != nil {
			panic(fmt.Sprintf("built-in plugin %s: %v", id, err))
		}
	}
	return out
}

// Manifests returns the built-in manifests in registration order.
func Manifests() []plugin.Manifest {
	return slices.Clone(manifests)
}

// Registry builds a plugin.Registry containing all built-in plugins and the supplied
// external manifests.
func Registry(externals []plugin.Manifest) (*plugin.Registry, error) {
	return plugin.New(manifests, externals)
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
