package history

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// A run that was compacted before format 31 has an unknown recency. FillRecency reads its
// rows and blocks and saves its latest start or input that is not quiet. Until then, the
// session uses the start time of the run.
func TestFillRecencyReadsRowsAndBlocks(t *testing.T) {
	s := testStore(t)
	add := func(run *Run, kind EventKind, data []byte, quiet bool) Event {
		t.Helper()
		event, err := s.append(run.SessionID, run.ID, kind, data, "", quiet)
		if err != nil {
			t.Fatal(err)
		}
		return event
	}
	// record records a run with output of more than one block. typed adds an input that
	// is not quiet after the start. A focus report after the input is quiet.
	record := func(typed bool) (*Run, Event) {
		t.Helper()
		run, err := s.NewRun(create(t, s).ID)
		if err != nil {
			t.Fatal(err)
		}
		latest := add(run, "start", []byte(`{"command":["/bin/sh","-i"],"cols":80,"rows":24}`), false)
		if typed {
			latest = add(run, "input", []byte("ls\r"), false)
		}
		add(run, "input", []byte("\x1b[I"), true)
		for range 100 {
			add(run, "output", bytes.Repeat([]byte("output\r\n"), 512), false)
		}
		run.Status, run.Ended = RunExited, Now()
		if err = s.SaveRun(run); err != nil {
			t.Fatal(err)
		}
		return run, latest
	}
	typed, input := record(true)
	started, start := record(false)
	if _, err := s.CompactRun(context.Background(), *typed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompactRun(context.Background(), *started); err != nil {
		t.Fatal(err)
	}
	// One block of the third run moves. Its later input stays a row.
	partial, _ := record(true)
	if _, _, _, err := s.compactBlock(*partial, 0); err != nil {
		t.Fatal(err)
	}
	later := add(partial, "input", []byte("\r"), false)
	if got := sqlRows(t, s.db, "SELECT count(*) FROM events WHERE run_id='"+string(typed.ID)+"' AND kind='input'"); got[0][0] != int64(0) {
		t.Fatal("an input of the compacted run is still a row", got)
	}
	if got := sqlRows(t, s.db, "SELECT count(*) FROM terminal_blocks WHERE run_id='"+string(partial.ID)+"'"); got[0][0] != int64(1) {
		t.Fatal("the partly compacted run has not one block", got)
	}
	recency := func(run *Run) []any {
		t.Helper()
		return sqlRows(t, s.db, "SELECT recency,recency_seq FROM runs WHERE id='"+string(run.ID)+"'")[0]
	}
	// An archive from before format 31 has no recency for these runs.
	if _, err := s.db.Exec("UPDATE runs SET recency='',recency_seq=0"); err != nil {
		t.Fatal(err)
	}
	updated := func(run *Run) string {
		t.Helper()
		listed, err := s.ListSessions(SessionFilter{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		for _, session := range listed.Sessions {
			if session.ID == run.SessionID {
				return session.Updated
			}
		}
		t.Fatal("the session is not in the list", run.SessionID)
		return ""
	}
	if got := updated(typed); got != typed.Started {
		t.Fatalf("a run with an unknown recency gives %s, expected its start time %s", got, typed.Started)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.FillRecency(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("a canceled fill did not stop", err)
	}
	if got := recency(typed); got[1] != int64(0) {
		t.Fatal("a canceled fill saved a recency", got)
	}
	if err := s.FillRecency(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		run   *Run
		event Event
	}{{typed, input}, {started, start}, {partial, later}} {
		if got := recency(check.run); got[0] != check.event.Created || got[1] != check.event.Seq {
			t.Fatalf("run %s has the recency %v, expected %s and %d", check.run.ID, got, check.event.Created, check.event.Seq)
		}
	}
	if got := updated(typed); got != input.Created {
		t.Fatalf("the session gives %s, expected the time of its input %s", got, input.Created)
	}
	if got := sqlRows(t, s.db, "SELECT count(*) FROM runs WHERE recency_seq=0"); got[0][0] != int64(0) {
		t.Fatal("a run still has no recency", got)
	}
}

// cancelAfter is a context whose Err reports cancellation after n calls.
type cancelAfter struct {
	context.Context
	calls, n int
}

func (c *cancelAfter) Err() error {
	if c.calls++; c.calls > c.n {
		return context.Canceled
	}
	return nil
}

// A cancellation during the read of the blocks of a run stops before the next block and
// saves nothing. The blocks of the run hold only output, so the read examines each block.
func TestFillRecencyStopsBetweenBlocks(t *testing.T) {
	s := testStore(t)
	run, err := s.NewRun(create(t, s).ID)
	if err != nil {
		t.Fatal(err)
	}
	start, err := s.Append(run.SessionID, run.ID, "start", []byte(`{"cols":80,"rows":24}`), "")
	if err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if _, err = s.Append(run.SessionID, run.ID, "output", bytes.Repeat([]byte("output\r\n"), 512), ""); err != nil {
			t.Fatal(err)
		}
	}
	run.Status, run.Ended = RunExited, Now()
	if err = s.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CompactRun(context.Background(), *run); err != nil {
		t.Fatal(err)
	}
	if got := sqlRows(t, s.db, "SELECT count(*) FROM terminal_blocks"); got[0][0].(int64) < 3 {
		t.Fatal("the run has fewer than three blocks", got)
	}
	if _, err = s.db.Exec("UPDATE runs SET recency='',recency_seq=0"); err != nil {
		t.Fatal(err)
	}
	ctx := &cancelAfter{Context: context.Background(), n: 1}
	if err = s.FillRecency(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("a fill that was canceled during the read did not stop", err)
	}
	if got := sqlRows(t, s.db, "SELECT recency_seq FROM runs"); got[0][0] != int64(0) {
		t.Fatal("a canceled fill saved a recency", got)
	}
	if err = s.FillRecency(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := sqlRows(t, s.db, "SELECT recency,recency_seq FROM runs"); got[0][0] != start.Created || got[0][1] != start.Seq {
		t.Fatalf("the run has the recency %v, expected its start %s and %d", got[0], start.Created, start.Seq)
	}
}
