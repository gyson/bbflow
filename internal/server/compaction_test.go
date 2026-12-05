package server

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"bbflow/internal/history"
)

// The runtime saves the ended status of a run before the server sets the last quiet
// flags and saves the screen. A pass leaves the runs of a session that is still in the
// sessions. The pass after the end of that terminal compacts them, and the quiet flag
// that the end sets stays.
func TestCompactionWaitsForTheEndOfATerminal(t *testing.T) {
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession("fixture", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.NewRun(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	store.Append(session.ID, run.ID, "start", []byte(`{"cols":80,"rows":24}`), "")
	output, err := store.Append(session.ID, run.ID, "output", []byte("done\r\n"), "done\n")
	if err != nil {
		t.Fatal(err)
	}
	run.Status, run.Ended = "exited", history.Now()
	if err = store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	store.Append(session.ID, run.ID, "run", []byte(`{"status":"exited"}`), "")

	s := &Server{store: store, sessions: map[history.SessionID]*runningSession{session.ID: {id: session.ID, runID: run.ID}}}
	s.compactPass(context.Background())
	if pending, err := store.RunsToCompact(); err != nil || len(pending) != 1 {
		t.Fatal("a pass compacted a terminal that did not end", pending, err)
	}
	// The end of the terminal sets the last quiet flag, then leaves the sessions.
	if err = store.MarkQuiet(output.Seq); err != nil {
		t.Fatal(err)
	}
	delete(s.sessions, session.ID)
	s.compactPass(context.Background())
	if pending, err := store.RunsToCompact(); err != nil || len(pending) != 0 {
		t.Fatal("the pass after the end did not compact the terminal", pending, err)
	}
	result, err := store.Query(context.Background(), fmt.Sprintf("SELECT quiet FROM terminal_events('%s') WHERE seq=%d", run.ID, output.Seq))
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0] != int64(1) {
		t.Fatal("the quiet flag is lost", result, err)
	}
	if result, err = store.Query(context.Background(), "SELECT count(*) FROM terminal_blocks"); err != nil || result.Rows[0][0] != int64(1) {
		t.Fatal("the output is not in a block", result, err)
	}
}
