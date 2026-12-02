package history

import "database/sql"

// RowLogFormat is the format of the row log. Increase it when the rules that derive the
// rows change. The server then builds the log of each earlier terminal again.
const RowLogFormat = 1

// TerminalRow is one text row of a terminal without styles. Wrapped tells that the row
// continues the row before it, because the terminal wrapped a long line.
type TerminalRow struct {
	Text    string
	Wrapped bool
}

// LoggedRow is a row of the row log. Row counts the rows of one run. Seq is the output
// event that moved the row out of the screen, or the last event of the run for a row
// that the screen still showed at the end.
type LoggedRow struct {
	TerminalRow
	Row int64
	Seq int64
}

// AppendRows adds rows to the row log of a live run. The first row gets the number
// first. erased removes the earlier rows of the run first: the application erased the
// history of its terminal, so those rows are out of date.
func (s *Store) AppendRows(run string, first, seq int64, rows []TerminalRow, erased bool) error {
	if len(rows) == 0 && !erased {
		return nil
	}
	return s.writeRows(run, numbered(first, seq, rows), erased, false)
}

// FinishRows adds the rows that the screen showed at the end of a run. Then it marks the
// row log of the run as complete.
func (s *Store) FinishRows(run string, first, seq int64, rows []TerminalRow) error {
	return s.writeRows(run, numbered(first, seq, rows), false, true)
}

// ReplaceRows stores the complete row log of an ended run in place of its earlier rows.
func (s *Store) ReplaceRows(run string, rows []LoggedRow) error {
	return s.writeRows(run, rows, true, true)
}

func numbered(first, seq int64, rows []TerminalRow) []LoggedRow {
	logged := make([]LoggedRow, len(rows))
	for i, row := range rows {
		logged[i] = LoggedRow{TerminalRow: row, Row: first + int64(i), Seq: seq}
	}
	return logged
}

func (s *Store) writeRows(run string, rows []LoggedRow, erase, complete bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if erase {
		if _, err = tx.Exec("DELETE FROM terminal_rows WHERE run_id=?", run); err != nil {
			return err
		}
	}
	if len(rows) > 0 {
		var insert *sql.Stmt
		if insert, err = tx.Prepare("INSERT INTO terminal_rows(run_id,row,wrapped,text,seq) VALUES(?,?,?,?,?)"); err != nil {
			return err
		}
		defer insert.Close()
		for _, row := range rows {
			if _, err = insert.Exec(run, row.Row, row.Wrapped, row.Text, row.Seq); err != nil {
				return err
			}
		}
	}
	if complete {
		if _, err = tx.Exec("UPDATE runs SET row_log=? WHERE id=?", RowLogFormat, run); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RunsWithoutRows returns the ended runs that have no complete row log in the current
// format, oldest first. A live run gets its log from its terminal.
func (s *Store) RunsWithoutRows() ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM runs WHERE row_log<>? AND status NOT IN ('starting','running') ORDER BY rowid", RowLogFormat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}
