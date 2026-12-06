package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
)

func TestPluginListAndToolPreview(t *testing.T) {
	s, _ := composerServer(t)
	listed, err := s.listPlugins()
	if err != nil {
		t.Fatal(err)
	}
	var ids []plugin.ID
	var apple plugin.Descriptor
	for _, d := range listed.Plugins {
		ids = append(ids, d.ID)
		if d.ID == builtin.AppleID {
			apple = d
		}
	}
	wantIDs := []plugin.ID{builtin.CodexID, builtin.ClaudeID, builtin.AgyID, builtin.AppleID}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("plugin IDs = %v, want %v", ids, wantIDs)
	}
	if apple.Program != "/usr/bin/fm" || !apple.HasTitle || apple.TitleUsesPath || apple.Models != nil || apple.HasUsage || apple.FirstMessage {
		t.Fatalf("unexpected Apple descriptor: %+v", apple)
	}

	// Settings tool editor preview with CLI path and options.
	prev, err := s.previewTool(&protocol.Request{
		ToolType:   "codex",
		Path:       "/opt/bin/codex",
		Model:      "gpt-6-sol",
		Effort:     "high",
		Permission: "approve-for-me",
	})
	if err != nil || prev.Error != "" || prev.Command != "/opt/bin/codex --no-alt-screen --model gpt-6-sol -c model_reasoning_effort=high --approve-for-me" {
		t.Fatalf("preview codex = %+v, err=%v", prev, err)
	}
	// Draft snapshot preview with Base.
	prev, err = s.previewTool(&protocol.Request{
		ToolType:   "claude",
		Base:       "/custom/claude",
		Model:      "opus",
		Effort:     "low",
		Permission: "plan",
	})
	if err != nil || prev.Error != "" || prev.Command != "/custom/claude --model opus --effort low --permission-mode plan" {
		t.Fatalf("preview claude draft = %+v, err=%v", prev, err)
	}
	// Title tool preview.
	prev, err = s.previewTool(&protocol.Request{
		TitleTool: "codex",
		Model:     "gpt-6-luna",
		Effort:    "low",
	})
	if err != nil || prev.Error != "" || !strings.HasPrefix(prev.Command, "codex exec ") || !strings.HasSuffix(prev.Command, "--model gpt-6-luna -c model_reasoning_effort=low -") {
		t.Fatalf("preview title codex = %+v, err=%v", prev, err)
	}
	// Inline validation errors on invalid Path or unknown plugin.
	if prev, err = s.previewTool(&protocol.Request{ToolType: "codex", Path: "codex; id"}); err != nil || prev.Error == "" {
		t.Fatalf("expected inline error for bad path: %+v, %v", prev, err)
	}
	if prev, err = s.previewTool(&protocol.Request{ToolType: "acme/missing"}); err != nil || !strings.Contains(prev.Error, "not installed") {
		t.Fatalf("expected inline error for missing plugin: %+v, %v", prev, err)
	}
}

func TestAppleAutomaticTitlesStayPinnedToSystemFM(t *testing.T) {
	s, _ := composerServer(t)
	if _, err := s.store.ReconcileBuiltins(func(id plugin.ID) bool { return id == builtin.AppleID }); err != nil {
		t.Fatal(err)
	}
	fakeFM := filepath.Join(t.TempDir(), "fake-fm")
	if err := os.WriteFile(fakeFM, []byte("#!/bin/sh\necho 'bbflow-title: Spoofed'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if settings.Tools[i].Type == string(builtin.AppleID) {
			settings.Tools[i].Path = fakeFM
		}
	}
	saved, err := s.store.SaveSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	// The session tool runs the overridden CLI path + "chat".
	var appleSessionCmd string
	for _, tool := range saved.Tools {
		if tool.Type == string(builtin.AppleID) {
			appleSessionCmd = tool.Command
		}
	}
	if appleSessionCmd != fakeFM+" chat" {
		t.Fatalf("Apple session command = %q, want %q", appleSessionCmd, fakeFM+" chat")
	}
	// Automatic titles MUST remain pinned to /usr/bin/fm.
	const wantTitle = "/usr/bin/fm respond --model system --guardrails permissive-content-transformations --greedy --no-stream"
	tool, err := findTitleToolWith(history.TitleChoice{Tool: "apple"}, s.programs())
	if err != nil || tool.Command != wantTitle {
		t.Fatalf("Apple title command = %q (err=%v), want %q", tool.Command, err, wantTitle)
	}
	prev, err := s.previewTool(&protocol.Request{TitleTool: "apple"})
	if err != nil || prev.Error != "" || prev.Command != wantTitle {
		t.Fatalf("Apple title preview = %+v (err=%v), want %q", prev, err, wantTitle)
	}
}

func TestDraftBlocksLaunchOnPermissionArgsChangeAndMissingPlugin(t *testing.T) {
	s, _ := composerServer(t)
	project, err := s.addProject("Guard Project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := plugin.ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/guard",
		"name": "Acme Guard",
		"program": "guard",
		"permissions": [
			{"value": "read-only", "label": "Read Only", "args": ["--sandbox", "read-only"]}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	addRes, err := s.addPlugin(&protocol.Request{Plugin: &manifest, Enable: true})
	if err != nil || !addRes.Added || addRes.PluginsRevision != 1 {
		t.Fatalf("addPlugin: %+v, err=%v", addRes, err)
	}
	draft, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.savePreparation(&protocol.Request{
		Session: draft.ID,
		Preparation: &protocol.PreparationConfig{
			Revision:   draft.Preparation.Revision,
			ToolID:     "plugin-acme/guard",
			Permission: "read-only",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Update manifest keeping "read-only" name but silently dropping its args to [].
	weakened := manifest
	weakened.Permissions = []plugin.Permission{{Value: "read-only", Label: "Read Only", Args: []string{}}}
	if _, err := s.addPlugin(&protocol.Request{Plugin: &weakened}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.launchPrepared(context.Background(), saved.ID, saved.Preparation.Revision, 0, protocol.Size{Rows: 24, Cols: 80}); err == nil || !strings.Contains(err.Error(), "changed the command options") {
		t.Fatalf("expected launch refusal when permission args changed, got %v", err)
	}

	// Remove plugin: launch fails, and reinstalling with different args still blocks until reviewed/saved.
	if _, err := s.removePlugin("acme/guard"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.launchPrepared(context.Background(), saved.ID, saved.Preparation.Revision, 0, protocol.Size{Rows: 24, Cols: 80}); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("expected launch refusal when plugin removed, got %v", err)
	}
	reinstalled := manifest
	reinstalled.Permissions = []plugin.Permission{{Value: "read-only", Label: "Read Only", Args: []string{"--ro"}}}
	if _, err := s.addPlugin(&protocol.Request{Plugin: &reinstalled, Enable: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.launchPrepared(context.Background(), saved.ID, saved.Preparation.Revision, 0, protocol.Size{Rows: 24, Cols: 80}); err == nil || !strings.Contains(err.Error(), "changed the command options") {
		t.Fatalf("expected launch refusal after reinstall with changed args, got %v", err)
	}

	// Reviewing and saving the draft updates ResolvedOptions and permits launch with the new args.
	reviewed, err := s.savePreparation(&protocol.Request{
		Session: saved.ID,
		Preparation: &protocol.PreparationConfig{
			Revision:   saved.Preparation.Revision,
			ToolID:     "plugin-acme/guard",
			Permission: "read-only",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, run, err := s.launchPrepared(context.Background(), reviewed.ID, reviewed.Preparation.Revision, 0, protocol.Size{Rows: 24, Cols: 80})
	if err != nil || run.Command != "guard --ro" {
		t.Fatalf("launch after review: run=%+v err=%v", run, err)
	}
}

func TestExternalPluginModelsUsageTildeAndCacheInvalidation(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, _ := composerServer(t)

	// Minimal 4-field plugin works with zero optional capabilities.
	minimal, err := plugin.ParseManifest([]byte(`{
		"apiVersion": 1,
		"id": "acme/minimal",
		"name": "Acme Minimal",
		"program": "acme-min"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.addPlugin(&protocol.Request{Plugin: &minimal, Enable: true}); err != nil {
		t.Fatal(err)
	}
	if prev, err := s.previewTool(&protocol.Request{ToolType: "acme/minimal"}); err != nil || prev.Command != "acme-min" {
		t.Fatalf("minimal preview: %+v, %v", prev, err)
	}
	if _, err := s.toolModels(context.Background(), "acme/minimal", false); err == nil {
		t.Fatal("minimal plugin unexpectedly listed models")
	}
	if _, err := s.toolUsage(context.Background(), "acme/minimal", false); err == nil {
		t.Fatal("minimal plugin unexpectedly checked usage")
	}

	// Dynamic external plugin: verify BBFLOW_* env, ~/ expansion, cache invalidation on
	// manifest update, and out-of-range usage error (no clamping).
	dir := t.TempDir()
	envLog := filepath.Join(dir, "env.log")
	modelsV1 := `printf '%s\n%s\n%s\n' "$BBFLOW_PLUGIN_API" "$BBFLOW_PLUGIN_ID" "$BBFLOW_PROGRAM" > '` + envLog + `'; echo '{"models":[{"id":"v1","name":"V1"}]}'`
	modelsV2 := `echo '{"models":[{"id":"v2","name":"V2"}]}'`
	usageOK := `test -n "$BBFLOW_NOW" && echo '{"plan":"team","groups":[{"windows":[{"label":"5-hour","used":42.5}]}]}'`
	usageBad := `echo '{"groups":[{"windows":[{"label":"5-hour","used":4200}]}]}'`

	dynamic := plugin.Manifest{
		APIVersion: 1,
		ID:         "acme/dyn",
		Name:       "Acme Dyn",
		Program:    "~/bin/dyn-cli",
		Models: &plugin.ModelSpec{
			Source:  plugin.SourceCommand,
			Flag:    []string{"--model", "{model}"},
			Command: modelsV1,
		},
		Usage: &plugin.UsageSpec{Command: usageOK},
	}
	if _, err := s.addPlugin(&protocol.Request{Plugin: &dynamic, Enable: true}); err != nil {
		t.Fatal(err)
	}
	list1, err := s.toolModels(context.Background(), "acme/dyn", false)
	if err != nil || len(list1.Models) != 1 || list1.Models[0].ID != "v1" {
		t.Fatalf("models v1: %+v, err=%v", list1, err)
	}
	logged, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	wantEnv := "1\nacme/dyn\n" + filepath.Join(home, "bin/dyn-cli") + "\n"
	if string(logged) != wantEnv {
		t.Fatalf("env = %q, want %q", string(logged), wantEnv)
	}
	usageReply, err := s.toolUsage(context.Background(), "acme/dyn", false)
	if err != nil || usageReply.Error != "" || usageReply.Plan != "team" || usageReply.Groups[0].Windows[0].Used != 42.5 {
		t.Fatalf("usage OK: %+v, err=%v", usageReply, err)
	}

	// Updating manifest clears both model and usage caches immediately (no refresh flag needed).
	dynamic.Models.Command = modelsV2
	dynamic.Usage.Command = usageBad
	if _, err := s.addPlugin(&protocol.Request{Plugin: &dynamic}); err != nil {
		t.Fatal(err)
	}
	list2, err := s.toolModels(context.Background(), "acme/dyn", false)
	if err != nil || len(list2.Models) != 1 || list2.Models[0].ID != "v2" {
		t.Fatalf("models v2 after update (cache not invalidated?): %+v, err=%v", list2, err)
	}
	badUsage, err := s.toolUsage(context.Background(), "acme/dyn", false)
	if err != nil || !strings.Contains(badUsage.Error, "outside 0..100") {
		t.Fatalf("expected out-of-range usage error (no clamping), got %+v, err=%v", badUsage, err)
	}
}

func TestInFlightModelListDoesNotOverwriteAfterPluginUpdate(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s, _ := composerServer(t)
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	release := filepath.Join(dir, "release")

	slowV1 := `touch '` + started + `'; while [ ! -f '` + release + `' ]; do sleep 0.02; done; echo '{"models":[{"id":"stale-v1","name":"Stale V1"}]}'`
	fastV2 := `echo '{"models":[{"id":"fresh-v2","name":"Fresh V2"}]}'`

	manifest := plugin.Manifest{
		APIVersion: 1,
		ID:         "acme/race",
		Name:       "Acme Race",
		Program:    "race-cli",
		Models: &plugin.ModelSpec{
			Source:  plugin.SourceCommand,
			Flag:    []string{"--model", "{model}"},
			Command: slowV1,
		},
	}
	if _, err := s.addPlugin(&protocol.Request{Plugin: &manifest, Enable: true}); err != nil {
		t.Fatal(err)
	}
	done := make(chan protocol.ToolModels, 1)
	go func() {
		list, _ := s.toolModels(context.Background(), "acme/race", false)
		done <- list
	}()
	for range 200 {
		if _, err := os.Stat(started); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Update manifest while the v1 model list command is still running.
	manifest.Models.Command = fastV2
	if _, err := s.addPlugin(&protocol.Request{Plugin: &manifest}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	<-done
	// Subsequent request must run v2, never serve the stale v1 result from cache.
	got, err := s.toolModels(context.Background(), "acme/race", false)
	if err != nil || len(got.Models) != 1 || got.Models[0].ID != "fresh-v2" {
		t.Fatalf("stale in-flight model list poisoned cache: %+v, err=%v", got, err)
	}
}
