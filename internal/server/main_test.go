package server

import (
	"context"
	"fmt"
	"os"
	"testing"

	"bbflow/internal/plugin/builtin"
)

// TestMain lets the test binary act as bbflow for the support commands of the built-in
// manifests. Their commands run "$BBFLOW_EXE" plugin parse FORMAT or plugin codex-usage,
// and BBFLOW_EXE is the running executable.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		if err := builtin.Run(context.Background(), os.Args[2:], os.Stdin, os.Stdout, CLIRunner{}); err != nil {
			fmt.Fprintln(os.Stderr, "bbflow:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
