package terminal

import (
	"strings"
	"unicode/utf8"

	"bbflow/internal/history"

	xterm "github.com/eugenioenko/xterm-go"
)

// rowLog collects the rows that leave the screen. A row that moves from the screen into
// the history of the normal buffer does not change again, so its text is final. A status
// line or a progress bar that the application draws again on the screen never enters
// the history, so it never enters the log.
type rowLog struct {
	on bool
	// lines is the row list that next counts in. Another list means a terminal reset.
	lines *xterm.CircularList[*xterm.BufferLine]
	// next is the number of the first history row that the log does not have. Row
	// numbers count from the start of the buffer, as in historyRows.
	next int64
	// skip is the number of characters at the start of row next that the log has. A
	// change of the width can put the end of the logged text inside a row.
	skip int
	// The update of the log since the last TakeRows call.
	update history.RowUpdate
}

// LogRows turns on the row log. Call it before the first event.
func (s *State) LogRows() { s.rows.on = true }

// TakeRows returns the update of the row log since the last call: the rows that left the
// screen, and the earlier rows that are out of date. See history.RowUpdate.
func (s *State) TakeRows() history.RowUpdate {
	update := s.rows.update
	s.rows.update = history.RowUpdate{}
	return update
}

// UnloggedRows returns the rows of the screen that the row log does not have, without
// the empty rows at their end. A row is in the log after it leaves the screen, and a
// resize takes a row out of the log when it moves the row back to the screen. The log
// keeps only the rows of a line whose start the history limit dropped. See beforeReflow.
func (s *State) UnloggedRows() []history.TerminalRow {
	t := s.term
	active := t.Buffer()
	top := active.YBase
	normal := active == t.NormalBuffer()
	if normal {
		top = max(top, int(s.rows.next-s.trim))
	}
	var rows []history.TerminalRow
	for y := top; y < active.YBase+t.Rows(); y++ {
		row := plainRow(active.Lines, y, t.Cols())
		if normal {
			row = s.rows.rest(s.trim+int64(y), row)
		}
		rows = append(rows, row)
	}
	for len(rows) > 0 && rows[len(rows)-1].Text == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// rest returns the part of the row with the number y that the log does not have.
func (l *rowLog) rest(y int64, row history.TerminalRow) history.TerminalRow {
	if y != l.next || l.skip == 0 {
		return row
	}
	text := []rune(row.Text)
	return history.TerminalRow{Text: string(text[min(l.skip, len(text)):]), Wrapped: true}
}

// plainRow returns the text of the row at index y of lines, without styles. A row keeps
// the spaces that the application wrote to its end when a wrapped row follows it. It
// never keeps a cell without text at its end: the terminal leaves the last cell of a row
// empty when a character of two cells does not fit there.
func plainRow(lines *xterm.CircularList[*xterm.BufferLine], y, cols int) history.TerminalRow {
	line := lines.Get(y)
	if line == nil {
		return history.TerminalRow{}
	}
	full := false
	if y+1 < lines.Length() {
		next := lines.Get(y + 1)
		full = next != nil && next.IsWrapped
	}
	text := line.TranslateToString(true, 0, cols)
	if !full {
		// An application can write spaces to the end of a row.
		text = strings.TrimRight(text, " ")
	}
	return history.TerminalRow{Text: strings.ToValidUTF8(text, "\uFFFD"), Wrapped: line.IsWrapped}
}

// collectRows adds the new history rows of the normal buffer to the log.
func (s *State) collectRows() {
	l := &s.rows
	if !l.on {
		return
	}
	lines := s.term.NormalBuffer().Lines
	if lines != l.lines {
		// A full reset of the terminal erased the screen and the history.
		*l = rowLog{on: true, lines: lines, update: history.RowUpdate{Erased: true}}
	}
	first, end := s.historyRows()
	// The history limit can drop a row before this call. That needs one event that
	// scrolls more rows than the history keeps.
	for y := max(l.next, first); y < end; y++ {
		l.update.Rows = append(l.update.Rows, l.rest(y, plainRow(lines, int(y-s.trim), s.term.Cols())))
	}
	if end > l.next {
		l.next, l.skip = end, 0
	}
}

// eraseRows handles an erase of the history of the normal buffer (CSI 3 J) before the
// emulator does. The rows that left the screen before the erase are out of date.
func (s *State) eraseRows(params *xterm.Params) bool {
	if s.rows.on && len(params.Params) > 0 && params.Params[0] == 3 && s.term.Buffer() == s.term.NormalBuffer() {
		s.rows.update = history.RowUpdate{Erased: true}
	}
	return false // The emulator erases.
}

// retract takes the last lines out of the log. A line is a row and the wrapped rows that
// continue it.
func (l *rowLog) retract(lines int) {
	rows := l.update.Rows
	for lines > 0 && len(rows) > 0 {
		if !rows[len(rows)-1].Wrapped {
			lines--
		}
		rows = rows[:len(rows)-1]
	}
	l.update.Rows = rows
	// After an erase, the log has only the rows of this update.
	if !l.update.Erased {
		l.update.Retract += lines
	}
}

// beforeReflow prepares the row log for a resize. A resize moves rows between the screen
// and the history, and a change of the width joins or splits wrapped rows. The returned
// function finds the first text that the log does not have after the resize.
//
// A resize keeps the lines: a line is a row and the wrapped rows that continue it. Thus
// the function counts the lines before that text. The top of the screen can split a
// line. The function then also counts the characters of the line that the log has.
//
// A resize to more rows can move rows of the history back to the screen, where the
// application can write them again. The function takes the lines of these rows out of
// the log. They enter it again when they leave the screen.
//
// The history limit can drop the start of a long line. The emulator cannot give that
// line again, so the log keeps its rows, also the rows that return to the screen. Such
// a line counts its characters from the first row of the buffer.
func (s *State) beforeReflow() func() {
	l := &s.rows
	if !l.on {
		return func() {}
	}
	s.collectRows()
	lines, cols, trim := s.term.NormalBuffer().Lines, s.term.Cols(), s.trim
	wrapped := func(lines *xterm.CircularList[*xterm.BufferLine], y int) bool {
		line := lines.Get(y)
		return line != nil && line.IsWrapped
	}
	length := func(lines *xterm.CircularList[*xterm.BufferLine], y, cols int) int {
		return utf8.RuneCountInString(plainRow(lines, y, cols).Text)
	}
	// start is the first row of the line that has the first text outside the log.
	start := min(int(l.next-trim), lines.Length())
	logged := l.skip
	// headless tells that the history limit dropped the start of that line. The line
	// then counts from the first row of the buffer.
	headless := false
	if start < lines.Length() && (wrapped(lines, start) || logged > 0) {
		first := start
		for first > 0 && wrapped(lines, first) {
			first--
		}
		headless = wrapped(lines, first)
		for y := first; y < start; y++ {
			logged += length(lines, y, cols)
		}
		start = first
	}
	before := 0 // The lines that start above start.
	for y := range start {
		if !wrapped(lines, y) {
			before++
		}
	}
	return func() {
		lines, cols := s.term.NormalBuffer().Lines, s.term.Cols()
		_, end := s.historyRows()
		if lines != l.lines || s.trim != trim {
			// The resize dropped rows at the history limit. Their lines are unknown.
			l.lines, l.next, l.skip = lines, end, 0
			return
		}
		y := 0
		for ; !headless && y < lines.Length(); y++ {
			if !wrapped(lines, y) {
				if before == 0 {
					break
				}
				before--
			}
		}
		// Skip the rows of the line that the log has.
		for ; logged > 0 && y < lines.Length(); y++ {
			if n := length(lines, y, cols); logged < n {
				break
			} else {
				logged -= n
			}
			if y+1 == lines.Length() || !wrapped(lines, y+1) {
				// The line has fewer characters now, for example without spaces at its end.
				logged = 0
			}
		}
		l.next, l.skip = s.trim+int64(y), logged
		top := s.term.NormalBuffer().YBase
		if y < top || (y == top && logged == 0) {
			return
		}
		// The screen shows text that the log has. Take out each line from the line of
		// the first screen row. The rows of that line in the history enter the log again
		// at once.
		first := top
		for first > 0 && wrapped(lines, first) {
			first--
		}
		if wrapped(lines, first) {
			// The history limit dropped the start of the line of the first screen row.
			// The log keeps that line. Take out only the lines after it.
			for first = top; first < lines.Length() && wrapped(lines, first); first++ {
			}
			if first > y || (first == y && logged == 0) {
				return
			}
		}
		count := 0
		for i := first; i < min(y, lines.Length()); i++ {
			if !wrapped(lines, i) {
				count++
			}
		}
		if logged > 0 && y < lines.Length() && !wrapped(lines, y) {
			count++
		}
		l.retract(count)
		l.next, l.skip = s.trim+int64(first), 0
	}
}
