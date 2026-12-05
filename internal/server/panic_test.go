package server

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

// A panic in a step of one terminal must end only that terminal. The server stays, the
// session leaves the live sessions, and no mutex stays locked. The write of a quiet
// flag panics here: first for the echo of an input, in the reader of the PTY, and then
// at the end of the terminal.
func TestPanicInATerminalEndsOnlyThatSession(t *testing.T) {
	writer := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(writer) })
	t.Setenv("SHELL", "/bin/sh")
	s, id := composerServer(t)
	s.sessions = map[history.SessionID]*runningSession{}
	session, err := s.store.Session(id)
	if err != nil {
		t.Fatal(err)
	}
	size := protocol.Size{Rows: 24, Cols: 80}
	run, err := prepareRun(&protocol.Run{Workspace: session.Workspace, Size: size})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, peer := attachmentPair(t)
	attach := s.sessionAttachment(ctx, conn, session, run, "")
	r := s.running(id)
	if r == nil {
		t.Fatal("the session has no live terminal")
	}
	r.quiet = func(int64) error { panic("quiet flag failed") }
	attached := make(chan struct{})
	go func() { defer close(attached); attach() }()
	v := &testView{t, peer, attached}
	t.Cleanup(func() { peer.Close(); <-attached })
	v.read("session")
	v.ack(v.read("frame"))
	// The echo of an input is quiet output, so the server writes its quiet flag.
	v.send(protocol.Message{Type: "input", Data: []byte("echo panic-test\r")})
	exit := v.read("exit")
	if !strings.Contains(exit.Error, "failed with an internal error") || strings.Contains(exit.Error, "quiet flag failed") {
		t.Fatalf("exit error = %q; want the internal error without the cause", exit.Error)
	}
	if exit.Status != string(history.RunFailed) {
		t.Fatalf("exit status = %q; want failed", exit.Status)
	}
	select {
	case <-r.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the terminal did not end")
	}
	if s.running(id) != nil {
		t.Fatal("the session still has a live terminal")
	}
	latest, err := s.store.LatestRun(id)
	if err != nil || latest == nil || latest.Status != history.RunFailed {
		t.Fatalf("latest run = %+v, %v; want a failed run", latest, err)
	}
	// The server still answers, so no mutex of the terminal or of the server is locked.
	listed := make(chan error, 1)
	go func() {
		_, err := s.listSessions(history.SessionFilter{})
		r.status(time.Now())
		listed <- err
	}()
	select {
	case err = <-listed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session list did not answer after the panic")
	}
}
