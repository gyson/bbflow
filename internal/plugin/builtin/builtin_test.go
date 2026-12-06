package builtin

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"bbflow/internal/plugin"
)

const (
	codexModels = `{"models":[
{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","visibility":"list","default_reasoning_level":"medium",
 "supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"}]},
{"slug":"hidden-model","visibility":"hide","supported_reasoning_levels":[]},
{"slug":"gpt-6-sol","visibility":"list","default_reasoning_level":"unknown","supported_reasoning_levels":[{"effort":"ultra"},{"effort":"Bad Value"}]}
]}`
	agyModels       = "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\ngemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\ngemini-4-neon-low\tGemini 4 Neon (Low)\n"
	codexUsageReply = `{"id":1,"result":{"rateLimits":{"primary":{"usedPercent":38,"windowDurationMins":300,"resetsAt":1795617124},"secondary":{"usedPercent":45.25,"windowDurationMins":10080,"resetsAt":1796114125},"planType":"plus"}}}`
	claudeUsage     = "Current session: 31% used · resets Nov 25 at 4:49am (America/Los_Angeles)\n"
	agyUsage        = `{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"Weekly","window":"weekly","remaining_fraction":0.5},{"name":"5h","window":"5h","remaining_fraction":0.94}]}]}}}`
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
	if !slices.Equal(ids, []plugin.ID{CodexID, ClaudeID, AgyID, AppleID}) {
		t.Fatalf("unexpected built-in order: %v", ids)
	}
	// A built-in manifest is a valid third-party manifest. Only the form of the ID differs.
	for _, m := range Manifests() {
		m.ID = "sample/" + m.ID
		if err := plugin.ValidateManifest(m, plugin.OriginExternal); err != nil {
			t.Errorf("%s is not valid as a third-party manifest: %v", m.ID, err)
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
	if !slices.Equal(sessions, []plugin.ID{CodexID, ClaudeID, AgyID}) {
		t.Fatalf("session built-ins = %v, want codex, claude, agy", sessions)
	}
	if len(reg.TitlePlugins()) != 3 {
		t.Fatalf("got %d title built-ins, want 3 (codex, claude, apple)", len(reg.TitlePlugins()))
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
	} {
		m := get(tc.id)
		if got := plugin.BuildCommand(m, tc.base, tc.model, tc.effort, tc.permission); got != tc.wantCommand {
			t.Errorf("BuildCommand(%s, %q, %q, %q, %q) = %q, want %q", tc.id, tc.base, tc.model, tc.effort, tc.permission, got, tc.wantCommand)
		}
	}

	// Title command equivalence for Claude and Codex.
	claude := reg.Get(ClaudeID)
	if got := plugin.TitleCommand(claude.Manifest(), "", "haiku", ""); got != `claude -p --model haiku --restricted --tools "" --strict-mcp-config` {
		t.Fatalf("claude title = %q", got)
	}
	codex := reg.Get(CodexID)
	if got := plugin.TitleCommand(codex.Manifest(), "/opt/codex", "gpt-6-luna", "low"); !strings.HasPrefix(got, "/opt/codex exec --skip-git-repo-check ") ||
		!strings.HasSuffix(got, " -c web_search=disabled --model gpt-6-luna -c model_reasoning_effort=low -") {
		t.Fatalf("codex title = %q", got)
	}
}

func TestBuiltinParsersEquivalence(t *testing.T) {
	cat, err := parseCodexModels([]byte(codexModels))
	if err != nil || len(cat.Models) != 2 || cat.Models[0].Default != "medium" || cat.Models[1].ID != "gpt-6-sol" {
		t.Fatalf("parseCodexModels: %+v %v", cat, err)
	}
	agyCat, err := parseAgyModels([]byte(agyModels))
	if err != nil || len(agyCat.Models) != 1 || !reflect.DeepEqual(agyCat.Models[0].Efforts, []string{"low", "high", "xhigh"}) {
		t.Fatalf("parseAgyModels: %+v %v", agyCat, err)
	}
	report, err := parseCodexUsage([]byte(codexUsageReply))
	if err != nil || report.Plan != "plus" || len(report.Groups) != 1 || len(report.Groups[0].Windows) != 2 || report.Groups[0].Windows[1].Used != 45.3 {
		t.Fatalf("parseCodexUsage: %+v %v", report, err)
	}
	now := time.Date(2026, 11, 25, 10, 36, 0, 0, time.UTC)
	cReport, err := parseClaudeUsage([]byte(claudeUsage), now)
	if err != nil || cReport.Groups[0].Windows[0].Used != 31 || cReport.Groups[0].Windows[0].Resets != "2026-11-25T12:49:00Z" {
		t.Fatalf("parseClaudeUsage: %+v %v", cReport, err)
	}
	aReport, err := parseAgyUsage([]byte(agyUsage))
	if err != nil || aReport.Groups[0].Windows[0].Label != "5-hour" || aReport.Groups[0].Windows[0].Used != 6 {
		t.Fatalf("parseAgyUsage: %+v %v", aReport, err)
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

// usageRunner answers ExecUntil like codex app-server. It records the command and the
// input.
type usageRunner struct {
	command, input, output string
	err                    error
}

func (r *usageRunner) Exec(context.Context, string, []string, time.Duration, int) (string, error) {
	return "", errors.New("unexpected Exec")
}

func (r *usageRunner) ExecUntil(_ context.Context, command, input string, _ func([]byte) bool, _ time.Duration, _ int) (string, error) {
	r.command, r.input = command, input
	return r.output, r.err
}

func TestRunPrintsTheFormatsOfManifestCommands(t *testing.T) {
	t.Setenv("BBFLOW_NOW", "2026-11-25T10:36:00Z")
	t.Setenv("BBFLOW_PROGRAM", "/opt/codex")
	run := func(runner *usageRunner, input string, args ...string) (string, error) {
		var out bytes.Buffer
		err := Run(context.Background(), args, strings.NewReader(input), &out, runner)
		return out.String(), err
	}
	for _, tc := range []struct{ format, input, want string }{
		{"codex-models", codexModels, `{"models":[{"id":"gpt-6-luna","name":"gpt-6-luna","efforts":["low","medium","high"],"default":"medium"},{"id":"gpt-6-sol","name":"gpt-6-sol","efforts":["ultra"]}]}`},
		{"agy-models", agyModels, `{"models":[{"id":"gemini-4-neon","name":"Gemini 4 Neon","efforts":["low","high","xhigh"]}]}`},
		{"claude-usage", claudeUsage, `{"groups":[{"windows":[{"label":"5-hour","used":31,"resets":"2026-11-25T12:49:00Z"}]}]}`},
		{"agy-usage", agyUsage, `{"groups":[{"name":"Gemini Models","windows":[{"label":"5-hour","used":6},{"label":"Weekly","used":50}]}]}`},
	} {
		if got, err := run(nil, tc.input, "parse", tc.format); err != nil || got != tc.want+"\n" {
			t.Errorf("parse %s = %q %v, want %s", tc.format, got, err, tc.want)
		}
	}
	// codex-usage runs the program of BBFLOW_PROGRAM and keeps its input open.
	runner := &usageRunner{output: codexUsageReply}
	got, err := run(runner, "", "codex-usage")
	if err != nil || runner.command != "/opt/codex app-server" || runner.input != codexUsageRequests ||
		got != `{"plan":"plus","groups":[{"windows":[{"label":"5-hour","used":38,"resets":"2026-11-25T14:32:04Z"},{"label":"Weekly","used":45.3,"resets":"2026-12-01T08:35:25Z"}]}]}`+"\n" {
		t.Fatalf("codex-usage = %q %v, ran %q", got, err, runner.command)
	}
	t.Setenv("BBFLOW_PROGRAM", "")
	if _, err := run(&usageRunner{err: errors.New("exit status 127")}, "", "codex-usage"); err == nil || !strings.Contains(err.Error(), "codex app-server: exit status 127") {
		t.Fatalf("a failed codex-usage: %v", err)
	}
	// A command reports its error, and it prints nothing.
	for _, tc := range []struct {
		input, want string
		args        []string
	}{
		{"", "the CLI printed nothing", []string{"parse", "codex-models"}},
		{" \n", "the CLI printed nothing", []string{"parse", "claude-usage"}},
		{"{}", `unknown format "gemini-models"`, []string{"parse", "gemini-models"}},
		{"Not logged in", "Claude Code printed no usage limits: Not logged in", []string{"parse", "claude-usage"}},
		{"", "use parse FORMAT or codex-usage", []string{"parse"}},
		{"", "use parse FORMAT or codex-usage", []string{"codex-usage", "extra"}},
	} {
		if got, err := run(nil, tc.input, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) || got != "" {
			t.Errorf("%v with %q: %q %v, want the error %q", tc.args, tc.input, got, err, tc.want)
		}
	}
}
