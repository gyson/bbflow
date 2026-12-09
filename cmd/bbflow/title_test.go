package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bbflow/internal/history"
)

func TestTitleToolCommandTestsBeforeItSaves(t *testing.T) {
	directory := t.TempDir()
	// Synthetic title CLIs on the PATH of the server. Claude passes the title test, and
	// Codex fails it.
	bin := t.TempDir()
	for name, script := range map[string]string{
		"claude": "cat >/dev/null; echo 'bbflow-title: Fix login redirect'",
		"codex":  "cat >/dev/null; echo 'not signed in' >&2; exit 1",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	startTestServer(t, directory)
	t.Setenv("BBFLOW_DIR", directory)
	run := func(args ...string) (stdout, stderr string, err error) {
		t.Helper()
		var out, errors bytes.Buffer
		cmd := testCommand(append([]string{"title-tool"}, args...)...)
		cmd.Stdout, cmd.Stderr = &out, &errors
		err = cmd.Run()
		return out.String(), errors.String(), err
	}
	passes := func(args ...string) (stdout, stderr string) {
		t.Helper()
		stdout, stderr, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, stdout, stderr)
		}
		return stdout, stderr
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if stdout, stderr, err := run(args...); err == nil || !strings.Contains(stderr, want) {
			t.Fatalf("%v: want error %q, got %v\n%s%s", args, want, err, stdout, stderr)
		}
	}
	saved := func() history.Settings {
		t.Helper()
		output, err := testCommand("settings", "get").Output()
		var settings history.Settings
		if err == nil {
			err = json.Unmarshal(output, &settings)
		}
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}

	// list prints the exact command of each built-in tool.
	if stdout, _ := passes("list"); !strings.Contains(stdout, "claude      claude -p --model haiku --restricted --tools \"\" --strict-mcp-config\n") ||
		!strings.Contains(stdout, "apple       /usr/bin/fm respond --model system ") || strings.Contains(stdout, "custom") {
		t.Fatal(stdout)
	}
	if stdout, _ := passes("show"); stdout != "Title tool: None. Automatic titles are off.\n" {
		t.Fatal(stdout)
	}

	stdout, stderr := passes("set", "claude")
	if !strings.Contains(stderr, "Testing Claude with this command:\n  claude -p --model haiku --restricted --tools \"\" --strict-mcp-config\nThis can take up to 90 seconds.\n") ||
		stdout != "Claude is configured. Its test made the title \"Fix login redirect\" from a sample message.\n" {
		t.Fatalf("set claude:\n%s%s", stdout, stderr)
	}
	if stdout, _ = passes("show"); stdout != "Title tool: Claude (built-in)\nModel: haiku\nEffort: CLI default\nCommand: claude -p --model haiku --restricted --tools \"\" --strict-mcp-config\n" {
		t.Fatal(stdout)
	}
	// --model selects another model. The test runs the command with it.
	stdout, stderr = passes("set", "claude", "--model", "sonnet")
	if !strings.Contains(stderr, "  claude -p --model sonnet --restricted --tools \"\" --strict-mcp-config\n") || !strings.HasPrefix(stdout, "Claude is configured.") {
		t.Fatalf("set claude --model:\n%s%s", stdout, stderr)
	}
	before := saved()
	if before.TitleTool != "claude" || before.TitleModel != "sonnet" || before.TitleEffort != "" {
		t.Fatalf("saved: %+v", before)
	}
	fails("only title tools with model support take a model and an effort", "set", "apple", "--effort", "high")
	fails("after TOOL, give --model MODEL", "set", "claude", "--model")
	fails("after TOOL, give --model MODEL", "set", "claude", "--model", "a", "--model", "b")

	// A failed test, a wrong argument, and an unknown tool save nothing.
	fails("bbflow: Codex is not configured. The title tool is still Claude. The test failed: the command ended with exit status 1: not signed in", "set", "codex")
	fails("after TOOL, give --model MODEL", "set", "codex", "codex exec -")
	fails("title tool must be one of none, codex, claude, pi, apple", "set", "custom")
	// An empty tool is an error. Only none turns automatic titles off.
	fails("provide one title tool", "set", " ")
	fails("title tool must be one of none, codex, claude, pi, apple", "set", "claude -p")
	fails("provide one title tool", "set")
	fails("title-tool list takes no arguments", "list", "all")
	fails("unknown title-tool command", "use", "codex")
	if after := saved(); after.Revision != before.Revision || after.TitleTool != "claude" {
		t.Fatalf("a rejected change saved settings: %+v", after)
	}

	// test runs the saved tool and saves nothing.
	if stdout, _ = passes("test"); stdout != "Test passed. Claude made the title \"Fix login redirect\" from a sample message.\n" {
		t.Fatal(stdout)
	}
	if after := saved(); after.Revision != before.Revision || after.TitleTool != "claude" {
		t.Fatalf("test changed settings: %+v", after)
	}

	// None saves without a test.
	if stdout, stderr = passes("set", "none"); stdout != "Automatic titles are off.\n" || stderr != "" {
		t.Fatalf("set none:\n%s%s", stdout, stderr)
	}
	if stdout, _ = passes("show"); stdout != "Title tool: None. Automatic titles are off.\n" {
		t.Fatal(stdout)
	}
	fails("the title tool is None, so there is nothing to test", "test")
}
