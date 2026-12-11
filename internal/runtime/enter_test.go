package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

// chunkReader reads the terminal in raw mode and prints the bytes of each read in
// hexadecimal. A CLI that submits only an Enter that it reads alone acts on these reads.
const chunkReader = `stty raw -echo
printf 'READY\r\n'
while :; do
  printf 'CHUNK %s\r\n' "$(dd bs=4096 count=1 2>/dev/null | od -An -tx1 | tr -d ' \n')"
done
`

// readsOf starts a terminal that runs chunkReader. It returns a function that sends one
// control and waits for the reads that the control gives.
func readsOf(t *testing.T) func(control Control, reads int) []string {
	t.Helper()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("enter", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "chunks")
	if err := os.WriteFile(script, []byte(chunkReader), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var output strings.Builder
	parser := &history.Text{}
	publish := func(event history.Event) ([]byte, error) {
		if event.Kind == history.EventOutput {
			mu.Lock()
			defer mu.Unlock()
			output.WriteString(parser.Push(event.Data))
		}
		return nil, nil
	}
	text := func() string { mu.Lock(); defer mu.Unlock(); return output.String() }
	controls := make(chan Control)
	launch := Launch{Run: protocol.Run{Workspace: session.Workspace, Command: "sh " + script, Size: protocol.Size{Rows: 24, Cols: 80}}, Shell: "/bin/sh", Env: os.Environ()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, store, session, launch, controls, publish)
	}()
	t.Cleanup(func() { cancel(); <-done; store.Close() })
	until(t, "the reader", func() bool { return strings.Contains(text(), "READY") })
	return func(control Control, reads int) []string {
		t.Helper()
		before := strings.Count(text(), "CHUNK ")
		// The reader waits in its read now, so it reads each write that comes alone.
		time.Sleep(300 * time.Millisecond)
		controls <- control
		until(t, "the reads", func() bool { return strings.Count(text(), "CHUNK ") >= before+reads })
		time.Sleep(300 * time.Millisecond)
		var got []string
		for _, line := range strings.Split(text(), "\n") {
			if chunk, ok := strings.CutPrefix(strings.TrimSpace(line), "CHUNK "); ok {
				got = append(got, chunk)
			}
		}
		return got[before:]
	}
}

// A send gives the CLI its text and its Enter in two reads. The receipt comes after both
// writes. Other input stays one write.
func TestASendWritesItsEnterAlone(t *testing.T) {
	send := readsOf(t)
	acked := make(chan time.Time, 1)
	start := time.Now()
	got := send(Control{Message: protocol.Message{Type: "input", Data: []byte("hi\r"), ID: "draft-1"}, Submit: true, Ack: func(err error) {
		if err != nil {
			t.Error(err)
		}
		acked <- time.Now()
	}}, 2)
	if want := []string{"6869", "0d"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("reads of a send %q, want %q", got, want)
	}
	if at := <-acked; at.Sub(start) < enterPause {
		t.Errorf("the receipt came %v after the send, before the pause", at.Sub(start))
	}
	if got = send(Control{Message: protocol.Message{Type: "input", Data: []byte("ab\r")}}, 1); strings.Join(got, " ") != "61620d" {
		t.Errorf("reads of typed input %q, want one read", got)
	}
}
