package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ExpandTilde replaces a leading "~/" with the home directory of the user. Then a command
// that runs BBFLOW_PROGRAM does not need to expand the tilde.
func ExpandTilde(path string) string {
	if !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	return filepath.Join(home, path[2:])
}

// baseEnv returns the environment of a command of the manifest. BBFLOW_EXE is the running
// bbflow, so a command can use its support commands, such as bbflow plugin parse.
func (p *Plugin) baseEnv(program string) []string {
	exe, err := os.Executable()
	if err != nil {
		exe = "bbflow"
	}
	return []string{
		"BBFLOW_PLUGIN_API=1",
		"BBFLOW_PLUGIN_ID=" + string(p.manifest.ID),
		"BBFLOW_PROGRAM=" + ExpandTilde(ResolveProgram(p.manifest, program)),
		"BBFLOW_EXE=" + exe,
	}
}

// ListModels runs models.command through run.Exec and strictly validates its JSON output.
func (p *Plugin) ListModels(ctx context.Context, run Runner, program string) (Catalog, error) {
	output, err := run.Exec(ctx, p.manifest.Models.Command, p.baseEnv(program), ModelListTimeout, ModelListLimit)
	if err != nil {
		return Catalog{}, fmt.Errorf("%s did not list its models: %w", p.manifest.Name, err)
	}
	var raw Catalog
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return Catalog{}, fmt.Errorf("cannot read the model list of %s: %w", p.manifest.Name, err)
	}
	raw.Type = p.manifest.ID
	if raw.Source == "" {
		raw.Source = p.manifest.Models.Command
	}
	if len(raw.Efforts) == 0 && p.manifest.Models.Effort != nil {
		raw.Efforts = p.manifest.Models.Effort.DefaultChoices
	}
	return ValidateCatalog(raw)
}

// CheckUsage runs usage.command through run.Exec and strictly validates its JSON output.
func (p *Plugin) CheckUsage(ctx context.Context, run Runner, program string) (UsageReport, error) {
	env := append(p.baseEnv(program), "BBFLOW_NOW="+time.Now().UTC().Format(time.RFC3339))
	output, err := run.Exec(ctx, p.manifest.Usage.Command, env, UsageTimeout, UsageLimit)
	if err != nil {
		return UsageReport{}, fmt.Errorf("%s did not read its usage: %w", p.manifest.Name, err)
	}
	var raw UsageReport
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return UsageReport{}, fmt.Errorf("cannot read the usage of %s: %w", p.manifest.Name, err)
	}
	return ValidateUsageReport(raw)
}
