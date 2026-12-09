package builtin

import (
	"slices"
	"strings"
	"testing"

	"bbflow/internal/plugin"
)

func TestBuiltinRegistryAndDescriptors(t *testing.T) {
	reg, err := Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []plugin.ID
	for _, p := range reg.All() {
		ids = append(ids, p.Manifest().ID)
		if p.Origin() != plugin.OriginBuiltin {
			t.Errorf("%s: origin %q", p.Manifest().ID, p.Origin())
		}
	}
	if !slices.Equal(ids, []plugin.ID{CodexID, ClaudeID, AgyID, PiID, AppleID}) {
		t.Fatalf("unexpected built-in order: %v", ids)
	}
	// A built-in manifest is a valid external manifest. Only the form of the ID differs.
	for _, m := range Manifests() {
		m.ID = "sample/" + m.ID
		if err := plugin.ValidateManifest(m, plugin.OriginExternal); err != nil {
			t.Errorf("%s is not valid as an external manifest: %v", m.ID, err)
		}
	}

	// Verify Apple descriptor: title-only built-in plugin pinned to /usr/bin/fm.
	apple := reg.Get(AppleID)
	if apple == nil {
		t.Fatal("missing apple built-in")
	}
	desc := plugin.Describe(apple)
	if desc.Program != "/usr/bin/fm" || desc.HasSession || desc.Models != nil || len(desc.Permissions) != 0 || desc.FirstMessage || desc.HasUsage || !desc.HasTitle || desc.TitleUsesPath {
		t.Fatalf("unexpected apple descriptor: %+v", desc)
	}
	var sessions []plugin.ID
	for _, p := range reg.All() {
		if p.Manifest().HasSession() {
			sessions = append(sessions, p.Manifest().ID)
		}
	}
	if !slices.Equal(sessions, []plugin.ID{CodexID, ClaudeID, AgyID, PiID}) {
		t.Fatalf("session built-ins = %v, want codex, claude, agy, pi", sessions)
	}
	if len(reg.TitlePlugins()) != 4 {
		t.Fatalf("got %d title built-ins, want 4 (codex, claude, pi, apple)", len(reg.TitlePlugins()))
	}
	// Title-only Apple ignores any path override and stays pinned to /usr/bin/fm.
	wantAppleTitle := "/usr/bin/fm respond --model system --guardrails permissive-content-transformations --greedy --no-stream"
	if got := plugin.TitleCommand(apple.Manifest(), "/opt/custom/fm", "", ""); got != wantAppleTitle {
		t.Fatalf("apple title command = %q, want %q", got, wantAppleTitle)
	}
}

func TestBuiltinCommandEquivalence(t *testing.T) {
	reg, err := Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func(id plugin.ID) plugin.Manifest {
		p := reg.Get(id)
		if p == nil {
			t.Fatalf("missing %s", id)
		}
		return p.Manifest()
	}

	for _, tc := range []struct {
		id                                           plugin.ID
		base, model, effort, permission, wantCommand string
	}{
		{CodexID, "codex --no-alt-screen", "gpt-6-luna", "medium", "", "codex --no-alt-screen --model gpt-6-luna -c model_reasoning_effort=medium"},
		{CodexID, "codex", "", "high", "", "codex -c model_reasoning_effort=high"},
		{CodexID, "codex --no-alt-screen", "gpt-6-luna", "high", "approve-for-me", "codex --no-alt-screen --model gpt-6-luna -c model_reasoning_effort=high --approve-for-me"},
		{CodexID, "codex --no-alt-screen", "", "", "ask", "codex --no-alt-screen --sandbox workspace-write --ask-for-approval on-request -c approvals_reviewer=user"},
		{CodexID, "codex", "", "", "read-only", "codex --sandbox read-only --ask-for-approval on-request -c approvals_reviewer=user"},
		{CodexID, "codex", "", "", "full-access", "codex --sandbox danger-full-access --ask-for-approval never"},
		{ClaudeID, "claude ", "opus", "high", "", "claude --model opus --effort high"},
		{ClaudeID, "claude", "", "max", "", "claude --effort max"},
		{ClaudeID, "claude", "opus", "", "accept-edits", "claude --model opus --permission-mode acceptEdits"},
		{ClaudeID, "claude", "", "", "manual", "claude --permission-mode manual"},
		{ClaudeID, "claude", "", "", "dont-ask", "claude --permission-mode dontAsk"},
		{ClaudeID, "claude", "", "", "bypass-permissions", "claude --permission-mode bypassPermissions"},
		{AgyID, "agy", "gemini-4-neon", "high", "", "agy --model gemini-4-neon-high"},
		{AgyID, "agy", "gemini-pro-orchestrator-neon", "", "", "agy --model gemini-pro-orchestrator-neon"},
		{AgyID, "agy", "gemini-4-neon", "high", "plan", "agy --model gemini-4-neon-high --mode plan"},
		{AgyID, "agy", "", "", "skip-permissions", "agy --dangerously-skip-permissions"},
		{PiID, "pi --tui-mode regular", "openai/gpt-6-luna", "low", "", "pi --tui-mode regular --model openai/gpt-6-luna --thinking low"},
		{PiID, "pi --tui-mode regular", "", "off", "read-only", "pi --tui-mode regular --thinking off --tools read,grep,find,ls"},
	} {
		m := get(tc.id)
		if got := plugin.BuildCommand(m, tc.base, tc.model, tc.effort, tc.permission); got != tc.wantCommand {
			t.Errorf("BuildCommand(%s, %q, %q, %q, %q) = %q, want %q", tc.id, tc.base, tc.model, tc.effort, tc.permission, got, tc.wantCommand)
		}
	}

	// Title command equivalence for Claude, Codex, and Pi.
	claude := reg.Get(ClaudeID)
	if got := plugin.TitleCommand(claude.Manifest(), "", "haiku", ""); got != `claude -p --model haiku --restricted --tools "" --strict-mcp-config` {
		t.Fatalf("claude title = %q", got)
	}
	codex := reg.Get(CodexID)
	if got := plugin.TitleCommand(codex.Manifest(), "/opt/codex", "gpt-6-luna", "low"); !strings.HasPrefix(got, "/opt/codex exec --skip-git-repo-check ") ||
		!strings.HasSuffix(got, " -c web_search=disabled --model gpt-6-luna -c model_reasoning_effort=low -") {
		t.Fatalf("codex title = %q", got)
	}
	pi := reg.Get(PiID)
	if got := plugin.TitleCommand(pi.Manifest(), "", "openai/gpt-6-luna", "low"); got != "pi -p --no-session --no-tools --no-extensions --no-skills --no-prompt-templates --no-context-files --no-mcp --no-approve --offline --model openai/gpt-6-luna --thinking low" {
		t.Fatalf("pi title = %q", got)
	}
}

func TestTrustWorktreeArgsIsOnlyForAntigravity(t *testing.T) {
	reg, err := Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	// The escapes keep the option the same in sh, bash, zsh, and fish.
	args, ok := TrustWorktreeArgs(reg.Get(AgyID), `/tmp/a'b\c`)
	option, prefixed := strings.CutPrefix(args, "--settings '")
	if !ok || !prefixed || !strings.HasSuffix(option, "'") || strings.Contains(option[:len(option)-1], `'`) || strings.Contains(option, `\\`) {
		t.Fatalf("TrustWorktreeArgs: %q", args)
	}
	for _, p := range []*plugin.Plugin{nil, reg.Get(CodexID), plugin.NewExternal(reg.Get(AgyID).Manifest())} {
		if args, ok := TrustWorktreeArgs(p, "/tmp/w"); ok || args != "" {
			t.Fatalf("a plugin other than the built-in Antigravity got %q", args)
		}
	}
}
