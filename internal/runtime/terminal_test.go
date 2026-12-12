package runtime

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

// A panic in publish must end only its terminal. The start case panics before the
// process starts. The output case panics in the reader of the PTY. The resize case
// panics in the control loop, while a foreground job of the shell writes output. That
// job has a process group of its own and ignores SIGHUP.
func TestPanicInPublishEndsOnlyTheTerminal(t *testing.T) {
	writer := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(writer) })
	for _, kind := range []history.EventKind{history.EventStart, history.EventOutput, history.EventResize} {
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
			var published atomic.Int64
			publish := func(event history.Event) ([]byte, error) {
				published.Add(1)
				if event.Kind == kind {
					panic("publish failed")
				}
				return nil, nil
			}
			launch := Launch{Run: protocol.Run{Workspace: session.Workspace, Size: protocol.Size{Rows: 24, Cols: 80}}, Shell: "/bin/sh", Env: os.Environ()}
			job := filepath.Join(t.TempDir(), "job")
			if kind == history.EventResize {
				launch.Command = `sh -c 'trap "" HUP; echo $$ > "` + job + `"; while :; do echo tick; sleep 0.02; done'`
			}
			controls := make(chan Control, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := Run(ctx, store, session, launch, controls, publish)
				done <- err
			}()
			jobPID := 0
			// A failed test must not leave the job, which ignores SIGHUP.
			t.Cleanup(func() {
				if jobPID != 0 {
					syscall.Kill(-jobPID, syscall.SIGKILL)
				}
			})
			if kind == history.EventResize {
				// The job writes its process ID when it runs. Then the resize panics.
				for deadline := time.Now().Add(10 * time.Second); jobPID == 0; time.Sleep(10 * time.Millisecond) {
					if data, err := os.ReadFile(job); err == nil {
						jobPID, _ = strconv.Atoi(strings.TrimSpace(string(data)))
					}
					if time.Now().After(deadline) {
						t.Fatal("the foreground job did not start")
					}
				}
				controls <- Control{TerminalControl: protocol.TerminalControl{Type: "resize", Size: protocol.Size{Rows: 30, Cols: 100}}}
			}
			select {
			case err = <-done:
			case <-time.After(20 * time.Second):
				t.Fatal("the terminal did not end after the panic")
			}
			if err == nil || !strings.Contains(err.Error(), "failed with an internal error") {
				t.Fatalf("Run = %v; want the internal error of the panic", err)
			}
			// The reader of the PTY ended before the return, so no event comes later.
			events := published.Load()
			time.Sleep(200 * time.Millisecond)
			if later := published.Load(); later != events {
				t.Fatalf("publish got %d events after the return", later-events)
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
			if kind == history.EventStart {
				if run.PID != 0 {
					t.Fatalf("run has the process %d; want no process", run.PID)
				}
				return
			}
			// The shell and the job are gone. A signal 0 only checks the process.
			for _, pid := range []int{run.PID, jobPID} {
				if pid == 0 {
					continue
				}
				for deadline := time.Now().Add(10 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("process %d of the terminal still runs", pid)
					}
				}
			}
		})
	}
}
