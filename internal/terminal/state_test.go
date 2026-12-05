package terminal

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"
	"weak"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	xterm "github.com/eugenioenko/xterm-go"
)

func TestRenderTracksScreenAcrossRedrawResizeAndScroll(t *testing.T) {
	state := New(protocol.Size{Cols: 28, Rows: 8})
	display := xterm.New(xterm.WithCols(28), xterm.WithRows(8), xterm.WithScrollback(MaxScrollbackRows))
	var previous *View
	apply := func(kind history.EventKind, data []byte) {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: kind, Data: data}); err != nil {
			t.Fatal(err)
		}
		next := state.View()
		bytes, full := next.Render(previous)
		if full {
			display.Reset()
			display.Resize(int(next.Size.Cols), int(next.Size.Rows))
		}
		display.Write(bytes)
		if got, want := visibleText(display.String()), visibleText(state.term.String()); got != want {
			t.Fatalf("%s %q\ngot:\n%s\nwant:\n%s\nframe:%q", kind, data, got, want, bytes)
		}
		if display.CursorX() != next.CursorX || display.CursorY() != next.CursorY {
			t.Fatalf("cursor: %d,%d want %d,%d", display.CursorX(), display.CursorY(), next.CursorX, next.CursorY)
		}
		for y, line := range next.History {
			got := renderLine(display.NormalBuffer().Lines.Get(display.NormalBuffer().YBase-len(next.History)+y), display.Cols())
			if got != line {
				t.Fatalf("history row %d: %q != %q", y, got, line)
			}
		}
		previous = next
	}
	chunks := []string{"shell> agent\r\n", "\x1b[?1049h\x1b[2J\x1b[H", "Agent conversation\r\n\x1b[32mhello, world\x1b[0m\r\n", "Working 10%\rWorking 100%\x1b[K", "\x1b[2;1H\x1b[2K", "\x1b[1;3", "4mAnswer: ", "\xe4\xbd", "\xa0\xe5\xa5\xbd", "\x1b[0m\r\nA long response wraps cleanly across the terminal width.\r\n", "\x1b[41m\x1b[2K\x1b[0m", "\x1b[?1049l", "\r\nshell> \x1b[?2004h"}
	for _, chunk := range chunks {
		apply("output", []byte(chunk))
	}
	for _, cols := range []int{40, 12, 80} {
		apply("resize", []byte(fmt.Sprintf(`{"cols":%d,"rows":10}`, cols)))
		apply("output", []byte(strings.Repeat("X", cols)))
	}
	// Scroll far past the retained history, including skipped render opportunities.
	for i := 0; i < 8; i++ {
		apply("output", []byte(strings.Repeat(fmt.Sprintf("line %d: café 你好\r\n", i), MaxScrollbackRows/7)))
	}
	apply("output", []byte("\x1b[3J\x1b[2J\x1b[Hclear\r\n"))
	apply("output", []byte("\x1bcreset\r\n"))
}

func TestQueriesStayOnServerAndFramesContainOnlyPresentation(t *testing.T) {
	state := New(protocol.Size{Cols: 80, Rows: 24})
	responses, err := state.Apply(history.Event{Kind: "output", Data: []byte("hi\x1b[?u\x1b[6n\x1b[5n\x1b]52;c;c2VjcmV0\x07\x1b]0;title\x07")})
	if err != nil || !strings.Contains(string(responses), "\x1b[1;3R") {
		t.Fatalf("query reply: %q %v", responses, err)
	}
	if strings.Contains(string(responses), "u") {
		t.Fatal("advertised unsupported keyboard protocol")
	}
	data, _ := state.View().Render(nil)
	if strings.Contains(string(data), "]52") || strings.Contains(string(data), "title") || strings.Contains(string(data), "[6n") {
		t.Fatalf("unsafe frame: %q", data)
	}
}

func TestSizeLimits(t *testing.T) {
	state := New(protocol.Size{Cols: 80, Rows: 24})
	for _, size := range []protocol.Size{{}, {Cols: 65535, Rows: 24}, {Cols: 80, Rows: 65535}, {Cols: 1, Rows: 1}} {
		data, _ := json.Marshal(size)
		if _, err := state.Apply(history.Event{Kind: "resize", Data: data}); err == nil {
			t.Fatal("accepted size", size)
		}
	}
}

// A row with only a background color has its cells as styled spaces. The browser then
// counts it as a row with text. Keep this row the same as the background row in
// web/ended-fit.test.mjs.
func TestBackgroundRowRendersAsSpaces(t *testing.T) {
	state := New(protocol.Size{Cols: 20, Rows: 3})
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte("a\r\n\x1b[45m\x1b[K\x1b[0m\r\n")}); err != nil {
		t.Fatal(err)
	}
	want := "\x1b[0;48;5;5m" + strings.Repeat(" ", 20) + "\x1b[0m"
	if got := state.View().Lines[1]; got != want {
		t.Fatalf("background row %q, want %q", got, want)
	}
	if got := state.View().Lines[2]; got != "\x1b[0m\x1b[K" {
		t.Fatalf("blank row %q", got)
	}
}

// Keep these values the same as the scrollbackRows test in web/terminal-size.test.mjs.
func TestScrollbackRowsByWidth(t *testing.T) {
	for cols, want := range map[int]int{2: 50000, 20: 50000, 30: 33333, 40: 25000, 80: 12500, 100: 10000, 120: 10000, 512: 10000} {
		if got := ScrollbackRows(cols); got != want {
			t.Errorf("%d columns: %d rows, want %d", cols, got, want)
		}
	}
}

// The row limit follows the width. A narrower terminal keeps its wrapped history, and a
// wider terminal drops only the rows above its smaller limit.
func TestHistoryLimitFollowsWidth(t *testing.T) {
	state := New(protocol.Size{Cols: 80, Rows: 10})
	apply := func(kind history.EventKind, data string) {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: kind, Data: []byte(data)}); err != nil {
			t.Fatal(err)
		}
	}
	lines := func(from, to int) string {
		var out strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&out, "L%05d %s\r\n", i, strings.Repeat("x", 53)) // 60 columns
		}
		return out.String()
	}
	limit := func(step string, cols int) *View {
		t.Helper()
		view := state.View()
		if got, want := state.term.NormalBuffer().Lines.MaxLength(), 10+ScrollbackRows(cols); got != want {
			t.Fatalf("%s: emulator keeps %d rows, want %d", step, got, want)
		}
		if len(view.History) > ScrollbackRows(cols) {
			t.Fatalf("%s: %d history rows, limit %d", step, len(view.History), ScrollbackRows(cols))
		}
		return view
	}
	// 6,000 lines wrap into 12,000 rows at 40 columns. A limit of 10,000 rows drops the
	// oldest lines. The limit of 25,000 rows keeps them.
	apply("output", lines(0, 6000))
	limit("80 columns", 80)
	apply("resize", `{"cols":40,"rows":10}`)
	if view := limit("narrower", 40); !strings.HasPrefix(view.PlainText(), "L00000 ") {
		t.Fatalf("narrower terminal dropped wrapped history: %.40q", view.PlainText())
	}
	apply("output", lines(6000, 20000))
	if view := limit("full at 40 columns", 40); len(view.History) != ScrollbackRows(40) {
		t.Fatalf("full history has %d rows, want %d", len(view.History), ScrollbackRows(40))
	}
	// A wider view keeps the newest rows of its own limit.
	wide := state.ViewFor(protocol.Size{Cols: 120, Rows: 10}, nil)
	if all := state.View(); len(wide.History) != ScrollbackRows(120) || wide.History[len(wide.History)-1] != all.History[len(all.History)-1] {
		t.Fatalf("wider view has %d history rows, want the newest %d", len(wide.History), ScrollbackRows(120))
	}
	apply("resize", `{"cols":80,"rows":10}`)
	if view := limit("wider", 80); !strings.Contains(view.PlainText(), "L19990 ") {
		t.Fatal("wider terminal lost the newest output")
	}
	// A terminal reset makes a new buffer. The limit applies to it too.
	apply("output", "\x1bcreset\r\n")
	limit("reset", 80)
}

// xterm-go widens all rows before it joins wrapped rows. A resize from the narrowest to
// the widest terminal must not allocate cells for all 50,000 narrow rows.
func TestWiderResizeLimitsAllocation(t *testing.T) {
	state := New(protocol.Size{Cols: 20, Rows: 10})
	var out strings.Builder
	for i := range MaxScrollbackRows + 100 {
		fmt.Fprintf(&out, "L%05d\r\n", i)
	}
	state.Apply(history.Event{Kind: "output", Data: []byte(out.String())})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	state.Apply(history.Event{Kind: "resize", Data: []byte(`{"cols":512,"rows":10}`)})
	runtime.ReadMemStats(&after)
	// 12 bytes for each cell. Without the limit, the resize allocates about 300 MB.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 2*widenCells*12 {
		t.Fatalf("resize allocated %d MB", allocated>>20)
	}
	if view := state.View(); len(view.History) != ScrollbackRows(512) || !strings.Contains(view.PlainText(), fmt.Sprintf("L%05d", MaxScrollbackRows+99)) {
		t.Fatalf("wider terminal has %d history rows", len(view.History))
	}
}

// xterm-go makes the rows of a narrower reflow at the earlier width, and it keeps their
// arrays. After a narrower resize, the rows must use memory for the new width only.
func TestNarrowerResizeReleasesRowStorage(t *testing.T) {
	var out strings.Builder
	for i := range 6300 {
		fmt.Fprintf(&out, "L%05d %s\r\n", i, strings.Repeat("x", 193)) // 200 columns
	}
	input := []byte(out.String())
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	state := New(protocol.Size{Cols: 256, Rows: 10})
	state.Apply(history.Event{Kind: "output", Data: input})
	state.Apply(history.Event{Kind: "resize", Data: []byte(`{"cols":40,"rows":10}`)})
	runtime.GC()
	runtime.ReadMemStats(&after)
	lines := state.term.NormalBuffer().Lines
	if got := lines.Length() - 10; got != ScrollbackRows(40) {
		t.Fatalf("narrower terminal has %d history rows, want %d", got, ScrollbackRows(40))
	}
	excess := 0
	for i := range lines.Length() {
		// At its own width, Resize only reports if CleanupMemory would free memory.
		if line := lines.Get(i); line.Resize(line.Len, nil) {
			excess++
		}
	}
	if excess > 0 {
		t.Fatalf("%d of %d rows keep memory for 256 columns", excess, lines.Length())
	}
	// 12 bytes for each cell. Without the release, the rows keep about 77 MB.
	if retained := after.HeapAlloc - min(before.HeapAlloc, after.HeapAlloc); retained > 3*uint64(ScrollbackRows(40))*40*12 {
		t.Fatalf("narrower terminal keeps %d MB", retained>>20)
	}
	runtime.KeepAlive(state)
}

func visibleText(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// The real browser xterm.js engine also checks these synthetic frames. Go regenerates
// them. JavaScript compares their display with original PTY events, including split
// sequences and the alternate buffer.
func TestBrowserFrames(t *testing.T) {
	type step struct {
		Input string           `json:"input,omitempty"`
		Size  *protocol.Size   `json:"size,omitempty"`
		Frame protocol.Message `json:"frame"`
	}
	steps := []step{
		{Input: "shell> agent\r\n"},
		{Input: "\x1b[?1049h\x1b[H\x1b[2JAgent conversation\r\n"},
		{Input: "\x1b[32mHello world\x1b[0m\r\nWorking 10%\rWorking 100%\x1b[K"},
		{Input: "\x1b[2;1H\x1b[2K\x1b[1;3"},
		{Input: "4mAnswer: café 你好\x1b[0m"},
		{Input: "\x1b[4;1H\x1b[48;2;30;40;50m\x1b[2K\x1b[0m"},
		{Size: &protocol.Size{Cols: 40, Rows: 10}},
		{Input: "\x1b[6;1HFollow-up: typo corrected\x1b[K\r\n\x1b[?2004h"},
		{Input: "\x1b[?1049l"},
		{Input: strings.Repeat("readable scrollback\r\n", 30)},
		{Input: "shell> \x1b[?2004h\x1b[?1h\x1b[?1006h\x1b[?1000h\x1b[?25l"},
		{Size: &protocol.Size{Cols: 20, Rows: 6}},
		{Input: "\x1b[3J\x1b[2J\x1b[Hfinal screen\r\n"},
		// Each mouse tracking mode and each mouse encoding.
		{Input: "\x1b[?1002h"},
		{Input: "\x1b[?1003h\x1b[?1016h"},
		{Input: "\x1b[?1003l\x1b[?1016l\x1b[?9h\x1b[?1004h"},
		{Input: "\x1b[?9l\x1b[?1004l\x1b[?66h"},
	}
	state := New(protocol.Size{Cols: 28, Rows: 8})
	var previous *View
	for i := range steps {
		event := history.Event{Kind: "output", Data: []byte(steps[i].Input)}
		if steps[i].Size != nil {
			event.Kind = "resize"
			event.Data, _ = json.Marshal(steps[i].Size)
		}
		if _, err := state.Apply(event); err != nil {
			t.Fatal(err)
		}
		next := state.View()
		data, full := next.Render(previous)
		steps[i].Frame = protocol.Message{Type: "frame", Data: data, Size: next.Size, Revision: int64(i + 1), Full: full}
		previous = next
	}
	data, err := json.MarshalIndent(steps, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := "../../web/testdata/server-frames.json"
	if os.Getenv("BBFLOW_UPDATE_FIXTURES") == "1" {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, saved) {
		t.Fatal("browser frame fixture is stale; run BBFLOW_UPDATE_FIXTURES=1 go test ./internal/terminal -run TestBrowserFrames")
	}
}

// A view keeps its modes between frames. A frame after the first one writes only the
// modes that changed, because xterm.js stops the reports of a mouse gesture when it
// parses the reset of a mouse tracking mode.
func TestFramesWriteOnlyChangedModes(t *testing.T) {
	state := New(protocol.Size{Cols: 20, Rows: 4})
	display := xterm.New(xterm.WithCols(20), xterm.WithRows(4))
	var previous *View
	// frame applies output and returns the mode sequences of the next frame.
	frame := func(output string) []string {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(output)}); err != nil {
			t.Fatal(err)
		}
		next := state.View()
		data, _ := next.Render(previous)
		previous = next
		display.Write(data)
		var modes []string
		for _, sequence := range strings.Split(string(data), "\x1b[")[1:] {
			// The frame also sets autowrap and origin mode for its own drawing.
			if strings.HasPrefix(sequence, "?") && !strings.HasPrefix(sequence, "?7l") && !strings.HasPrefix(sequence, "?6l") {
				modes = append(modes, sequence[:strings.IndexAny(sequence, "hl")+1])
			}
		}
		return modes
	}
	tracking := func(want string) {
		t.Helper()
		if got := display.DecPrivateModes().MouseTrackingMode; got != want {
			t.Fatalf("the view has mouse tracking mode %s, want %s", got, want)
		}
	}
	if modes := frame("\x1b[?1003h\x1b[?1004h"); !slices.Contains(modes, "?1003h") || !slices.Contains(modes, "?1004h") || len(modes) != 11 {
		t.Fatalf("a full frame sets each mode: %q", modes)
	}
	tracking("ANY")
	if modes := frame("redraw"); len(modes) != 0 {
		t.Fatalf("a redraw wrote modes: %q", modes)
	}
	if modes := frame("\x1b[?25l"); !slices.Equal(modes, []string{"?25l"}) {
		t.Fatalf("a hidden cursor wrote %q", modes)
	}
	if modes := frame("\x1b[?25h\x1b[?2004h"); !slices.Equal(modes, []string{"?2004h", "?25h"}) {
		t.Fatalf("two changed modes wrote %q", modes)
	}
	// The mode that turns off comes first. Its reset turns all mouse tracking off.
	if modes := frame("\x1b[?1000h"); !slices.Equal(modes, []string{"?1003l", "?1000h"}) {
		t.Fatalf("another tracking mode wrote %q", modes)
	}
	tracking("VT200")
	if modes := frame("\x1b[?1003h"); !slices.Equal(modes, []string{"?1000l", "?1003h"}) {
		t.Fatalf("another tracking mode wrote %q", modes)
	}
	tracking("ANY")

	// A view that crops the cursor hides it with a second sequence for the same mode.
	wide := New(protocol.Size{Cols: 20, Rows: 4})
	if _, err := wide.Apply(history.Event{Kind: "output", Data: []byte("0123456789abcdef")}); err != nil {
		t.Fatal(err)
	}
	cropped := wide.ViewFor(protocol.Size{Cols: 10, Rows: 4}, nil)
	if _, err := wide.Apply(history.Event{Kind: "output", Data: []byte("\r")}); err != nil {
		t.Fatal(err)
	}
	if data, _ := wide.ViewFor(protocol.Size{Cols: 10, Rows: 4}, nil).Render(cropped); !strings.Contains(string(data), "\x1b[?25h") {
		t.Fatalf("the frame does not show the cursor again: %q", data)
	}
}

// A view must end each frame with the mouse tracking mode and the mouse encoding of the
// application. The reset of one tracking mode turns all tracking off, and the reset of
// one encoding selects the default encoding. A view that joins gets a full frame, and a
// view that shows the terminal gets a frame with the changed modes. Both views must have
// the same modes.
func TestFramesKeepTheMouseModesOfTheApplication(t *testing.T) {
	for _, modes := range []string{
		"\x1b[?9h", "\x1b[?1000h", "\x1b[?1002h", "\x1b[?1003h",
		"\x1b[?1000h\x1b[?1006h", "\x1b[?1002h\x1b[?1016h", "\x1b[?1000h\x1b[?1002h\x1b[?1006h",
		"\x1b[?1003h\x1b[?1006h\x1b[?1003l\x1b[?1006l", "\x1b[?1004h\x1b[?2004h\x1b[?1h\x1b[?66h",
	} {
		// The application starts with other modes, so that each mode set is a change.
		state := New(protocol.Size{Cols: 20, Rows: 4})
		apply := func(output string) *View {
			t.Helper()
			if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(output)}); err != nil {
				t.Fatal(err)
			}
			return state.View()
		}
		before := apply("\x1b[?1003h\x1b[?1016h")
		after := apply("\x1b[?1003l\x1b[?1016l" + modes)
		joined := xterm.New(xterm.WithCols(20), xterm.WithRows(4))
		shown := xterm.New(xterm.WithCols(20), xterm.WithRows(4))
		baseline, _ := before.Render(nil)
		shown.Write(baseline)
		change, full := after.Render(before)
		if full {
			t.Fatalf("%q: a mode change gives a full frame", modes)
		}
		shown.Write(change)
		// A view parses each frame after the last one. A second frame must not change the modes.
		for range 2 {
			data, _ := after.Render(nil)
			joined.Write(data)
		}
		redraw, _ := apply("redraw").Render(after)
		shown.Write(redraw)
		want := state.term.DecPrivateModes()
		// A new emulator has no value for a mode that no sequence set.
		tracking := func(mode string) string { return cmp.Or(mode, "NONE") }
		encoding := func(mode string) string { return cmp.Or(mode, "DEFAULT") }
		for name, display := range map[string]*xterm.Terminal{"the view that joined": joined, "the view that got the change": shown} {
			got := display.DecPrivateModes()
			if tracking(got.MouseTrackingMode) != tracking(want.MouseTrackingMode) || encoding(got.MouseEncoding) != encoding(want.MouseEncoding) ||
				got.SendFocus != want.SendFocus || got.BracketedPasteMode != want.BracketedPasteMode ||
				got.ApplicationCursorKeys != want.ApplicationCursorKeys || got.ApplicationKeypad != want.ApplicationKeypad {
				t.Errorf("%q: %s has %+v, the application has %+v", modes, name, got, want)
			}
		}
	}
}

func TestViewerProjectionDoesNotResizeSharedTerminal(t *testing.T) {
	state := New(protocol.Size{Cols: 8, Rows: 5})
	state.Apply(history.Event{Kind: "output", Data: []byte("one\r\ntwo\r\nabcdef\r\nx你好\r\nlast")})
	original := state.term.String()
	display := xterm.New(xterm.WithCols(4), xterm.WithRows(3), xterm.WithScrollback(MaxScrollbackRows))
	view := state.ViewFor(protocol.Size{Cols: 4, Rows: 3}, nil)
	data, _ := view.Render(nil)
	display.Write(data)
	if got := visibleText(display.String()); got != "abcd\nx你\nlast" {
		t.Fatalf("cropped display: %q", got)
	}
	if len(view.History) != 2 || !strings.Contains(view.History[0], "one") || !strings.Contains(view.History[1], "two") {
		t.Fatalf("clipped top rows: %q", view.History)
	}
	if state.term.String() != original || state.term.Cols() != 8 || state.term.Rows() != 5 {
		t.Fatal("viewer changed the shared terminal")
	}
	state.Apply(history.Event{Kind: "output", Data: []byte("\rnew\x1b[K")})
	next := state.ViewFor(view.Size, nil)
	data, _ = next.Render(view)
	display.Write(data)
	if got := visibleText(display.String()); got != "abcd\nx你\nnew" {
		t.Fatalf("viewer delta: %q", got)
	}
	large := state.ViewFor(protocol.Size{Cols: 12, Rows: 8}, nil)
	if len(large.Lines) != 8 || !strings.Contains(large.Lines[2], "abcdef") || !strings.Contains(large.Lines[4], "new") {
		t.Fatalf("larger viewer: %+v", large)
	}
}

// frameMessage returns the protocol message size of a frame.
func frameMessage(t *testing.T, view *View, data []byte, full bool) int {
	t.Helper()
	message, err := json.Marshal(protocol.Message{Type: "frame", Data: data, Size: view.Size, Revision: 1, Full: full})
	if err != nil {
		t.Fatal(err)
	}
	return len(message)
}

func TestHistoryBudgetKeepsNewestRows(t *testing.T) {
	state := New(protocol.Size{Cols: 160, Rows: 10})
	// Each row has about 3 KiB of styles. The budget keeps fewer rows than the row limit.
	write := func(from, to int) {
		var out strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&out, "row %06d ", i)
			for x := 0; x < 140; x++ {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm%c", i%256, x, (i+x)%256, 'a'+x%26)
			}
			out.WriteString("\x1b[0m\r\n")
		}
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(out.String())}); err != nil {
			t.Fatal(err)
		}
	}
	write(0, 4000)
	view := state.View()
	bytes := 0
	for _, row := range view.History {
		bytes += rowCost(row)
	}
	if bytes > historyBudget || bytes < historyBudget-8<<10 || len(view.History) >= 3990 {
		t.Fatalf("history kept %d rows and %d bytes", len(view.History), bytes)
	}
	if last := view.History[len(view.History)-1]; !strings.Contains(last, "row 003990") {
		t.Fatalf("newest history row: %.40q", last)
	}
	if view.Offset+int64(len(view.History)) != state.trim+int64(state.term.NormalBuffer().YBase) {
		t.Fatal("history does not end at the screen")
	}
	if data, full := view.Render(nil); frameMessage(t, view, data, full) > 16<<20 {
		t.Fatal("full frame exceeds the message limit")
	}
	// New rows push old rows out of the budget. This is not a history clear.
	write(4000, 4001)
	next := state.View()
	if data, full := next.Render(view); full || next.Offset <= view.Offset || !strings.Contains(string(data), "row 003991") {
		t.Fatalf("incremental frame: full=%v offset %d -> %d", full, view.Offset, next.Offset)
	}
	// A burst larger than the budget replaces the baseline with a frame that fits.
	write(4001, 7000)
	burst := state.View()
	data, full := burst.Render(next)
	if !full || frameMessage(t, burst, data, full) > 16<<20 || !strings.Contains(string(data), "row 006990") {
		t.Fatalf("burst frame: full=%v", full)
	}
}

func TestFramesFitTheMessageLimit(t *testing.T) {
	// Large styled screen rows leave room for only some history rows.
	view := &View{Size: protocol.Size{Cols: 512, Rows: 256}}
	for y := 0; y < 256; y++ {
		view.Lines = append(view.Lines, fmt.Sprintf("screen %d ", y)+strings.Repeat("\x1b[1my", 7000))
	}
	for i := 0; i < 400; i++ {
		view.History = append(view.History, fmt.Sprintf("row %d ", i)+strings.Repeat("\x1b[1mx", 4000))
	}
	data, full := view.Render(nil)
	text := string(data)
	if !full || len(data) > frameLimit || frameMessage(t, view, data, full) > 16<<20 {
		t.Fatalf("full frame has %d bytes", len(data))
	}
	if !strings.Contains(text, "row 399 ") || strings.Contains(text, "row 0 ") || !strings.Contains(text, "screen 255 ") {
		t.Fatal("full frame must keep the screen and the newest history rows")
	}
	// Too many added rows for one message produce a full frame that fits.
	previous := &View{Size: view.Size, Lines: view.Lines, History: view.History[:1]}
	data, full = view.Render(previous)
	if !full || len(data) > frameLimit || !strings.Contains(string(data), "row 399 ") {
		t.Fatalf("large update: full=%v, %d bytes", full, len(data))
	}
}

func TestNarrowViewCacheMatchesFreshRender(t *testing.T) {
	state := New(protocol.Size{Cols: 40, Rows: 6})
	size := protocol.Size{Cols: 16, Rows: 4}
	var cache Cache
	check := func(step string) *View {
		t.Helper()
		cached := state.ViewFor(size, &cache)
		if fresh := state.ViewFor(size, nil); !reflect.DeepEqual(cached, fresh) {
			t.Fatalf("%s: cached view differs from a fresh view", step)
		}
		return cached
	}
	apply := func(kind history.EventKind, data string) {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: kind, Data: []byte(data)}); err != nil {
			t.Fatal(err)
		}
	}
	apply("output", strings.Repeat("a long line that the narrow view crops\r\n", 50))
	first := check("initial rows")
	// Without new output, the next frame reuses the rendered rows.
	if again := check("no output"); unsafe.StringData(again.History[0]) != unsafe.StringData(first.History[0]) {
		t.Fatal("narrow view rendered cached rows again")
	}
	apply("output", "one more row\r\n")
	check("one new row")
	apply("resize", `{"cols":30,"rows":6}`)
	check("resize")
	apply("output", strings.Repeat("scroll past the limit\r\n", ScrollbackRows(30)+50))
	check("trimmed rows")
	apply("output", "\x1b[3J\x1b[2J\x1b[Hcleared\r\n")
	if view := check("history clear"); len(view.History) != 2 {
		t.Fatalf("history after clear: %q", view.History)
	}
}

func TestViewHistorySharingPreservesOlderSnapshots(t *testing.T) {
	state := New(protocol.Size{Cols: 40, Rows: 4})
	write := func(from, to int) {
		t.Helper()
		var out strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&out, "line %05d\r\n", i)
		}
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(out.String())}); err != nil {
			t.Fatal(err)
		}
	}

	write(0, 20)
	first := state.View()
	if cap(first.History) != len(first.History) {
		t.Fatalf("shared history cap=%d, want len=%d", cap(first.History), len(first.History))
	}
	if first.histGen == 0 {
		t.Fatal("View from State has zero histGen")
	}
	savedCopy := slices.Clone(first.History)

	// Appending to a snapshot must not overwrite State.history.
	extended := append(first.History, "injected")
	if len(extended) != len(savedCopy)+1 {
		t.Fatalf("extended length=%d", len(extended))
	}

	// Scroll past the history limit to exercise Cache.dropTo and prefix compaction.
	limit := ScrollbackRows(40)
	write(20, limit+600)
	afterDrop := state.View()
	if !slices.Equal(first.History, savedCopy) {
		t.Fatal("earlier View.History changed after Cache.dropTo")
	}
	if afterDrop.histGen != first.histGen {
		t.Fatalf("histGen changed across normal scrolling: %d -> %d", first.histGen, afterDrop.histGen)
	}

	// One more line updates incrementally with the shared histGen.
	write(limit+600, limit+601)
	next := state.View()
	if data, full := next.Render(afterDrop); full || !strings.Contains(string(data), fmt.Sprintf("line %05d", limit+597)) {
		t.Fatalf("rolling incremental frame: full=%v", full)
	}

	// Clearing history empties the cache and forces a full frame.
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte("\x1b[3J\x1b[2J\x1b[Hfresh\r\n")}); err != nil {
		t.Fatal(err)
	}
	cleared := state.View()
	if _, full := cleared.Render(next); !full {
		t.Fatal("history clear must produce a full frame")
	}

	// Resizing starts a new cache generation and forces a full frame.
	if _, err := state.Apply(history.Event{Kind: "resize", Data: []byte(`{"cols":30,"rows":4}`)}); err != nil {
		t.Fatal(err)
	}
	resized := state.View()
	if resized.histGen == cleared.histGen {
		t.Fatal("histGen did not change after resize")
	}
	if _, full := resized.Render(cleared); !full {
		t.Fatal("resize must produce a full frame")
	}
}

func TestViewForClippedTopRowsDetectsChanges(t *testing.T) {
	state := New(protocol.Size{Cols: 40, Rows: 6})
	apply := func(data string) {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(data)}); err != nil {
			t.Fatal(err)
		}
	}
	apply("row0\r\nrow1\r\nrow2\r\nrow3\r\nrow4\r\nrow5")

	// Shorter viewer puts rows 0 and 1 into History as clipped top rows.
	short := protocol.Size{Cols: 40, Rows: 4}
	prev := state.ViewFor(short, nil)
	if prev.histGen != 0 {
		t.Fatalf("clipped ViewFor must clear histGen, got %d", prev.histGen)
	}
	// Mutate row 0 in place without scrolling.
	apply("\x1b[1;1HEDIT")
	next := state.ViewFor(short, nil)
	data, full := next.Render(prev)
	if !full || !strings.Contains(string(data), "EDIT") {
		t.Fatalf("mutated clipped top row: full=%v, data=%q", full, data)
	}

	// Narrow viewer with the same height keeps histGen and renders incrementally.
	narrow := protocol.Size{Cols: 20, Rows: 6}
	var cache Cache
	apply("\r\nhist-a\r\nhist-b\r\n")
	n1 := state.ViewFor(narrow, &cache)
	if n1.histGen == 0 {
		t.Fatal("narrow same-height ViewFor has zero histGen")
	}
	apply("hist-c\r\n")
	n2 := state.ViewFor(narrow, &cache)
	if n2.histGen != n1.histGen {
		t.Fatalf("narrow cache histGen changed: %d -> %d", n1.histGen, n2.histGen)
	}
	if _, full := n2.Render(n1); full {
		t.Fatal("narrow same-height update should be incremental")
	}
}

func TestRenderLineStylesCombinedAndWideChars(t *testing.T) {
	state := New(protocol.Size{Cols: 20, Rows: 4})
	seq := strings.Join([]string{
		"\x1b[1;2;3;5;7;8;9;53;4:3;38;2;1;2;3;48;5;42;58;2;9;8;7mA",
		"\x1b[0;4:2;58;5;196me\u0301",
		"\x1b[0m中B\r\n",
	}, "")
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(seq)}); err != nil {
		t.Fatal(err)
	}
	line := state.term.NormalBuffer().Lines.Get(0)
	got := renderLine(line, 20)
	want := "\x1b[0;1;2;3;5;7;8;9;53;4:3;38;2;1;2;3;48;5;42;58;2;9;8;7mA\x1b[0;4:2;58;5;196me\u0301\x1b[0m中B\x1b[0m\x1b[K"
	if got != want {
		t.Fatalf("renderLine:\n got %q\nwant %q", got, want)
	}
	// Cropping right before the second cell of the wide char drops the wide char.
	if cropped := renderLine(line, 3); cropped != "\x1b[0;1;2;3;5;7;8;9;53;4:3;38;2;1;2;3;48;5;42;58;2;9;8;7mA\x1b[0;4:2;58;5;196me\u0301\x1b[0m\x1b[K" {
		t.Fatalf("cropped wide char: %q", cropped)
	}
	// Empty line keeps reset and clear-to-end-of-line.
	empty := state.term.NormalBuffer().Lines.Get(2)
	if got := renderLine(empty, 20); got != "\x1b[0m\x1b[K" {
		t.Fatalf("empty line: %q", got)
	}
}

func TestCacheDropReleasesReclaimedRows(t *testing.T) {
	waitCollected := func(ptrs []weak.Pointer[byte]) bool {
		for range 12 {
			runtime.GC()
			alive := 0
			for _, p := range ptrs {
				if p.Value() != nil {
					alive++
				}
			}
			if alive == 0 {
				return true
			}
		}
		return false
	}

	writeStyled := func(state *State, from, to int) {
		t.Helper()
		var out strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&out, "row %05d ", i)
			for x := 0; x < 480; x++ {
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm%c", i%256, x%256, (i+x)%256, 'a'+x%26)
			}
			out.WriteString("\x1b[0m\r\n")
		}
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(out.String())}); err != nil {
			t.Fatal(err)
		}
	}

	// Full drop via CSI 3 J must release the backing array when no View holds it.
	state := New(protocol.Size{Cols: 512, Rows: 4})
	writeStyled(state, 0, 380)
	var fullWeak []weak.Pointer[byte]
	func() {
		v := state.View()
		if len(v.History) < 300 {
			t.Fatalf("expected large styled history, got %d rows", len(v.History))
		}
		for _, row := range v.History {
			fullWeak = append(fullWeak, weak.Make(unsafe.StringData(row)))
		}
	}()
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte("\x1b[3J\x1b[2J\x1b[H")}); err != nil {
		t.Fatal(err)
	}
	afterErase := state.View()
	if len(afterErase.History) != 0 || state.history.rows != nil {
		t.Fatalf("full drop kept len=%d cap=%d", len(state.history.rows), cap(state.history.rows))
	}
	if !waitCollected(fullWeak) {
		t.Fatal("full drop via CSI 3 J kept erased history strings alive")
	}

	// Partial drop exceeding cacheCompactBytes must compact the cache while preserving
	// an earlier View snapshot, and release the old strings once that View is dropped.
	partial := New(protocol.Size{Cols: 512, Rows: 4})
	writeStyled(partial, 0, 900)
	var droppedWeak []weak.Pointer[byte]
	var latest *View
	func() {
		held := partial.View()
		heldCopy := slices.Clone(held.History)
		// Keep weak pointers to the oldest 120 rows (~1.1 MiB) that will be dropped.
		for _, row := range held.History[:120] {
			droppedWeak = append(droppedWeak, weak.Make(unsafe.StringData(row)))
		}
		// Push enough new styled rows past the 8 MiB budget to drop more than cacheCompactBytes.
		writeStyled(partial, 900, 1080)
		latest = partial.View()
		if latest.Offset < held.Offset+120 {
			t.Fatalf("expected at least 120 rows dropped, offset %d -> %d", held.Offset, latest.Offset)
		}
		if !slices.Equal(held.History, heldCopy) {
			t.Fatal("partial compaction mutated an earlier View snapshot")
		}
	}()
	// After held goes out of scope, the compacted prefix is collected.
	if !waitCollected(droppedWeak) {
		t.Fatal("partial drop did not release compacted history strings after old View was dropped")
	}
	runtime.KeepAlive(latest)
}
