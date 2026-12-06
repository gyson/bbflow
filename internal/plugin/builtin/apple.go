package builtin

import "bbflow/internal/plugin"

// Apple is the built-in title-only plugin for Apple Foundation Models (/usr/bin/fm on
// macOS 27). It has no Session capability, so it appears only in Automatic titles (never
// in Settings -> Tools or session menus) and stays pinned to /usr/bin/fm.
type Apple struct{}

const appleSystemBinary = "/usr/bin/fm"

func (Apple) Origin() plugin.Origin { return plugin.OriginBuiltin }

func (Apple) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		ID:         AppleID,
		Name:       "Apple Foundation Models",
		Program:    appleSystemBinary,
		Title: &plugin.TitleSpec{
			Name: "Apple",
			ArgsPrefix: []string{
				"respond", "--model", "system",
				"--guardrails", "permissive-content-transformations",
				"--greedy", "--no-stream",
			},
		},
	}
}
