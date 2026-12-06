package builtin

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"bbflow/internal/plugin"
)

func TestBuiltinRegistryAndDescriptors(t *testing.T) {
	reg, err := Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	all := reg.All()
	if len(all) != 4 {
		t.Fatalf("got %d built-ins, want 4", len(all))
	}
	ids := []plugin.ID{all[0].Manifest().ID, all[1].Manifest().ID, all[2].Manifest().ID, all[3].Manifest().ID}
	if !reflect.DeepEqual(ids, []plugin.ID{CodexID, ClaudeID, AgyID, AppleID}) {
		t.Fatalf("unexpected built-in order: %v", ids)
	}

	// Verify Apple descriptor: minimal session tool, title pinned to /usr/bin/fm.
	apple := reg.Get(AppleID)
	if apple == nil {
		t.Fatal("missing apple built-in")
	}
	desc := plugin.Describe(apple)
	if desc.Program != "/usr/bin/fm" || desc.Models != nil || len(desc.Permissions) != 0 || desc.FirstMessage || desc.HasUsage || !desc.HasTitle || desc.TitleUsesPath {
		t.Fatalf("unexpected apple descriptor: %+v", desc)
	}
	if got := plugin.BaseCommand(apple.Manifest(), ""); got != "/usr/bin/fm chat" {
		t.Fatalf("apple base command = %q", got)
	}
	if got := plugin.BaseCommand(apple.Manifest(), "/opt/custom/fm"); got != "/opt/custom/fm chat" {
		t.Fatalf("apple overridden session command = %q", got)
	}
	// Session CLI path override must NEVER redirect Apple automatic titles.
	wantAppleTitle := "/usr/bin/fm respond --model system --guardrails permissive-content-transformations --greedy --no-stream"
	if got, ok := plugin.TitleCommand(apple, "/opt/custom/fm", "", ""); !ok || got != wantAppleTitle {
		t.Fatalf("apple title command = %q (%v), want %q", got, ok, wantAppleTitle)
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
		id                                             plugin.ID
		base, model, effort, permission, wantCommand   string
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
		{AppleID, "/usr/bin/fm chat", "", "", "", "/usr/bin/fm chat"},
	} {
		m := get(tc.id)
		if got := plugin.BuildCommand(m, tc.base, tc.model, tc.effort, tc.permission); got != tc.wantCommand {
			t.Errorf("BuildCommand(%s, %q, %q, %q, %q) = %q, want %q", tc.id, tc.base, tc.model, tc.effort, tc.permission, got, tc.wantCommand)
		}
	}

	// Title command equivalence for Claude and Codex.
	claude := reg.Get(ClaudeID)
	if got, ok := plugin.TitleCommand(claude, "", "haiku", ""); !ok || got != `claude -p --model haiku --restricted --tools "" --strict-mcp-config` {
		t.Fatalf("claude title = %q (%v)", got, ok)
	}
	codex := reg.Get(CodexID)
	if got, ok := plugin.TitleCommand(codex, "/opt/codex", "gpt-6-luna", "low"); !ok ||
		!strings.HasPrefix(got, "/opt/codex exec --skip-git-repo-check ") ||
		!strings.HasSuffix(got, " -c web_search=disabled --model gpt-6-luna -c model_reasoning_effort=low -") {
		t.Fatalf("codex title = %q (%v)", got, ok)
	}
}

func TestBuiltinParsersEquivalence(t *testing.T) {
	// Codex models.
	codexOut := `{"models":[
{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","visibility":"list","default_reasoning_level":"medium",
 "supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"}]},
{"slug":"hidden-model","visibility":"hide","supported_reasoning_levels":[]},
{"slug":"gpt-6-sol","visibility":"list","default_reasoning_level":"unknown","supported_reasoning_levels":[{"effort":"ultra"},{"effort":"Bad Value"}]}
]}`
	cat, err := ParseCodexModels([]byte(codexOut))
	if err != nil || len(cat.Models) != 2 || cat.Models[0].Default != "medium" || cat.Models[1].ID != "gpt-6-sol" {
		t.Fatalf("ParseCodexModels: %+v %v", cat, err)
	}

	// Agy models.
	agyOut := "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\ngemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\ngemini-4-neon-low\tGemini 4 Neon (Low)\n"
	agyCat, err := ParseAgyModels([]byte(agyOut))
	if err != nil || len(agyCat.Models) != 1 || !reflect.DeepEqual(agyCat.Models[0].Efforts, []string{"low", "high", "xhigh"}) {
		t.Fatalf("ParseAgyModels: %+v %v", agyCat, err)
	}

	// Codex usage.
	codexUsage := `{"id":1,"result":{"rateLimits":{"primary":{"usedPercent":38,"windowDurationMins":300,"resetsAt":1795617124},"secondary":{"usedPercent":45.25,"windowDurationMins":10080,"resetsAt":1796114125},"planType":"plus"}}}`
	report, err := ParseCodexUsage([]byte(codexUsage))
	if err != nil || report.Plan != "plus" || len(report.Groups) != 1 || len(report.Groups[0].Windows) != 2 || report.Groups[0].Windows[1].Used != 45.3 {
		t.Fatalf("ParseCodexUsage: %+v %v", report, err)
	}

	// Claude usage.
	now := time.Date(2026, 11, 25, 10, 36, 0, 0, time.UTC)
	claudeUsage := "Current session: 31% used · resets Nov 25 at 4:49am (America/Los_Angeles)\n"
	cReport, err := ParseClaudeUsage([]byte(claudeUsage), now)
	if err != nil || cReport.Groups[0].Windows[0].Used != 31 || cReport.Groups[0].Windows[0].Resets != "2026-11-25T12:49:00Z" {
		t.Fatalf("ParseClaudeUsage: %+v %v", cReport, err)
	}

	// Agy usage.
	agyUsage := `{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"Weekly","window":"weekly","remaining_fraction":0.5},{"name":"5h","window":"5h","remaining_fraction":0.94}]}]}}}`
	aReport, err := ParseAgyUsage([]byte(agyUsage))
	if err != nil || aReport.Groups[0].Windows[0].Label != "5-hour" || aReport.Groups[0].Windows[0].Used != 6 {
		t.Fatalf("ParseAgyUsage: %+v %v", aReport, err)
	}

	// Agy worktree trust escaping for sh/bash/zsh/fish.
	args, err := (Agy{}).TrustWorktreeArgs(`/tmp/a'b\c`)
	if err != nil || len(args) != 2 || args[0] != "--settings" || strings.Contains(args[1][1:len(args[1])-1], `'`) || strings.Contains(args[1], `\\`) {
		t.Fatalf("TrustWorktreeArgs: %q %v", args, err)
	}
}
