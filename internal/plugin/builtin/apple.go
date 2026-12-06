package builtin

import "bbflow/internal/plugin"

// Apple is the built-in plugin for Apple Foundation Models (/usr/bin/fm on macOS 27).
// Its interactive session runs `/usr/bin/fm chat` with minimal capabilities (no models,
// permissions, first message, or usage check). Its automatic title tool stays strictly
// pinned to /usr/bin/fm regardless of any session CLI path override.
type Apple struct{}

const appleSystemBinary = "/usr/bin/fm"

func (Apple) Origin() plugin.Origin { return plugin.OriginBuiltin }

func (Apple) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion,
		ID:         AppleID,
		Name:       "Apple Foundation Models",
		Program:    appleSystemBinary,
		PresetArgs: []string{"chat"},
	}
}

func (Apple) TitleSpec() plugin.TitleSpec {
	return plugin.TitleSpec{
		Name:         "Apple",
		FixedProgram: appleSystemBinary,
		ArgsPrefix: []string{
			"respond", "--model", "system",
			"--guardrails", "permissive-content-transformations",
			"--greedy", "--no-stream",
		},
	}
}
