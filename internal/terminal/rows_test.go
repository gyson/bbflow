package terminal

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

// rowLogFixture keeps the row log of a terminal as the server does: an erase removes the
// earlier rows, and the rows of each event follow.
type rowLogFixture struct {
	t     *testing.T
	state *State
	rows  []history.TerminalRow
}

func newRowLog(t *testing.T, cols, rows int) *rowLogFixture {
	state := New(protocol.Size{Cols: uint16(cols), Rows: uint16(rows)})
	state.LogRows()
	return &rowLogFixture{t: t, state: state}
}

func (f *rowLogFixture) apply(kind history.EventKind, data string) {
	f.t.Helper()
	if _, err := f.state.Apply(history.Event{Kind: kind, Data: []byte(data)}); err != nil {
		f.t.Fatal(err)
	}
	var logged []history.LoggedRow
	for _, row := range f.rows {
		logged = append(logged, history.LoggedRow{TerminalRow: row})
	}
	f.rows = nil
	for _, row := range f.state.TakeRows().Apply(logged, 0, 0) {
		f.rows = append(f.rows, row.TerminalRow)
	}
}

func (f *rowLogFixture) write(data string) { f.t.Helper(); f.apply("output", data) }

func (f *rowLogFixture) resize(cols, rows int) {
	f.t.Helper()
	f.apply("resize", fmt.Sprintf(`{"cols":%d,"rows":%d}`, cols, rows))
}

// texts returns the rows as text. A wrapped row starts with "↩".
func texts(rows []history.TerminalRow) []string {
	result := []string{}
	for _, row := range rows {
		text := row.Text
		if row.Wrapped {
			text = "↩" + text
		}
		result = append(result, text)
	}
	return result
}

// lines returns the log and the rows of the screen as lines. Wrapped rows join.
func (f *rowLogFixture) lines() []string {
	result := []string{}
	for _, row := range append(append([]history.TerminalRow{}, f.rows...), f.state.UnloggedRows()...) {
		if row.Wrapped && len(result) > 0 {
			result[len(result)-1] += row.Text
		} else {
			result = append(result, row.Text)
		}
	}
	return result
}

func (f *rowLogFixture) want(name string, rows ...string) {
	f.t.Helper()
	if got := texts(f.rows); !reflect.DeepEqual(got, append([]string{}, rows...)) {
		f.t.Fatalf("%s: log %q, want %q", name, got, rows)
	}
}

func TestRowLogHasEachRowThatLeavesTheScreen(t *testing.T) {
	f := newRowLog(t, 20, 3)
	f.write("one\r\ntwo\r\nthree")
	f.want("a screen that did not scroll")
	if got := texts(f.state.UnloggedRows()); !reflect.DeepEqual(got, []string{"one", "two", "three"}) {
		t.Fatal(got)
	}
	f.write("\r\nfour\r\n")
	f.want("two rows scrolled", "one", "two")
	// The screen has an empty last row. The rows of the screen end at the last text.
	if got := texts(f.state.UnloggedRows()); !reflect.DeepEqual(got, []string{"three", "four"}) {
		t.Fatal(got)
	}
	f.write("\r\nsix\r\n")
	f.want("two more rows", "one", "two", "three", "four")
	// An empty row inside the output stays in the log. The log has plain text: no color,
	// and no trailing spaces.
	f.write("\x1b[31mred\x1b[0m text   \r\n\r\n\r\n")
	f.want("an empty row and styles", "one", "two", "three", "four", "", "six", "red text")
	// Without the log, a terminal keeps no rows.
	plain := New(protocol.Size{Cols: 20, Rows: 3})
	if _, err := plain.Apply(history.Event{Kind: "output", Data: []byte("a\r\nb\r\nc\r\nd\r\n")}); err != nil {
		t.Fatal(err)
	}
	if update := plain.TakeRows(); len(update.Rows) != 0 || update.Erased || update.Retract != 0 {
		t.Fatal(update)
	}
}

func TestRowLogSkipsRowsThatTheApplicationDrawsAgain(t *testing.T) {
	f := newRowLog(t, 40, 4)
	// A status line on the last row: save the cursor, go to the
	// row, erase it, write it, restore the cursor.
	status := func(frame int) string {
		return fmt.Sprintf("\x1b7\x1b[4;1H\x1b[2K( frame %d ) 36.4k tokens\x1b8", frame)
	}
	// The output scrolls in the rows above the status line.
	f.write("\x1b[1;3r")
	for i := 0; i < 50; i++ {
		f.write(status(i))
		if i%10 == 0 {
			f.write(fmt.Sprintf("output %d\r\n", i))
		}
	}
	// A progress bar that the application writes again on its row.
	for i := 0; i <= 100; i += 10 {
		f.write(fmt.Sprintf("\rdownload %d%%", i))
	}
	f.write("\r\ndone\r\n")
	f.want("redrawn rows", "output 0", "output 10", "output 20", "output 30", "output 40")
	if got := texts(f.state.UnloggedRows()); !reflect.DeepEqual(got, []string{"download 100%", "done", "", "( frame 49 ) 36.4k tokens"}) {
		t.Fatal(got)
	}
	// A spinner that moves the cursor up and writes its rows again, as Claude Code does.
	g := newRowLog(t, 40, 6)
	g.write("answer\r\n")
	for i := 0; i < 30; i++ {
		g.write(fmt.Sprintf("spinner %d\r\nstatus\x1b[1A\r", i))
	}
	g.write("\x1b[J" + strings.Repeat("final\r\n", 8))
	g.want("a spinner", "answer", "final", "final", "final")
}

func TestRowLogKeepsWrappedRowsAsOneLine(t *testing.T) {
	f := newRowLog(t, 10, 3)
	f.write("0123456789abcdefghij tail\r\nnext\r\n\r\n\r\n")
	f.want("a wrapped line", "0123456789", "↩abcdefghij", "↩ tail", "next")
	// A row before a wrapped row keeps its spaces, so the rows join to the line.
	g := newRowLog(t, 10, 2)
	g.write("ab      cdefgh\r\n\r\n\r\n")
	g.want("spaces at a wrap", "ab      cd", "↩efgh", "")
	if got := g.lines(); !reflect.DeepEqual(got, []string{"ab      cdefgh", ""}) {
		t.Fatal(got)
	}
}

func TestRowLogFollowsAnEraseOfTheHistory(t *testing.T) {
	f := newRowLog(t, 20, 3)
	f.write("old 1\r\nold 2\r\nold 3\r\nold 4\r\n")
	f.want("before the erase", "old 1", "old 2")
	// The application erases the screen and the history, then prints its output again.
	// Rows that scroll before the erase in the same event are out of date too.
	f.write("more\r\nmore\r\n\x1b[2J\x1b[3J\x1b[Hnew 1\r\nnew 2\r\nnew 3\r\nnew 4\r\n")
	f.want("after the erase", "new 1", "new 2")
	// An erase in a later event than its output.
	f.write("\x1b[3J")
	f.want("an erase alone")
	f.write("x\r\ny\r\n")
	f.want("rows after the erase", "new 3", "new 4")
	// An erase of the screen alone keeps the log, and so does an erase of the history of
	// the alternate screen.
	f.write("\x1b[2J\x1b[H\x1b[?1049h\x1b[3Jeditor\r\n\r\n\r\n\r\n\x1b[?1049l")
	f.want("other erases", "new 3", "new 4")
	if update := f.state.TakeRows(); update.Erased {
		t.Fatal("an erase without a new event")
	}
	// A full reset erases the screen and the history.
	f.write("a\r\nb\r\nc\r\nd\r\n")
	f.write("\x1bc")
	f.want("a full reset")
	f.write("1\r\n2\r\n3\r\n4\r\n")
	f.want("rows after the reset", "1", "2")
}

func TestRowLogHasNoRowsOfTheAlternateScreen(t *testing.T) {
	f := newRowLog(t, 20, 3)
	f.write("shell 1\r\nshell 2\r\nshell 3\r\nshell 4\r\n")
	f.write("\x1b[?1049h\x1b[2J\x1b[H")
	for i := 0; i < 10; i++ {
		f.write(fmt.Sprintf("editor %d\r\n", i))
	}
	f.want("the alternate screen", "shell 1", "shell 2")
	// The view shows the alternate screen, so its rows are the rows of the screen.
	if got := texts(f.state.UnloggedRows()); !reflect.DeepEqual(got, []string{"editor 8", "editor 9"}) {
		t.Fatal(got)
	}
	f.write("\x1b[?1049l")
	if got := texts(f.state.UnloggedRows()); !reflect.DeepEqual(got, []string{"shell 3", "shell 4"}) {
		t.Fatal(got)
	}
	f.write("shell 5\r\nshell 6\r\n")
	f.want("after the alternate screen", "shell 1", "shell 2", "shell 3", "shell 4")
}

func TestRowLogKeepsEachLineOnceAcrossResizes(t *testing.T) {
	var want []string
	f := newRowLog(t, 30, 6)
	line := func(i int) {
		t.Helper()
		// Some lines wrap at each width of this test.
		text := strings.TrimRight(fmt.Sprintf("line %d %s", i, strings.Repeat("x", i%4*11)), " ")
		want = append(want, text)
		f.write(text + "\r\n")
	}
	sizes := [][2]int{{30, 6}, {30, 3}, {30, 9}, {12, 9}, {50, 4}, {20, 12}, {8, 2}, {40, 7}, {40, 20}, {15, 5}}
	n := 0
	for _, size := range sizes {
		f.resize(size[0], size[1])
		for range 7 {
			line(n)
			n++
		}
	}
	if got := f.lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines after resizes:\n%q\nwant:\n%q", got, want)
	}
	// Resizes alone add no rows and lose no rows.
	for _, size := range [][2]int{{40, 3}, {40, 30}, {10, 30}, {10, 4}, {60, 10}} {
		f.resize(size[0], size[1])
		if got := f.lines(); !reflect.DeepEqual(got, want) {
			t.Fatalf("lines after a resize to %v:\n%q\nwant:\n%q", size, got, want)
		}
	}
}

func TestRowLogSurvivesTheHistoryLimit(t *testing.T) {
	f := newRowLog(t, 200, 5)
	limit := ScrollbackRows(200)
	total := limit + 500
	for i := 0; i < total; i++ {
		f.write(fmt.Sprintf("row %d\r\n", i))
	}
	// The terminal dropped its oldest rows. The log has each row once.
	if first, _ := f.state.historyRows(); first == 0 {
		t.Fatal("the terminal kept each row")
	}
	lines := f.lines()
	if len(lines) != total || lines[0] != "row 0" || lines[total-1] != fmt.Sprintf("row %d", total-1) {
		t.Fatal(len(lines), lines[0], lines[len(lines)-1])
	}
	// A resize at the limit can drop rows. The log then continues with the new rows.
	f.resize(100, 5)
	f.write("after the resize\r\n")
	lines = f.lines()
	if got := lines[len(lines)-1]; got != "after the resize" {
		t.Fatal(got)
	}
	seen := map[string]int{}
	for _, text := range lines {
		seen[text]++
	}
	for text, count := range seen {
		if count > 1 && text != "" {
			t.Fatalf("%q is %d times in the log", text, count)
		}
	}
}

// A resize to fewer rows moves the top rows of the screen into the history. When the
// history is full, the same resize drops the oldest rows. The log must still get the
// rows that left the screen.
func TestRowLogHasTheRowsThatAResizeMovesIntoAFullHistory(t *testing.T) {
	f := newRowLog(t, 20, 6)
	var history strings.Builder
	for i := range ScrollbackRows(20) + 10 {
		fmt.Fprintf(&history, "h%d\r\n", i)
	}
	f.write(history.String())
	// The status row is below the cursor, which is on the row of C.
	f.write("A\r\nB\r\nC\r\nD\r\nE\r\nstatus\x1b[3;1H")
	f.resize(20, 4)
	lines := f.lines()
	if got := lines[len(lines)-6:]; !reflect.DeepEqual(got, []string{"A", "B", "C", "D", "E", "status"}) {
		t.Fatalf("the last lines are %q", got)
	}
	if got := texts(f.rows[len(f.rows)-2:]); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Fatalf("the log ends with %q", got)
	}
}

func TestRowLogContinuesAfterAnEmulatorPanic(t *testing.T) {
	f := newRowLog(t, 20, 3)
	f.write("a\r\nb\r\nc\r\nd\r\n")
	f.want("before the panic", "a", "b")
	// reset starts a blank emulator, as the recovery of a panic does.
	f.state.reset(f.state.Size())
	f.write("e\r\nf\r\ng\r\nh\r\n")
	f.want("after the panic", "a", "b", "e", "f")
}

// A resize to more rows moves rows of the history back to the screen. The application
// can write them again, so the log gives them up until they leave the screen again.
func TestRowLogGivesUpRowsThatReturnToTheScreen(t *testing.T) {
	f := newRowLog(t, 20, 3)
	f.write("one\r\ntwo\r\nthree\r\nfour")
	f.want("before the resize", "one")
	f.resize(20, 4)
	f.want("the row is on the screen again")
	f.write("\x1b[1;1H\x1b[2KREVISED\x1b[4;5H")
	if got := f.lines(); !reflect.DeepEqual(got, []string{"REVISED", "two", "three", "four"}) {
		t.Fatal(got)
	}
	f.write("\r\nfive\r\nsix")
	f.want("the row left the screen again", "REVISED", "two")
	// A resize that leaves the text as it was gives the same lines.
	f.resize(20, 6)
	f.resize(20, 2)
	if got := f.lines(); !reflect.DeepEqual(got, []string{"REVISED", "two", "three", "four", "five", "six"}) {
		t.Fatal(got)
	}
	// The line of the first screen row starts in the history. Its rows leave the log
	// together, and the rows in the history enter it again at once.
	g := newRowLog(t, 10, 3)
	g.write("first\r\n0123456789abcdefghijABCDEFGHIJ\r\nlast")
	g.want("a wrapped line above the screen", "first", "0123456789")
	g.resize(10, 4)
	g.want("the line is on the screen again", "first")
	g.resize(10, 2)
	g.want("the line left the screen", "first", "0123456789", "↩abcdefghij")
	if got := g.lines(); !reflect.DeepEqual(got, []string{"first", "0123456789abcdefghijABCDEFGHIJ", "last"}) {
		t.Fatal(got)
	}
}

// A character of two cells that does not fit at the end of a row leaves a cell without
// text. That cell is not a space of the line.
func TestRowLogKeepsAWordAcrossAWrapBeforeAWideCharacter(t *testing.T) {
	f := newRowLog(t, 4, 2)
	f.write("abc界d\r\n\r\n")
	f.want("a wide character at the wrap", "abc", "↩界d")
	if got := f.lines(); !reflect.DeepEqual(got, []string{"abc界d"}) {
		t.Fatal(got)
	}
	// A space that the application wrote before the wrap stays.
	g := newRowLog(t, 4, 2)
	g.write("ab  cd\r\n\r\n")
	g.want("spaces at the wrap", "ab  ", "↩cd")
}

// The history limit drops the start of a very long line. The log keeps the rows that
// it has, also across a resize that moves rows back to the screen.
func TestRowLogKeepsALineWhoseStartTheHistoryDropped(t *testing.T) {
	f := newRowLog(t, 100, 3)
	const prefix = "PREFIX-OF-A-LONG-LINE "
	body := strings.Repeat("0123456789", 102_000)
	f.write(prefix)
	for at := 0; at < len(body); at += 16_000 {
		f.write(body[at:min(at+16_000, len(body))])
	}
	if first, _ := f.state.historyRows(); first == 0 {
		t.Fatal("the terminal kept the start of the line")
	}
	check := func(name string, tail string) {
		t.Helper()
		lines := f.lines()
		if len(lines) == 0 || !strings.HasPrefix(lines[0], prefix) || lines[0] != prefix+body+tail {
			t.Fatalf("%s: %d lines, first line of %d characters, want %d", name, len(lines), len(lines[0]), len(prefix+body+tail))
		}
	}
	check("before the resize", "")
	for _, rows := range []int{4, 9, 2, 3} {
		f.resize(100, rows)
		check(fmt.Sprintf("after a resize to %d rows", rows), "")
	}
	f.resize(100, 8)
	f.write(" THE END")
	check("after more text", " THE END")
	// A complete line after the long line leaves the log and enters it again.
	f.write("\r\nnext line\r\nlast line\r\n\r\n\r\n\r\n\r\n\r\n\r\n\r\n\r\n")
	f.resize(100, 30)
	f.write("\x1b[2A\x1b[2Kchanged")
	lines := f.lines()
	if len(lines) < 3 || lines[0] != prefix+body+" THE END" || lines[1] != "next line" || lines[2] != "last line" {
		t.Fatal(len(lines), lines[1:])
	}
}
