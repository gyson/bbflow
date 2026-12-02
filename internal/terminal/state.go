// Package terminal owns the headless terminal and renders ANSI for display only. Store
// original PTY bytes in the archive. Do not put them in the client render queue.
package terminal

import (
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	xterm "github.com/eugenioenko/xterm-go"
)

const (
	// historyCells limits the normal-buffer history of a terminal to about this number of
	// cells. The emulator allocates all cells of a row, also blank cells. Thus rows ×
	// columns sets its memory, not the length of the text. A narrow terminal wraps text
	// into more rows, so it keeps more rows.
	historyCells = 1_000_000
	// minScrollbackRows keeps the 10,000 rows of earlier releases at every width.
	minScrollbackRows = 10_000
	// MaxScrollbackRows limits the fixed cost of each row in a very narrow terminal.
	MaxScrollbackRows = 50_000
	// widenCells limits the cells that a resize to more columns allocates. xterm-go widens
	// all history rows before it joins wrapped rows. This is the largest steady state:
	// minScrollbackRows rows at 512 columns.
	widenCells = minScrollbackRows * 512
	// historyBudget limits the rendered history rows that a view keeps. Rows with many
	// styles can be large. The budget bounds memory, saved screens, and frames.
	historyBudget = 8 << 20
	// frameLimit keeps a base64 frame below the 16 MiB protocol message limit.
	frameLimit = 11 << 20
)

func ValidSize(size protocol.Size) bool {
	return size.Cols >= 2 && size.Cols <= 512 && size.Rows >= 1 && size.Rows <= 256
}

// ScrollbackRows returns the number of normal-buffer history rows that a terminal or a
// view of this width keeps. The browser client uses the same function.
func ScrollbackRows(cols int) int {
	return min(MaxScrollbackRows, max(minScrollbackRows, historyCells/cols))
}

// State requires the owning session's lock. It generates responses even without a
// client. Replay callers discard these responses and write no input.
type State struct {
	term      *xterm.Terminal
	lines     *xterm.CircularList[*xterm.BufferLine]
	trim      int64
	epoch     int64
	responses []byte
	history   Cache
	shown     shown
	mark      shown // What a view showed at the latest Mark call.
	rows      rowLog
}

// shown is a copy of what a view shows after the latest event that ApplyChange compared:
// the cells of the screen and the range of rows in history. Apply makes the copy out of
// date, so ApplyChange copies the screen again before its event. Mark keeps a second
// copy in the same form.
type shown struct {
	current    bool
	buffer     *xterm.Buffer
	epoch      int64
	first, end int64 // The rows in the history of the normal buffer, see historyRows.
	rows       []*xterm.BufferLine
	a, b       *xterm.CellData // Reused for each comparison.
	// empty stays empty. LoadCell keeps it for a cell without extended attributes, so a
	// comparison does not allocate.
	empty *xterm.ExtendedAttrs
}

// Cache keeps rendered history rows for one width. Row numbers count from the start of
// the buffer. They stay stable when the emulator trims old rows. A new epoch or width
// discards the rows.
type Cache struct {
	cols  int
	epoch int64
	first int64
	rows  []string
	bytes int
}

func (c *Cache) end() int64 { return c.first + int64(len(c.rows)) }

func (c *Cache) reset(cols int, epoch, first int64) {
	*c = Cache{cols: cols, epoch: epoch, first: first}
}

func (c *Cache) dropTo(first int64) {
	for len(c.rows) > 0 && c.first < first {
		c.bytes -= rowCost(c.rows[0])
		c.rows[0] = "" // Views hold copies. Release the row now.
		c.rows = c.rows[1:]
		c.first++
	}
	c.first = max(c.first, first)
}

func (c *Cache) add(row string) {
	c.rows = append(c.rows, row)
	c.bytes += rowCost(row)
}

// rowCost includes the line break that a full frame writes after a history row.
func rowCost(row string) int { return len(row) + 2 }

func New(size protocol.Size) *State {
	s := &State{}
	s.reset(size)
	return s
}

// reset starts a blank emulator. The OnData handler holds s, so reset a State in place.
// Do not copy a State.
func (s *State) reset(size protocol.Size) {
	// The emulator allows the largest limit. limitHistory applies the limit of the width.
	s.term = xterm.New(xterm.WithCols(int(size.Cols)), xterm.WithRows(int(size.Rows)), xterm.WithScrollback(MaxScrollbackRows))
	// The display clients do not encode Kitty extended keyboard events. Do not advertise
	// that optional protocol to applications in this terminal.
	s.term.RegisterCsiHandler(xterm.FunctionIdentifier{Prefix: '?', Final: 'u'}, func(*xterm.Params) bool { return true })
	s.term.OnData(func(data string) { s.responses = append(s.responses, data...) })
	s.term.RegisterCsiHandler(xterm.FunctionIdentifier{Final: 'J'}, s.eraseRows)
	s.shown.current = false
	s.trackBuffer()
	s.limitHistory()
	// A new emulator after a panic has no rows. The row log keeps its rows.
	s.rows.lines, s.rows.next, s.rows.skip = s.term.NormalBuffer().Lines, 0, 0
}

// Size returns the current size of the terminal.
func (s *State) Size() protocol.Size {
	return protocol.Size{Rows: uint16(s.term.Rows()), Cols: uint16(s.term.Cols())}
}

func (s *State) trackBuffer() {
	lines := s.term.NormalBuffer().Lines
	if lines == s.lines {
		return
	}
	s.lines, s.trim, s.epoch = lines, 0, s.epoch+1
	lines.OnTrimEmitter.Event(func(n int) { s.trim += int64(n) })
}

// limitHistory applies the row limit of the current width to the normal buffer.
// xterm-go sets the length of a buffer only when it makes the buffer or resizes it. Its
// own limit is MaxScrollbackRows, so a resize reflows all rows before this trims them.
func (s *State) limitHistory() {
	rows := ScrollbackRows(s.term.Cols())
	lines := s.term.NormalBuffer().Lines
	if length := s.term.Rows() + rows; lines.MaxLength() != length {
		s.trimHistory(rows)
		lines.SetMaxLength(length)
	}
}

// trimHistory drops the oldest normal-buffer rows above this number of history rows. It
// adjusts the buffer as xterm-go Buffer.Resize does when it decreases the buffer length.
func (s *State) trimHistory(rows int) {
	b := s.term.NormalBuffer()
	if n := b.Lines.Length() - s.term.Rows() - rows; n > 0 {
		b.Lines.TrimStart(n)
		b.YBase = max(b.YBase-n, 0)
		b.YDisp = max(b.YDisp-n, 0)
		b.SavedState.Y = max(b.SavedState.Y-n, 0)
	}
}

// resize changes the size of the emulator and applies the row limit of the new width.
func (s *State) resize(cols, rows int) {
	narrower := cols < s.term.Cols()
	if cols > s.term.Cols() {
		// xterm-go widens all history rows before it joins wrapped rows. Drop the oldest
		// rows first, so that the resize allocates no more than widenCells.
		s.trimHistory(widenCells / cols)
	}
	resume := s.beforeReflow()
	s.term.Resize(cols, rows)
	resume()
	s.limitHistory()
	if narrower {
		// xterm-go makes the new rows of a reflow at the earlier width. When it makes a
		// row narrower, it keeps the array of the row. Release the extra cells of the
		// rows that stay, so that their memory follows the new width.
		lines := s.term.NormalBuffer().Lines
		for i := range lines.Length() {
			lines.Get(i).CleanupMemory()
		}
	}
	s.epoch++ // A resize can reflow history. Send a fresh view.
}

// Apply feeds one event to the emulator. Live output and the replay of a stored run both
// use it. An emulator panic must not stop the server and every session with it. Apply
// logs the panic and starts a blank emulator for this terminal. The archive keeps the
// original bytes, so the reset loses only the rendered screen and history.
func (s *State) Apply(event history.Event) (responses []byte, err error) {
	s.shown.current = false
	return s.apply(event)
}

// ApplyChange applies one event like Apply. It also tells whether the event changed what
// a view shows: a character, a color, or a style of a screen cell, or the rows in
// history. A cursor move, a title, an input mode, a bell, and a query are not changes.
// The comparison reads each cell of the screen, so use it only for the events whose
// change matters.
func (s *State) ApplyChange(event history.Event) (responses []byte, changed bool, err error) {
	if !s.shown.current {
		s.copyScreen(&s.shown)
	}
	responses, err = s.apply(event)
	return responses, s.compareScreen(), err
}

// Mark keeps a copy of what a view shows now. SameAsMark then tells whether later events
// changed it, also when they changed it and changed it back.
func (s *State) Mark() { s.copyScreen(&s.mark) }

// SameAsMark tells whether a view shows the same screen and the same rows in history as
// at the latest Mark call. It uses the comparison of ApplyChange. It is false without a
// Mark call.
func (s *State) SameAsMark() bool {
	c, t := &s.mark, s.term
	active := t.Buffer()
	first, end := s.historyRows()
	if !c.current || c.buffer != active || c.epoch != s.epoch || c.first != first || c.end != end || len(c.rows) != t.Rows() {
		return false
	}
	for y, saved := range c.rows {
		line := active.Lines.Get(active.YBase + y)
		if !c.sameCells(line, saved) && renderLine(line, t.Cols()) != renderLine(saved, t.Cols()) {
			return false
		}
	}
	return true
}

// historyRows returns the row numbers of the history of the normal buffer: its first row
// and the row after its last row. Row numbers count from the start of the buffer, as in
// Cache. New rows move the end. A history limit and an erase of the history move the
// first row.
func (s *State) historyRows() (first, end int64) {
	return s.trim, s.trim + int64(s.term.NormalBuffer().YBase)
}

// copyScreen copies the rows of the screen into c. It reuses the copies of earlier rows.
func (s *State) copyScreen(c *shown) {
	t := s.term
	active := t.Buffer()
	c.current, c.buffer, c.epoch = true, active, s.epoch
	c.first, c.end = s.historyRows()
	if c.a == nil {
		c.a, c.b, c.empty = xterm.NewCellData(), xterm.NewCellData(), &xterm.ExtendedAttrs{}
	}
	c.rows = slices.Grow(c.rows[:0], t.Rows())[:t.Rows()]
	for y := range c.rows {
		c.rows[y] = copyRow(c.rows[y], active.Lines.Get(active.YBase+y))
	}
}

// compareScreen tells whether the screen differs from shown. Then it updates shown.
func (s *State) compareScreen() bool {
	c, t := &s.shown, s.term
	active := t.Buffer()
	first, end := s.historyRows()
	if !c.current || c.buffer != active || c.epoch != s.epoch || c.first != first || c.end != end || len(c.rows) != t.Rows() {
		// A reset, another buffer, a reflow, or other history rows.
		s.copyScreen(c)
		return true
	}
	changed := false
	for y, saved := range c.rows {
		line := active.Lines.Get(active.YBase + y)
		if c.sameCells(line, saved) {
			continue
		}
		// Other cells can give the same row, for example a color in another SGR form, or
		// a protected cell. renderLine draws what a view shows.
		if renderLine(line, t.Cols()) != renderLine(saved, t.Cols()) {
			changed = true
		}
		c.rows[y] = copyRow(saved, line)
	}
	return changed
}

// copyRow returns a copy of line. It reuses the memory of saved when it can.
func copyRow(saved, line *xterm.BufferLine) *xterm.BufferLine {
	switch {
	case line == nil:
		return nil
	case saved == nil:
		return line.Clone()
	}
	saved.CopyFrom(line)
	return saved
}

// sameCells tells whether two rows have the same cells: the same characters, colors,
// styles, and other attributes. It allocates nothing.
func (c *shown) sameCells(line, saved *xterm.BufferLine) bool {
	if line == nil || saved == nil {
		return line == saved
	}
	if line.Len != saved.Len {
		return false
	}
	a, b := c.a, c.b
	for x := range line.Len {
		a.Extended, b.Extended = c.empty, c.empty
		line.LoadCell(x, a)
		saved.LoadCell(x, b)
		if a.Content != b.Content || a.Fg != b.Fg || a.Bg != b.Bg || a.CombinedData != b.CombinedData {
			return false
		}
		// Equal Bg values have the same flag for extended attributes, such as the underline
		// style and color.
		if a.HasExtendedAttrs() != 0 && extended(a) != extended(b) {
			return false
		}
	}
	return true
}

func extended(cell *xterm.CellData) uint32 {
	if cell.Extended == nil {
		return 0
	}
	return cell.Extended.Ext()
}

func (s *State) apply(event history.Event) (responses []byte, err error) {
	s.responses = nil
	target := s.Size()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("session %s: terminal emulator panic at event %d (%s); the view starts again blank: %v\n%s", event.SessionID, event.Seq, event.Kind, r, debug.Stack())
			s.reset(target) // The new buffer starts a new epoch, so views get a full frame.
			responses, err = nil, nil
		}
	}()
	switch event.Kind {
	case "start", "resize":
		var size protocol.Size
		if err := json.Unmarshal(event.Data, &size); err != nil || !ValidSize(size) {
			return nil, fmt.Errorf("unsupported terminal size at event %d (2–512 columns, 1–256 rows)", event.Seq)
		}
		target = size // After a reset, keep the size that the PTY and the views now use.
		if int(size.Cols) != s.term.Cols() || int(size.Rows) != s.term.Rows() {
			s.resize(int(size.Cols), int(size.Rows))
		}
	case "output":
		s.term.Write(event.Data)
	}
	s.trackBuffer()
	s.collectRows()
	s.limitHistory()
	return s.responses, nil
}

// View contains derived display data. It excludes executable OSC sequences, terminal
// queries, clipboard operations, and native process state.
type View struct {
	Size    protocol.Size `json:"size"`
	History []string      `json:"history"`
	Lines   []string      `json:"lines"`
	Offset  int64         `json:"offset"`
	Epoch   int64         `json:"epoch"`
	CursorX int           `json:"cursorX"`
	CursorY int           `json:"cursorY"`
	Modes   string        `json:"modes"`
	// Reports describes the reports of a live view that shows this frame. A saved view
	// does not need it.
	Reports Reports `json:"-"`
}

func (s *State) View() *View {
	v := s.screen()
	v.History = slices.Clone(s.history.rows)
	return v
}

// screen updates the history cache and returns a view without history rows.
func (s *State) screen() *View {
	t := s.term
	s.syncHistory()
	v := &View{Size: protocol.Size{Cols: uint16(t.Cols()), Rows: uint16(t.Rows())}, Offset: s.history.first, Epoch: s.epoch,
		CursorX: min(t.CursorX(), t.Cols()-1), CursorY: t.CursorY(), Modes: inputModes(t),
		Reports: reports(t.DecPrivateModes(), t.Rows(), t.Cols())}
	active := t.Buffer()
	for y := 0; y < t.Rows(); y++ {
		v.Lines = append(v.Lines, renderLine(active.Lines.Get(active.YBase+y), t.Cols()))
	}
	return v
}

// row renders a normal-buffer row. The row number counts from the start of the buffer.
func (s *State) row(y int64, cols int) string {
	return renderLine(s.term.NormalBuffer().Lines.Get(int(y-s.trim)), cols)
}

// syncHistory keeps the newest history rows that fit in historyBudget. It renders only
// new rows. The first kept row moves only forward until a reset or reflow.
func (s *State) syncHistory() {
	c, cols := &s.history, s.term.Cols()
	end := s.trim + int64(s.term.NormalBuffer().YBase)
	if c.cols != cols || c.epoch != s.epoch || c.end() > end {
		c.reset(cols, s.epoch, s.trim)
	}
	c.dropTo(s.trim)
	// Render from the newest row back. Stop when the new rows alone fill the budget.
	var added []string
	bytes := 0
	for y := end - 1; y >= c.end(); y-- {
		row := s.row(y, cols)
		if bytes+rowCost(row) > historyBudget {
			break
		}
		added = append(added, row)
		bytes += rowCost(row)
	}
	if c.end()+int64(len(added)) < end {
		c.reset(cols, s.epoch, end-int64(len(added)))
	}
	slices.Reverse(added)
	for _, row := range added {
		c.add(row)
	}
	for c.bytes > historyBudget {
		c.dropTo(c.first + 1)
	}
}

// ViewFor crops a smaller viewer without resizing or reflowing the shared PTY.
// Keep the bottom of the screen visible and put clipped top rows in scrollback.
// A narrower viewer keeps its history rows in cache, so each frame renders only new
// rows. A nil cache renders all rows again.
func (s *State) ViewFor(size protocol.Size, cache *Cache) *View {
	v := s.screen()
	history := s.history.rows
	if size.Cols < v.Size.Cols {
		if cache == nil {
			cache = &Cache{}
		}
		cols, end := int(size.Cols), s.history.end()
		if cache.cols != cols || cache.epoch != s.epoch || cache.first > v.Offset || cache.end() > end {
			cache.reset(cols, s.epoch, v.Offset)
		}
		cache.dropTo(v.Offset)
		for y := cache.end(); y < end; y++ {
			cache.add(s.row(y, cols))
		}
		history = cache.rows
	}
	v.History = slices.Clone(history)
	if v.Size == size {
		return v
	}
	t := s.term
	active := t.Buffer()
	top := max(0, t.Rows()-int(size.Rows))
	v.Lines = nil
	for y := 0; y < max(t.Rows(), int(size.Rows)); y++ {
		line := "\x1b[0m\x1b[K"
		if y < t.Rows() {
			line = renderLine(active.Lines.Get(active.YBase+y), int(size.Cols))
		}
		if y < top {
			v.History = append(v.History, line)
		} else {
			v.Lines = append(v.Lines, line)
		}
	}
	if v.CursorX >= int(size.Cols) || v.CursorY < top {
		v.Modes += "\x1b[?25l"
	}
	v.CursorX = min(v.CursorX, int(size.Cols)-1)
	v.CursorY = max(0, v.CursorY-top)
	v.Reports.Top = top
	v.Size = size
	v.TrimHistory()
	return v
}

// TrimHistory keeps only the newest history rows within the row limit of the view width.
func (v *View) TrimHistory() {
	if excess := len(v.History) - ScrollbackRows(int(v.Size.Cols)); excess > 0 {
		v.Offset += int64(excess)
		v.History = v.History[excess:]
	}
}

func renderLine(line *xterm.BufferLine, cols int) string {
	if line == nil {
		return "\x1b[0m\x1b[K"
	}
	var out strings.Builder
	lastStyle := ""
	cell := xterm.NewCellData()
	previous := xterm.NewCellData()
	length := min(cols, line.GetNoBgTrimmedLength())
	for x := 0; x < length; x++ {
		line.LoadCell(x, cell)
		if cell.GetWidth() == 0 {
			continue
		}
		if x+cell.GetWidth() > cols {
			length = x
			break
		}
		// Other attributes can give the same style, for example a color in another SGR
		// form. Write a style only when it changes, so that equal cells give equal rows.
		if lastStyle == "" || !cell.AttributesEqual(previous) {
			if style := cellStyle(cell); style != lastStyle {
				lastStyle = style
				out.WriteString(style)
			}
		}
		chars := cell.GetChars()
		if chars == "" {
			chars = " "
		}
		// Untrusted text must not add a control sequence to a rendered row.
		out.WriteString(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, chars))
		cell, previous = previous, cell
	}
	out.WriteString("\x1b[0m")
	if length < cols {
		out.WriteString("\x1b[K")
	}
	return out.String()
}

func cellStyle(c *xterm.CellData) string {
	codes := []string{"0"}
	for _, flag := range []struct {
		value uint32
		code  string
	}{
		{c.IsBold(), "1"}, {c.IsDim(), "2"}, {c.IsItalic(), "3"}, {c.IsBlink(), "5"},
		{c.IsInverse(), "7"}, {c.IsInvisible(), "8"}, {c.IsStrikethrough(), "9"}, {c.IsOverline(), "53"},
	} {
		if flag.value != 0 {
			codes = append(codes, flag.code)
		}
	}
	if c.IsUnderline() != 0 {
		codes = append(codes, fmt.Sprintf("4:%d", c.GetUnderlineStyle()))
	}
	color := func(prefix string, value int, rgb, palette bool) {
		if rgb {
			codes = append(codes, fmt.Sprintf("%s;2;%d;%d;%d", prefix, (value>>16)&255, (value>>8)&255, value&255))
		} else if palette {
			codes = append(codes, fmt.Sprintf("%s;5;%d", prefix, value))
		}
	}
	color("38", c.GetFgColor(), c.IsFgRGB(), c.IsFgPalette())
	color("48", c.GetBgColor(), c.IsBgRGB(), c.IsBgPalette())
	if c.IsUnderline() != 0 {
		color("58", c.GetUnderlineColor(), c.IsUnderlineColorRGB(), c.IsUnderlineColorPalette())
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

// inputModes returns the sequences that give a view the input modes of the application.
// The modes that are off come first. xterm.js turns mouse tracking off for the reset of
// each tracking mode, and it selects the default encoding for the reset of each mouse
// encoding. A reset after the mode that is on would thus turn that mode off.
func inputModes(t *xterm.Terminal) string {
	m := t.DecPrivateModes()
	var off, on strings.Builder
	for _, mode := range []struct {
		code int
		on   bool
	}{
		{1, m.ApplicationCursorKeys}, {66, m.ApplicationKeypad}, {2004, m.BracketedPasteMode}, {1004, m.SendFocus},
		{9, m.MouseTrackingMode == "X10"}, {1000, m.MouseTrackingMode == "VT200"},
		{1002, m.MouseTrackingMode == "DRAG"}, {1003, m.MouseTrackingMode == "ANY"},
		{1006, m.MouseEncoding == "SGR"}, {1016, m.MouseEncoding == "SGR_PIXELS"}, {25, !t.IsCursorHidden()},
	} {
		if mode.on {
			fmt.Fprintf(&on, "\x1b[?%dh", mode.code)
		} else {
			fmt.Fprintf(&off, "\x1b[?%dl", mode.code)
		}
	}
	return off.String() + on.String()
}

// PlainText returns the history rows and screen lines without styles or escape
// sequences, one row on each line. It is derived text for readers such as a new agent.
// It removes trailing spaces and empty rows at the start and end.
func (v *View) PlainText() string {
	var rows []string
	for _, row := range slices.Concat(v.History, v.Lines) {
		var parser history.Text
		rows = append(rows, strings.TrimRight(parser.Push([]byte(row)), " "))
	}
	for len(rows) > 0 && rows[0] == "" {
		rows = rows[1:]
	}
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	if len(rows) == 0 {
		return ""
	}
	return strings.Join(rows, "\n") + "\n"
}

// Render compares the current view with the last acknowledged view. It generates
// history scrolling from rendered rows. It does not copy PTY bytes. A reset or reflow
// replaces the baseline.
func (v *View) Render(previous *View) (data []byte, full bool) {
	full = previous == nil || previous.Size != v.Size || previous.Epoch != v.Epoch
	var added []string
	if !full {
		oldEnd := previous.Offset + int64(len(previous.History))
		end := v.Offset + int64(len(v.History))
		if v.Offset < previous.Offset || v.Offset > oldEnd || end < oldEnd || (end == oldEnd && v.Offset != previous.Offset) {
			full = true
		} else {
			overlap := int(oldEnd - v.Offset)
			if !slices.Equal(previous.History[int(v.Offset-previous.Offset):], v.History[:overlap]) {
				full = true
			} else {
				added = v.History[overlap:]
			}
		}
	}
	var out strings.Builder
	// The client only displays frames. It uses no source scroll regions, origin mode, or
	// autowrap. Explicit cell positions work for normal and alternate screens.
	const prefix = "\x1b[?7l\x1b[?6l\x1b[4l\x1b[r\x1b[0m"
	out.WriteString(prefix)
	if !full {
		for _, line := range added {
			out.WriteString("\x1b[H")
			out.WriteString(line)
			fmt.Fprintf(&out, "\x1b[%d;1H\r\n", v.Size.Rows)
		}
		for y, line := range v.Lines {
			if len(added) > 0 || line != previous.Lines[y] {
				fmt.Fprintf(&out, "\x1b[%d;1H", y+1)
				out.WriteString(line)
			}
		}
		// A frame must fit in one protocol message. Send a full frame that fits instead.
		if out.Len() > frameLimit {
			full = true
			out.Reset()
			out.WriteString(prefix)
		}
	}
	if full {
		out.WriteString("\x1b[2J\x1b[3J\x1b[H")
		for _, line := range v.History[v.fullFrameStart():] {
			out.WriteString(line)
			out.WriteString("\r\n")
		}
		// Populate all screen rows to place every history row above the viewport.
		for i, line := range v.Lines {
			if i > 0 {
				out.WriteString("\r\n")
			}
			out.WriteString(line)
		}
	}
	// The view reset its modes for a full frame. After another frame, it has the modes
	// of the previous frame.
	if full {
		out.WriteString(v.Modes)
	} else {
		out.WriteString(modeChanges(previous.Modes, v.Modes))
	}
	fmt.Fprintf(&out, "\x1b[%d;%dH", v.CursorY+1, v.CursorX+1)
	return []byte(out.String()), full
}

// modeChanges returns the sequences of next for the modes that differ from previous. A
// frame must not write a mode that did not change. xterm.js stops the reports of a mouse
// gesture when it parses the reset of a mouse tracking mode, also when the next sequence
// sets the mode again. The modes that turn off come first, because that reset turns all
// mouse tracking off.
func modeChanges(previous, next string) string {
	before, _ := modeValues(previous)
	after, codes := modeValues(next)
	var off, on strings.Builder
	for _, code := range codes {
		if value, known := before[code]; known && value == after[code] {
			continue
		}
		if after[code] {
			fmt.Fprintf(&on, "\x1b[?%dh", code)
		} else {
			fmt.Fprintf(&off, "\x1b[?%dl", code)
		}
	}
	return off.String() + on.String()
}

// modeValues reads the private mode sequences of a view. It returns the last value of
// each mode and the mode codes in their first order.
func modeValues(modes string) (values map[int]bool, codes []int) {
	values = map[int]bool{}
	for _, sequence := range strings.Split(modes, "\x1b[?") {
		if len(sequence) < 2 {
			continue
		}
		code, err := strconv.Atoi(sequence[:len(sequence)-1])
		if err != nil {
			continue
		}
		if _, known := values[code]; !known {
			codes = append(codes, code)
		}
		values[code] = sequence[len(sequence)-1] == 'h'
	}
	return values, codes
}

// fullFrameStart returns the first history row that a full frame sends. A full frame
// always contains the screen. It omits the oldest history rows that exceed frameLimit.
func (v *View) fullFrameStart() int {
	room := frameLimit - len(v.Modes) - 64
	for _, line := range v.Lines {
		room -= rowCost(line)
	}
	first := len(v.History)
	for first > 0 && room >= rowCost(v.History[first-1]) {
		first--
		room -= rowCost(v.History[first])
	}
	return first
}
