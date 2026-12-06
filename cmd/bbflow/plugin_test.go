package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginValidateOffline(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.json")
	content := `{
		"apiVersion": 1,
		"id": "acme/test-cli",
		"name": "Acme Test",
		"program": "acme-test",
		"models": {
			"source": "command",
			"flag": ["--model", "{model}"],
			"command": "echo '{\"models\":[{\"id\":\"fast\",\"name\":\"Fast\"}]}'"
		},
		"usage": {
			"command": "echo '{\"plan\":\"pro\",\"groups\":[{\"windows\":[{\"label\":\"Daily\",\"used\":12.5}]}]}'"
		}
	}`
	if err := os.WriteFile(valid, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// Runs offline without a server or --dir.
	if err := run([]string{"plugin", "validate", valid}); err != nil {
		t.Fatalf("validate valid manifest: %v", err)
	}
	if err := run([]string{"plugin", "validate", "--test-commands", valid}); err != nil {
		t.Fatalf("validate --test-commands: %v", err)
	}
	// Rejects unknown JSON fields.
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"apiVersion":1,"id":"acme/bad","name":"Bad","program":"bad","unknownField":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"plugin", "validate", bad}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}
	// Rejects out-of-range usage in --test-commands.
	badUsage := filepath.Join(dir, "bad-usage.json")
	if err := os.WriteFile(badUsage, []byte(`{
		"apiVersion": 1,
		"id": "acme/bad-usage",
		"name": "Bad Usage",
		"program": "bad",
		"usage": {"command": "echo '{\"groups\":[{\"windows\":[{\"label\":\"5h\",\"used\":4200}]}]}'"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"plugin", "validate", "--test-commands", badUsage}); err == nil || !strings.Contains(err.Error(), "outside 0..100") {
		t.Fatalf("expected out-of-range usage error, got %v", err)
	}
}

func TestPluginLifecycleAgainstLiveServer(t *testing.T) {
	directory := t.TempDir()
	startTestServer(t, directory)
	cli := func(args ...string) string {
		t.Helper()
		output, err := testCommand(args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s %v", args, output, err)
		}
		return string(output)
	}
	fails := func(want string, args ...string) {
		t.Helper()
		output, err := testCommand(args...).CombinedOutput()
		if err == nil || !strings.Contains(string(output), want) {
			t.Fatalf("%v: want error %q, got %s %v", args, want, output, err)
		}
	}

	listed := cli("plugin", "list")
	for _, want := range []string{"codex\tCodex\tbuiltin", "claude\tClaude Code\tbuiltin", "agy\tAntigravity\tbuiltin", "apple\tApple Foundation Models\tbuiltin\t/usr/bin/fm\toff"} {
		if !strings.Contains(listed, want) {
			t.Fatalf("plugin list missing %q:\n%s", want, listed)
		}
	}

	manifestPath := filepath.Join(t.TempDir(), "minimal.json")
	if err := os.WriteFile(manifestPath, []byte(`{"apiVersion":1,"id":"acme/minimal","name":"Acme Minimal","program":"acme-min"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := cli("plugin", "add", manifestPath)
	if !strings.Contains(out, "starts off") {
		t.Fatalf("expected starts-off note: %q", out)
	}
	if got := cli("plugin", "list"); !strings.Contains(got, "acme/minimal\tAcme Minimal\texternal\tacme-min\toff") {
		t.Fatalf("plugin list after add:\n%s", got)
	}
	fails("bbflow plugin remove acme/minimal", "tool", "remove", "Acme Minimal")
	fails("built-in", "plugin", "remove", "codex")

	// Re-add with --enable and verify removal.
	if err := os.WriteFile(manifestPath, []byte(`{"apiVersion":1,"id":"acme/enabled","name":"Acme Enabled","program":"acme-en"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out = cli("plugin", "add", "--enable", manifestPath); !strings.Contains(out, "Added and enabled") {
		t.Fatalf("unexpected output: %q", out)
	}
	if got := cli("plugin", "list"); !strings.Contains(got, "acme/enabled\tAcme Enabled\texternal\tacme-en\ton") {
		t.Fatalf("plugin list after add --enable:\n%s", got)
	}
	cli("plugin", "remove", "acme/minimal")
	cli("plugin", "remove", "acme/enabled")
	if got := cli("plugin", "list"); strings.Contains(got, "acme/") {
		t.Fatalf("removed plugins still listed:\n%s", got)
	}
}
