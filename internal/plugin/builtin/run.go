package builtin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"bbflow/internal/plugin"
)

// Run runs a support command of plugin manifests. args are the arguments after
// "bbflow plugin":
//
//   - parse FORMAT reads the output of a CLI on standard input. It prints the model list
//     or the usage report in the JSON format of models.command or usage.command. FORMAT
//     is codex-models, agy-models, claude-usage, or agy-usage.
//   - codex-usage asks codex app-server for the rate limits of the account, and it prints
//     them in the JSON format of usage.command.
//
// The commands read BBFLOW_PROGRAM and BBFLOW_NOW, which bbflow sets for the commands of
// a manifest.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, run plugin.Runner) error {
	var result any
	switch {
	case len(args) == 2 && args[0] == "parse":
		parse, ok := parsers[args[1]]
		if !ok {
			return fmt.Errorf("unknown format %q; use codex-models, agy-models, claude-usage, or agy-usage", args[1])
		}
		output, err := io.ReadAll(io.LimitReader(stdin, plugin.ModelListLimit+1))
		if err != nil {
			return err
		}
		switch {
		case len(output) > plugin.ModelListLimit:
			return fmt.Errorf("the input is larger than %d bytes", plugin.ModelListLimit)
		case len(bytes.TrimSpace(output)) == 0:
			return errors.New("the CLI printed nothing")
		}
		if result, err = parse(output, now()); err != nil {
			return err
		}
	case len(args) == 1 && args[0] == "codex-usage":
		report, err := codexUsage(ctx, run, cmp.Or(os.Getenv("BBFLOW_PROGRAM"), "codex"))
		if err != nil {
			return err
		}
		result = report
	default:
		return errors.New("use parse FORMAT or codex-usage")
	}
	return json.NewEncoder(stdout).Encode(result)
}

// parsers read the output of a CLI in each format of bbflow plugin parse.
var parsers = map[string]func(output []byte, now time.Time) (any, error){
	"codex-models": func(output []byte, _ time.Time) (any, error) { return modelList(parseCodexModels(output)) },
	"agy-models":   func(output []byte, _ time.Time) (any, error) { return modelList(parseAgyModels(output)) },
	"claude-usage": func(output []byte, now time.Time) (any, error) { return parseClaudeUsage(output, now) },
	"agy-usage":    func(output []byte, _ time.Time) (any, error) { return parseAgyUsage(output) },
}

// modelList returns a catalog in the JSON format of models.command.
func modelList(catalog plugin.Catalog, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return struct {
		Models  []plugin.Model `json:"models"`
		Efforts []string       `json:"efforts,omitempty"`
	}{catalog.Models, catalog.Efforts}, nil
}

// now returns the time of BBFLOW_NOW, or the current time.
func now() time.Time {
	if t, err := time.Parse(time.RFC3339, os.Getenv("BBFLOW_NOW")); err == nil {
		return t
	}
	return time.Now()
}
