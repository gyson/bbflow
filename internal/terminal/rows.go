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
	skip    int
	pending []history.TerminalRow
	erased  bool
}

// LogRows turns on the row log. Call it before the first event.
func (s *State) LogRows() { s.rows.on = true }

// TakeRows returns the rows that left the screen since the last call, oldest first.
// erased tells that the application erased the history of the terminal since the last
// call, before these rows. The earlier rows of the log are then out of date: an
// application that erases the history prints its output again.
func (s *State) TakeRows() (rows []history.TerminalRow, erased bool) {
	rows, erased = s.rows.pending, s.rows.erased
	s.rows.pending, s.rows.erased = nil, false
	return rows, erased
}

// UnloggedRows returns the rows of the screen that the row log does not have, without the
// empty rows at their end. A row is in the log after it leaves the screen. A resize can
// move a logged row back to the screen, and this skips such a row.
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
// its trailing spaces when a wrapped row follows it.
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
	text := line.TranslateToString(!full, 0, cols)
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
		*l = rowLog{on: true, lines: lines, erased: true}
	}
	first, end := s.historyRows()
	// The history limit can drop a row before this call. That needs one event that
	// scrolls more rows than the history keeps.
	for y := max(l.next, first); y < end; y++ {
		l.pending = append(l.pending, l.rest(y, plainRow(lines, int(y-s.trim), s.term.Cols())))
	}
	if end > l.next {
		l.next, l.skip = end, 0
	}
}

// eraseRows handles an erase of the history of the normal buffer (CSI 3 J) before the
// emulator does. The rows that left the screen before the erase are out of date.
func (s *State) eraseRows(params *xterm.Params) bool {
	if s.rows.on && len(params.Params) > 0 && params.Params[0] == 3 && s.term.Buffer() == s.term.NormalBuffer() {
		s.rows.pending, s.rows.erased = nil, true
	}
	return false // The emulator erases.
}

// beforeReflow prepares the row log for a resize. A resize moves rows between the screen
// and the history, and a change of the width joins or splits wrapped rows. The returned
// function finds the first text that the log does not have after the resize.
//
// A resize keeps the lines: a line is a row and the wrapped rows that continue it. Thus
// the function counts the lines before that text. The top of the screen can split a
// line. The function then also counts the characters of the line that the log has.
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
	if start < lines.Length() && (wrapped(lines, start) || logged > 0) {
		first := start
		for first > 0 && wrapped(lines, first) {
			first--
		}
		// The history limit can drop the start of the line. Its length is then unknown,
		// and the log continues at the next line.
		if !wrapped(lines, first) {
			for y := first; y < start; y++ {
				logged += length(lines, y, cols)
			}
			start = first
		} else {
			logged = 0
		}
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
		for ; y < lines.Length(); y++ {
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
	}
}
