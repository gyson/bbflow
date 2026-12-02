package server

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"bbflow/internal/terminal"
)

// rowsFixture records a live terminal of 30 columns and 4 rows with a row log.
type rowsFixture struct {
	t   *testing.T
	s   *Server
	r   *runningSession
	run *history.Run
}

func newRowsFixture(t *testing.T, log bool) *rowsFixture {
	t.Helper()
	s, sid := composerServer(t)
	s.sessions = map[string]*runningSession{}
	run, err := s.store.NewRun(sid)
	if err != nil {
		t.Fatal(err)
	}
	run.Status = "running"
	if err = s.store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	r := &runningSession{id: sid, terminal: terminal.New(protocol.Size{Cols: 30, Rows: 4})}
	if log {
		r.terminal.LogRows()
		r.logRows = s.store.AppendRows
	}
	s.sessions[sid] = r
	f := &rowsFixture{t, s, r, run}
	f.publish("start", `{"cols":30,"rows":4,"tool":"Fixture"}`)
	return f
}

func (f *rowsFixture) publish(kind, data string) {
	f.t.Helper()
	recorded, err := f.s.store.Append(f.r.id, f.run.ID, kind, []byte(data), "")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = f.r.publish(recorded); err != nil {
		f.t.Fatal(err)
	}
}

// end ends the terminal as the server does after the process exits.
func (f *rowsFixture) end() {
	f.t.Helper()
	if err := f.s.finishRows(f.r); err != nil {
		f.t.Fatal(err)
	}
	f.run.Status, f.run.Ended = "exited", history.Now()
	if err := f.s.store.SaveRun(f.run); err != nil {
		f.t.Fatal(err)
	}
	delete(f.s.sessions, f.r.id)
}

// logged returns the rows of the row log as "number:seq:text". A wrapped row has "↩"
// before its text.
func (f *rowsFixture) logged() []string {
	f.t.Helper()
	result, err := f.s.store.Query(context.Background(), "SELECT row,seq,wrapped,text FROM terminal_rows WHERE run_id='"+f.run.ID+"' ORDER BY row")
	if err != nil {
		f.t.Fatal(err)
	}
	rows := []string{}
	for _, row := range result.Rows {
		mark := ""
		if row[2] == int64(1) {
			mark = "↩"
		}
		rows = append(rows, fmt.Sprintf("%d:%d:%s%s", row[0], row[1], mark, row[3]))
	}
	return rows
}

func (f *rowsFixture) search(query string) []string {
	f.t.Helper()
	page, err := f.s.store.Search(context.Background(), history.SearchFilter{Query: query, Session: f.r.id}, f.s.liveRows)
	if err != nil {
		f.t.Fatal(err)
	}
	hits := []string{}
	for _, hit := range page.Matches {
		before := hit.Context.Before[strings.LastIndex(hit.Context.Before, "\n")+1:]
		after, _, _ := strings.Cut(hit.Context.After, "\n")
		hits = append(hits, fmt.Sprintf("%d:%s", hit.Anchor.Row, before+hit.Context.Match+after))
	}
	return hits
}

// script is output with a status line that the application draws again, a wrapped line,
// a resize, and an application that erases the history and prints its output again.
func (f *rowsFixture) script() {
	f.t.Helper()
	status := func(n int) string { return fmt.Sprintf("\x1b7\x1b[4;1H\x1b[2Kworking %d tokens\x1b8", n) }
	f.publish("output", "\x1b[1;3r")
	for i := range 6 {
		f.publish("output", status(i))
		f.publish("output", fmt.Sprintf("answer %d\r\n", i))
	}
	f.publish("output", "a long answer that the terminal wraps at its width\r\n")
	f.publish("resize", `{"cols":20,"rows":5}`)
	f.publish("output", "\x1b[r\x1b[5;1Hafter the resize\r\n")
}

func TestLiveRowLogMatchesReplay(t *testing.T) {
	f := newRowsFixture(t, true)
	f.script()
	// Each frame of the status line is in the output events. The log has none of them.
	for i, row := range f.logged()[:6] {
		if !strings.HasPrefix(row, fmt.Sprintf("%d:", i)) || !strings.HasSuffix(row, fmt.Sprintf(":answer %d", i)) {
			t.Fatal(f.logged())
		}
	}
	for _, row := range f.logged() {
		if strings.Contains(row, "working") {
			t.Fatal("the log has a row that the application drew again", f.logged())
		}
	}
	// Search reads the log and then the rows of the screen. The screen has the status
	// line once.
	if got := f.search("answer 5"); !reflect.DeepEqual(got, []string{"5:answer 5"}) {
		t.Fatal(got)
	}
	if got := f.search("after the resize"); len(got) != 1 {
		t.Fatal(got)
	}
	if got := f.search("working"); len(got) != 1 || !strings.HasSuffix(got[0], ":working 5 tokens") {
		t.Fatal(got)
	}
	// A match can start in the log and end on the screen.
	if got := f.search("terminal wraps at its width"); len(got) != 1 {
		t.Fatal(got, f.logged())
	}
	rows, first, ok := f.s.liveRows(f.r.id, f.run.ID)
	if !ok || first != int64(len(f.logged())) || len(rows) == 0 {
		t.Fatal(rows, first, ok)
	}
	if _, _, ok = f.s.liveRows(f.r.id, "another-run"); ok {
		t.Fatal("another run has the screen of the live terminal")
	}
	f.end()
	if _, _, ok = f.s.liveRows(f.r.id, f.run.ID); ok {
		t.Fatal("an ended terminal has a live screen")
	}
	// The end of the terminal adds the rows of the screen, with the last event.
	live := f.logged()
	if last := live[len(live)-1]; !strings.HasSuffix(last, fmt.Sprintf(":%d:after the resize", f.r.published)) {
		t.Fatal(live)
	}
	if got := f.search("working"); len(got) != 1 {
		t.Fatal(got)
	}
	// A replay of the events gives the same rows, numbers, and events.
	replayed, err := replayRows(context.Background(), f.s.store, *f.run)
	if err != nil {
		t.Fatal(err)
	}
	var again []string
	for _, row := range replayed {
		mark := ""
		if row.Wrapped {
			mark = "↩"
		}
		again = append(again, fmt.Sprintf("%d:%d:%s%s", row.Row, row.Seq, mark, row.Text))
	}
	if !reflect.DeepEqual(again, live) {
		t.Fatalf("replay:\n%q\nlive:\n%q", again, live)
	}
	if runs, err := f.s.store.RunsWithoutRows(); err != nil || len(runs) != 0 {
		t.Fatal(runs, err)
	}
}

func TestRowLogFollowsAnEraseOfTheHistory(t *testing.T) {
	f := newRowsFixture(t, true)
	print := func(lines ...string) {
		t.Helper()
		f.publish("output", "\x1b[2J\x1b[3J\x1b[H"+strings.Join(lines, "\r\n")+"\r\n")
	}
	print("message 1", "reply 1", "message 2", "reply 2", "prompt")
	if got := f.search("message 1"); !reflect.DeepEqual(got, []string{"0:message 1"}) {
		t.Fatal(got)
	}
	// The application prints its output again. The log keeps one copy, and the row
	// numbers continue.
	print("message 1", "reply 1", "message 2", "reply 2", "message 3", "reply 3", "prompt")
	if got := f.search("message"); !reflect.DeepEqual(got, []string{"2:message 1", "4:message 2", "6:message 3"}) {
		t.Fatal(got, f.logged())
	}
	f.end()
	live := f.logged()
	replayed, err := replayRows(context.Background(), f.s.store, *f.run)
	if err != nil || len(replayed) != len(live) || replayed[0].Row != 2 || replayed[0].Text != "message 1" {
		t.Fatal(replayed, live, err)
	}
}

func TestFillRowLogsReplaysEndedTerminals(t *testing.T) {
	// The terminal ran without a row log, as before the row log, or its server stopped
	// before the end of the terminal.
	f := newRowsFixture(t, false)
	f.script()
	f.run.Status, f.run.Ended = "interrupted", history.Now()
	if err := f.s.store.SaveRun(f.run); err != nil {
		t.Fatal(err)
	}
	delete(f.s.sessions, f.r.id)
	// A part of a log from the interrupted terminal.
	if err := f.s.store.AppendRows(f.run.ID, 0, 1, history.RowUpdate{Rows: []history.TerminalRow{{Text: "a row of the interrupted log"}}}); err != nil {
		t.Fatal(err)
	}
	page, err := f.s.store.Search(context.Background(), history.SearchFilter{Query: "answer", Scope: "all"}, f.s.liveRows)
	if err != nil || !page.Preparing || len(page.Matches) != 0 {
		t.Fatal(page, err)
	}
	// A stopped server builds no log.
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	f.s.fillRowLogs(stopped)
	if runs, err := f.s.store.RunsWithoutRows(); err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	f.s.fillRowLogs(context.Background())
	page, err = f.s.store.Search(context.Background(), history.SearchFilter{Query: "answer", Scope: "all"}, f.s.liveRows)
	if err != nil || page.Preparing || len(page.Matches) != 7 {
		t.Fatal(page, err)
	}
	rows := strings.Join(f.logged(), "\n")
	if !strings.HasSuffix(f.logged()[0], ":answer 0") || strings.Contains(rows, "interrupted log") || strings.Count(rows, "working") != 1 {
		t.Fatal(f.logged())
	}
	if runs, err := f.s.store.RunsWithoutRows(); err != nil || len(runs) != 0 {
		t.Fatal(runs, err)
	}
}

// The row log is derived. A failed write does not stop the terminal, and the end of the
// terminal builds the log from the recorded events.
func TestRowLogRepairsAFailedWriteAtTheEnd(t *testing.T) {
	f := newRowsFixture(t, true)
	writes, fail := 0, true
	f.r.logRows = func(run string, first, seq int64, update history.RowUpdate) error {
		writes++
		if fail && len(update.Rows) > 0 {
			fail = false
			return errors.New("fixture: the disk is full")
		}
		return f.s.store.AppendRows(run, first, seq, update)
	}
	for i := range 8 {
		f.publish("output", fmt.Sprintf("line %d\r\n", i))
	}
	// The first row write failed. The terminal continues, and the log gets no more rows.
	if rows := f.logged(); len(rows) != 0 {
		t.Fatal(rows)
	}
	before := writes
	f.publish("output", "more\r\n")
	if writes != before {
		t.Fatal("the log got a row after a failed write")
	}
	// Search does not read a log with a missing row. It tells that the terminal waits.
	if _, _, ok := f.s.liveRows(f.r.id, f.run.ID); ok {
		t.Fatal("a failed log gives the rows of its screen")
	}
	page, err := f.s.store.Search(context.Background(), history.SearchFilter{Query: "line", Session: f.r.id}, f.s.liveRows)
	if err != nil || len(page.Matches) != 0 || !page.Preparing {
		t.Fatal(page, err)
	}
	f.end()
	rows := f.logged()
	if len(rows) != 9 || !strings.HasSuffix(rows[0], ":line 0") || !strings.HasPrefix(rows[0], "0:") || !strings.HasSuffix(rows[8], ":more") {
		t.Fatal(rows)
	}
	if runs, err := f.s.store.RunsWithoutRows(); err != nil || len(runs) != 0 {
		t.Fatal(runs, err)
	}
	if got := f.search("line 0"); !reflect.DeepEqual(got, []string{"0:line 0"}) {
		t.Fatal(got)
	}
}

// A resize to more rows moves logged rows back to the screen. The live log and the
// replay give them up in the same way, and they get the text that the screen has when
// they leave it again.
func TestRowLogFollowsRowsThatReturnToTheScreen(t *testing.T) {
	f := newRowsFixture(t, true)
	f.publish("output", "one\r\ntwo\r\nthree\r\nfour\r\nfive\r\nsix")
	if got := f.search("one"); !reflect.DeepEqual(got, []string{"0:one"}) {
		t.Fatal(got, f.logged())
	}
	f.publish("resize", `{"cols":30,"rows":6}`)
	if rows := f.logged(); len(rows) != 0 {
		t.Fatal(rows)
	}
	f.publish("output", "\x1b[1;1H\x1b[2KREVISED\x1b[6;4H")
	// The screen gives the row with a new number. The earlier number is not used again.
	if got := f.search("REVISED"); !reflect.DeepEqual(got, []string{"2:REVISED"}) {
		t.Fatal(got)
	}
	if got := f.search("one"); len(got) != 0 {
		t.Fatal(got)
	}
	f.publish("output", "\r\nseven\r\neight")
	f.end()
	live := f.logged()
	if !strings.HasSuffix(live[0], ":REVISED") || !strings.HasSuffix(live[len(live)-1], ":eight") || len(live) != 8 {
		t.Fatal(live)
	}
	replayed, err := replayRows(context.Background(), f.s.store, *f.run)
	if err != nil || len(replayed) != len(live) {
		t.Fatal(replayed, err)
	}
	for i, row := range replayed {
		if live[i] != fmt.Sprintf("%d:%d:%s", row.Row, row.Seq, row.Text) {
			t.Fatalf("row %d: replay %+v, live %q", i, row, live[i])
		}
	}
}
