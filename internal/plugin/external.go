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

const (
	externalModelsTimeout = 30 * time.Second
	externalModelsLimit   = 4 << 20
	externalUsageTimeout  = 20 * time.Second
	externalUsageLimit    = 1 << 20
)

// External wraps a validated third-party Manifest as a Plugin, implementing ModelLister
// and UsageChecker via Manifest.Models.Command and Manifest.Usage.Command.
type External struct {
	manifest Manifest
}

// NewExternal validates m as an external plugin and returns an External adapter.
func NewExternal(m Manifest) (*External, error) {
	if err := ValidateManifest(m, OriginExternal); err != nil {
		return nil, err
	}
	return &External{manifest: m}, nil
}

func (e *External) Manifest() Manifest { return e.manifest }
func (e *External) Origin() Origin     { return OriginExternal }

// ExpandTilde replaces a leading "~/" with the user's home directory so external scripts
// invoked through BBFLOW_PROGRAM do not need to expand tildes themselves.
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

func (e *External) baseEnv(program string) []string {
	resolved := ExpandTilde(ResolveProgram(e.manifest, program))
	return []string{
		"BBFLOW_PLUGIN_API=1",
		"BBFLOW_PLUGIN_ID=" + string(e.manifest.ID),
		"BBFLOW_PROGRAM=" + resolved,
	}
}

// ListModels runs models.command through run.Exec and strictly validates its JSON output.
func (e *External) ListModels(ctx context.Context, run Runner, program string) (Catalog, error) {
	if e.manifest.Models == nil || e.manifest.Models.Source != SourceCommand {
		return Catalog{}, fmt.Errorf("%s has no model list command", e.manifest.Name)
	}
	output, err := run.Exec(ctx, e.manifest.Models.Command, "", e.baseEnv(program), externalModelsTimeout, externalModelsLimit)
	if err != nil {
		return Catalog{}, fmt.Errorf("%s did not list its models: %w", e.manifest.Name, err)
	}
	var raw Catalog
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return Catalog{}, fmt.Errorf("cannot read the model list of %s: %w", e.manifest.Name, err)
	}
	raw.Type = e.manifest.ID
	if raw.Source == "" {
		raw.Source = e.manifest.Models.Command
	}
	if len(raw.Efforts) == 0 && e.manifest.Models.Effort != nil && len(e.manifest.Models.Effort.DefaultChoices) > 0 {
		raw.Efforts = append([]string(nil), e.manifest.Models.Effort.DefaultChoices...)
	}
	return ValidateCatalog(raw)
}

// CheckUsage runs usage.command through run.Exec and strictly validates its JSON output.
func (e *External) CheckUsage(ctx context.Context, run Runner, program string, now time.Time) (UsageReport, error) {
	if e.manifest.Usage == nil || e.manifest.Usage.Command == "" {
		return UsageReport{}, fmt.Errorf("%s has no usage check", e.manifest.Name)
	}
	env := append(e.baseEnv(program), "BBFLOW_NOW="+now.UTC().Format(time.RFC3339))
	output, err := run.Exec(ctx, e.manifest.Usage.Command, "", env, externalUsageTimeout, externalUsageLimit)
	if err != nil {
		return UsageReport{}, fmt.Errorf("%s did not read its usage: %w", e.manifest.Name, err)
	}
	var raw UsageReport
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return UsageReport{}, fmt.Errorf("cannot read the usage of %s: %w", e.manifest.Name, err)
	}
	return ValidateUsageReport(raw)
}
