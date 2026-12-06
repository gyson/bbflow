package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"bbflow/internal/client"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

const pluginUsage = `Usage:
  bbflow [--dir DIR] plugin list
  bbflow [--dir DIR] plugin add [--enable] [--reset-invalid-defaults] FILE
  bbflow [--dir DIR] plugin remove ID
  bbflow plugin validate [--test-commands] FILE

list prints each active built-in and external plugin: ID, name, origin, capabilities (session, title, or session,title), program, and on, off, or — (for title-only plugins), divided by tabs.
add installs or updates a third-party CLI plugin from a JSON manifest file without restarting the server.
A newly added session-capable plugin starts off unless --enable is set.
Put --enable and --reset-invalid-defaults before FILE.
remove uninstalls an external plugin by its ID (namespace/name). Built-in plugins cannot be removed.
validate checks a JSON manifest file offline without a running server.
--test-commands also runs models.command and usage.command and prints their normalized JSON output.`

func pluginCommand(target client.Target, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(pluginUsage)
		return nil
	}
	flags := flag.NewFlagSet("plugin "+args[0], flag.ContinueOnError)
	flags.Usage = func() { fmt.Println(pluginUsage) }
	switch args[0] {
	case "list":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("plugin list takes no arguments")
		}
		var listed protocol.PluginList
		result, err := target.Call(protocol.Request{Operation: "plugin-list"})
		if err != nil {
			return err
		}
		if err = json.Unmarshal(result, &listed); err != nil {
			return err
		}
		settings, err := loadSettings(target)
		if err != nil {
			return err
		}
		enabled := map[string]bool{}
		paths := map[string]string{}
		for _, tool := range settings.Tools {
			if tool.IsPlugin() {
				enabled[tool.Type] = tool.Enabled
				if tool.Path != "" {
					paths[tool.Type] = tool.Path
				}
			}
		}
		for _, d := range listed.Plugins {
			id := string(d.ID)
			program := d.Program
			if customPath := paths[id]; customPath != "" {
				program = customPath
			}
			var caps []string
			if d.HasSession {
				caps = append(caps, "session")
			}
			if d.HasTitle {
				caps = append(caps, "title")
			}
			state := "—"
			if d.HasSession {
				state = "off"
				if enabled[id] {
					state = "on"
				}
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Origin, strings.Join(caps, ","), program, state)
		}
		return nil

	case "add":
		enable := flags.Bool("enable", false, "enable the plugin immediately")
		reset := flags.Bool("reset-invalid-defaults", false, "clear saved defaults invalidated by an update")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		rest := args[1:]
		terminated := flags.NArg() < len(rest) && rest[len(rest)-flags.NArg()-1] == "--"
		if !terminated && flags.NArg() > 1 {
			for _, extra := range flags.Args()[1:] {
				if extra == "--enable" || extra == "-enable" || extra == "--reset-invalid-defaults" || extra == "-reset-invalid-defaults" {
					return errors.New("put options before FILE, for example: bbflow plugin add --enable manifest.json")
				}
			}
		}
		if flags.NArg() != 1 {
			return errors.New("provide the path of one JSON manifest file, for example: bbflow plugin add manifest.json")
		}
		manifest, err := readPluginManifest(flags.Arg(0))
		if err != nil {
			return err
		}
		result, err := target.Call(protocol.Request{
			Operation:            "plugin-add",
			Plugin:               &manifest,
			Enable:               *enable,
			ResetInvalidDefaults: *reset,
		})
		if err != nil {
			return err
		}
		var res protocol.PluginAddResult
		if err = json.Unmarshal(result, &res); err != nil {
			return err
		}
		if res.Added {
			switch {
			case !manifest.HasSession():
				fmt.Printf("Added title-only plugin %q (%s). Select it with: bbflow title-tool set %s\n", manifest.Name, manifest.ID, manifest.ID)
			case *enable:
				fmt.Printf("Added and enabled plugin %q (%s).\n", manifest.Name, manifest.ID)
			default:
				fmt.Printf("Added plugin %q (%s). It starts off; turn it on with: bbflow tool enable %q\n", manifest.Name, manifest.ID, manifest.Name)
			}
		} else {
			fmt.Printf("Updated plugin %q (%s).\n", manifest.Name, manifest.ID)
		}
		return nil

	case "remove":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("provide the ID of one external plugin to remove, for example: bbflow plugin remove namespace/name")
		}
		id := plugin.ID(strings.TrimSpace(flags.Arg(0)))
		result, err := target.Call(protocol.Request{Operation: "plugin-remove", PluginID: id})
		if err != nil {
			return err
		}
		var res protocol.PluginRemoveResult
		if err = json.Unmarshal(result, &res); err != nil {
			return err
		}
		if res.TitleReset {
			fmt.Printf("Removed plugin %q (%s). Automatic titles were reset to None.\n", res.Name, id)
		} else {
			fmt.Printf("Removed plugin %q (%s).\n", res.Name, id)
		}
		return nil

	case "validate":
		testCommands := flags.Bool("test-commands", false, "run models.command and usage.command and validate their output")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		rest := args[1:]
		terminated := flags.NArg() < len(rest) && rest[len(rest)-flags.NArg()-1] == "--"
		if !terminated && flags.NArg() > 1 && (slices.Contains(flags.Args()[1:], "--test-commands") || slices.Contains(flags.Args()[1:], "-test-commands")) {
			return errors.New("put --test-commands before FILE, for example: bbflow plugin validate --test-commands manifest.json")
		}
		if flags.NArg() != 1 {
			return errors.New("provide the path of one JSON manifest file, for example: bbflow plugin validate manifest.json")
		}
		manifest, err := readPluginManifest(flags.Arg(0))
		if err != nil {
			return err
		}
		fmt.Printf("Valid plugin %q (%s).\n", manifest.Name, manifest.ID)
		if !*testCommands {
			return nil
		}
		ext, err := plugin.NewExternal(manifest)
		if err != nil {
			return err
		}
		ctx := context.Background()
		runner := cliPluginRunner{}
		ran := false
		if manifest.Models != nil && manifest.Models.Source == plugin.SourceCommand {
			ran = true
			catalog, err := ext.ListModels(ctx, runner, manifest.Program)
			if err != nil {
				return err
			}
			encoded, err := json.MarshalIndent(catalog, "", "  ")
			if err != nil {
				return err
			}
			fmt.Printf("models:\n%s\n", encoded)
		}
		if manifest.Usage != nil && manifest.Usage.Command != "" {
			ran = true
			report, err := ext.CheckUsage(ctx, runner, manifest.Program, time.Now())
			if err != nil {
				return err
			}
			encoded, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				return err
			}
			fmt.Printf("usage:\n%s\n", encoded)
		}
		if !ran {
			fmt.Println("This manifest has no dynamic models.command or usage.command to test.")
		}
		return nil

	default:
		return fmt.Errorf("unknown plugin command %q\n%s", args[0], pluginUsage)
	}
}

func readPluginManifest(path string) (plugin.Manifest, error) {
	file, err := os.Open(path)
	if err != nil {
		return plugin.Manifest{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, plugin.MaxManifestBytes+1))
	if err != nil {
		return plugin.Manifest{}, err
	}
	if len(data) > plugin.MaxManifestBytes {
		return plugin.Manifest{}, fmt.Errorf("plugin manifest exceeds %d bytes", plugin.MaxManifestBytes)
	}
	return plugin.ParseManifest(data)
}

type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// cliPluginRunner runs dynamic manifest commands offline for `bbflow plugin validate --test-commands`.
type cliPluginRunner struct{}

func resolveShell() (string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	if !filepath.IsAbs(shell) && filepath.Base(shell) != shell {
		return "", errors.New("SHELL must be an absolute path or a name on PATH")
	}
	path, err := exec.LookPath(shell)
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

func (cliPluginRunner) Exec(ctx context.Context, command, input string, extraEnv []string, timeout time.Duration, limit int) (string, error) {
	shell, err := resolveShell()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "bbflow-plugin-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-c", command)
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(os.Environ()), extraEnv...)
	cmd.Stdin = strings.NewReader(input)
	stdout := &boundedBuffer{limit: limit}
	stderr := &boundedBuffer{limit: 4 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("the command did not finish in %s", timeout)
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return "", fmt.Errorf("the command ended with %w", err)
		}
		return "", fmt.Errorf("the command ended with %w: %s", err, detail)
	}
	return stdout.String(), nil
}

func (cliPluginRunner) ExecUntil(context.Context, string, string, func([]byte) bool, time.Duration, int) (string, error) {
	return "", errors.New("streaming commands are not used by external plugins")
}
