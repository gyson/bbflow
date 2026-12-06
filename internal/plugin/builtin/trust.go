package builtin

import (
	"encoding/json"
	"strings"

	"bbflow/internal/plugin"
)

// TrustWorktreeArgs returns the --settings option of the built-in Antigravity plugin that
// trusts a managed worktree folder for one session. Other plugins have no such option.
// Inside single quotes, fish reads \\ and \' as escapes, so JSON escapes replace both
// sequences for sh, bash, zsh, and fish compatibility.
func TrustWorktreeArgs(p *plugin.Plugin, workspace string) (string, bool) {
	if p == nil || p.Origin() != plugin.OriginBuiltin || p.Manifest().ID != AgyID {
		return "", false
	}
	// Marshal cannot fail for a list of strings.
	settings, _ := json.Marshal(struct {
		TrustedWorkspaces []string `json:"trustedWorkspaces"`
	}{[]string{workspace}})
	option := strings.NewReplacer(`\\`, `\u005c`, `'`, `\u0027`).Replace(string(settings))
	return "--settings '" + option + "'", true
}
