package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// FillRecency finds the unknown recency of each run with blocks, newest first. Such a run
// was compacted before format 31, so its input events are in its blocks. A run that ends
// later keeps the recency that its events gave. A canceled context stops between pages;
// the next call continues. A failed run does not stop the others.
func (s *Store) FillRecency(ctx context.Context) error {
	rows, err := s.db.Query("SELECT " + runColumns + ` FROM runs WHERE recency_seq=0
        AND EXISTS (SELECT 1 FROM terminal_blocks WHERE run_id=runs.id) ORDER BY rowid DESC`)
	if err != nil {
		return err
	}
	var runs []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return err
		}
		runs = append(runs, run)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	var failures error
	for _, run := range runs {
		if err = s.fillRunRecency(ctx, run); ctx.Err() != nil {
			return ctx.Err()
		} else if err != nil {
			failures = errors.Join(failures, fmt.Errorf("terminal %s: %w", run.ID, err))
		}
	}
	return failures
}

// fillRunRecency reads the start event and the input events of an ended run, from its
// rows and its blocks, and saves the latest recency event.
func (s *Store) fillRunRecency(ctx context.Context, run Run) error {
	var seq int64
	var created string
	err := s.db.QueryRow("SELECT seq,created FROM events WHERE run_id=? AND session_id=? AND kind=? ORDER BY seq DESC LIMIT 1",
		run.ID, run.SessionID, EventStart).Scan(&seq, &created)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	source := sqlSource{s.db, run.SessionID, run.ID}
	for after := int64(0); ; {
		if err = ctx.Err(); err != nil {
			return err
		}
		page, err := recordingPage(source, kindSet{EventInput}, after, math.MaxInt64)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		for _, e := range page {
			after = e.Seq
			if recencyEvent(e.Kind, e.Quiet) && e.Seq > seq {
				seq, created = e.Seq, e.Created
			}
		}
	}
	if seq == 0 {
		return nil
	}
	_, err = s.db.Exec("UPDATE runs SET recency=?,recency_seq=? WHERE id=? AND recency_seq=0", created, seq, run.ID)
	return err
}
