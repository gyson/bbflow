package server

import (
	"context"
	"log"
	"math"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"bbflow/internal/terminal"
)

// The row log holds the text rows that left the screen of each terminal. Search history
// reads it. It is derived: the original output events stay the authoritative record,
// and a replay of them gives the same rows.
//
// A live terminal adds its rows after each event. The end of the terminal adds the rows
// that the screen still shows. A terminal without a complete log gets it from a replay:
// a terminal from before the row log, or a terminal that a server stop interrupted.

// leftRows holds the rows that left the screen with one event. first is the number of
// the first row. erased tells that the application erased the history before them.
type leftRows struct {
	rows   []history.TerminalRow
	first  int64
	erased bool
}

// finishRows completes the row log at the end of a terminal. A terminal that failed
// before its start event has no run and no log.
func (s *Server) finishRows(r *runningSession) error {
	// A search reads the screen under classifyMu. It gets the rows of the screen from
	// the terminal before this, and from the log after this, never from both.
	r.classifyMu.Lock()
	defer r.classifyMu.Unlock()
	r.mu.Lock()
	run, first, seq, rows := r.runID, r.rowsNext, r.published, r.terminal.UnloggedRows()
	r.rowsNext += int64(len(rows))
	r.rowsDone = true
	r.mu.Unlock()
	if run == "" {
		return nil
	}
	return s.store.FinishRows(run, first, seq, rows)
}

// liveRows returns the rows that the screen of a live terminal shows and that its row
// log does not have yet. See history.LiveRows.
func (s *Server) liveRows(session, run string) ([]history.TerminalRow, int64, bool) {
	r := s.running(session)
	if r == nil {
		return nil, 0, false
	}
	// publish holds classifyMu until it wrote the rows of its event. Thus the log has
	// each row below the returned number.
	r.classifyMu.Lock()
	defer r.classifyMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runID != run || r.rowsDone || r.logRows == nil {
		return nil, 0, false
	}
	return r.terminal.UnloggedRows(), r.rowsNext, true
}

// fillRowLogs builds the row log of each ended terminal that has no complete log, from
// the oldest. It runs once after the server starts. Search history reports the terminals
// that still wait.
func (s *Server) fillRowLogs(ctx context.Context) {
	runs, err := s.store.RunsWithoutRows()
	if err != nil {
		log.Printf("cannot list the terminals without a row log: %v", err)
		return
	}
	for _, run := range runs {
		rows, err := replayRows(ctx, s.store, run)
		if err == nil {
			err = s.store.ReplaceRows(run.ID, rows)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("terminal %s: cannot build the row log: %v", run.ID, err)
		}
	}
}

// replayRows returns the row log of an ended run. It applies the recorded events in the
// order and with the row numbers of a live terminal. It releases the database between
// pages of events.
func replayRows(ctx context.Context, store *history.Store, run history.Run) ([]history.LoggedRow, error) {
	state := terminal.New(protocol.Size{Cols: 80, Rows: 24})
	state.LogRows()
	var rows []history.LoggedRow
	var next, after int64
	add := func(taken []history.TerminalRow) {
		for _, row := range taken {
			rows = append(rows, history.LoggedRow{TerminalRow: row, Row: next, Seq: after})
			next++
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		events, err := store.TerminalPage(run.SessionID, run.ID, after, math.MaxInt64)
		if err != nil {
			return nil, err
		}
		if len(events) == 0 {
			break
		}
		for _, event := range events {
			after = event.Seq
			// An event with an unsupported size changes nothing. The other events still
			// give their rows.
			if _, err := state.Apply(event); err != nil {
				continue
			}
			taken, erased := state.TakeRows()
			if erased {
				rows = rows[:0]
			}
			add(taken)
		}
	}
	add(state.UnloggedRows())
	return rows, nil
}
