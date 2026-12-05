package runtime

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

// A panic in publish must end only its terminal. The output case panics in the reader of
// the PTY. The resize case panics in the control loop.
func TestPanicInPublishEndsOnlyTheTerminal(t *testing.T) {
	writer := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(writer) })
	for _, kind := range []history.EventKind{history.EventOutput, history.EventResize} {
		t.Run(string(kind), func(t *testing.T) {
			store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			session, err := store.CreateSession("panic", t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			publish := func(event history.Event) ([]byte, error) {
				if event.Kind == kind {
					panic("publish failed")
				}
				return nil, nil
			}
			controls := make(chan Control, 1)
			if kind == history.EventResize {
				controls <- Control{Message: protocol.Message{Type: "resize", Size: protocol.Size{Rows: 30, Cols: 100}}}
			}
			launch := Launch{Run: protocol.Run{Workspace: session.Workspace, Size: protocol.Size{Rows: 24, Cols: 80}}, Shell: "/bin/sh", Env: os.Environ()}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := Run(ctx, store, session, launch, controls, publish)
				done <- err
			}()
			select {
			case err = <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("the terminal did not end after the panic")
			}
			if err == nil || !strings.Contains(err.Error(), "failed with an internal error") {
				t.Fatalf("Run = %v; want the internal error of the panic", err)
			}
			run, err := store.LatestRun(session.ID)
			if err != nil || run == nil {
				t.Fatalf("LatestRun = %v, %v", run, err)
			}
			if run.Status != history.RunFailed || run.Ended == "" || !strings.Contains(run.Detail, "failed with an internal error") {
				t.Fatalf("run = %+v; want a failed run with the internal error", run)
			}
			if strings.Contains(run.Detail, "publish failed") {
				t.Errorf("detail %q shows the cause of the panic", run.Detail)
			}
			// The shell of the terminal is gone. A signal 0 only checks the process.
			for deadline := time.Now().Add(10 * time.Second); !errors.Is(syscall.Kill(run.PID, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("process %d of the terminal still runs", run.PID)
				}
			}
		})
	}
}
