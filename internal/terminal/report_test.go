package terminal

import (
	"testing"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

const (
	focusIn  = "\x1b[I"
	sgrClick = "\x1b[<35;12;7M"
	x10Click = "\x1b[M !!"
)

func TestReportsUseTheModesOfTheFrame(t *testing.T) {
	state := New(protocol.Size{Cols: 80, Rows: 24})
	set := func(modes string) {
		t.Helper()
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(modes)}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(reason, data string, want bool) {
		t.Helper()
		var held Buttons
		out, got := state.View().Reports.Translate([]byte(data), &held)
		if got != want {
			t.Fatalf("%s: Translate(%q) = %q, %v", reason, data, out, got)
		}
		// A view of the same size as the terminal needs no other position.
		if got && string(out) != data {
			t.Fatalf("%s: Translate(%q) changed the report to %q", reason, data, out)
		}
	}
	// The application did not ask for reports.
	for _, data := range []string{focusIn, "\x1b[O", sgrClick, x10Click} {
		check("no mode is on", data, false)
	}
	set("\x1b[?1004h")
	check("focus reporting is on", focusIn, true)
	check("focus reporting is on", "\x1b[O", true)
	check("focus reporting is on", "\x1b[O"+focusIn, true)
	check("mouse tracking is off", sgrClick, false)
	check("mouse tracking is off", focusIn+sgrClick, false)
	for _, data := range []string{"", "a", "\r", "\x1b[A", "\x1b[Ia", "a" + focusIn, "\x1b[200~" + focusIn + "\x1b[201~"} {
		check("user input", data, false)
	}
	set("\x1b[?1004l\x1b[?1003h\x1b[?1006h")
	check("focus reporting is off", focusIn, false)
	for _, data := range []string{sgrClick, "\x1b[<0;1;1m", sgrClick + sgrClick, x10Click, "\x1b[M\xff\x70\x37"} {
		check("mouse tracking is on", data, true)
	}
	for _, data := range []string{"\x1b[<35;12M", "\x1b[<35;12;7", "\x1b[<;12;7M", "\x1b[<35;12;7x", "\x1b[M !", sgrClick + "a", "\x1b[<", "\x1b[<0;123456;1M"} {
		check("not a complete mouse report", data, false)
	}
	set("\x1b[?1004h")
	check("both modes are on", focusIn+sgrClick+x10Click, true)
	set("\x1b[?1003l")
	check("mouse tracking is off again", sgrClick, false)
}

// A mouse report must name a terminal cell, or the PTY must not get it. A view can report
// a cell outside the terminal before it shows a resize.
func TestMouseReportsNameATerminalCell(t *testing.T) {
	state := New(protocol.Size{Cols: 80, Rows: 24})
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte("\x1b[?1004h\x1b[?1000h\x1b[?1006h")}); err != nil {
		t.Fatal(err)
	}
	check := func(reason string, reports Reports, data, want string) {
		t.Helper()
		var held Buttons
		out, ok := reports.Translate([]byte(data), &held)
		if !ok || string(out) != want {
			t.Fatalf("%s: Translate(%q) = %q, %v, want %q", reason, data, out, ok, want)
		}
	}
	reports := state.View().Reports
	check("a cell of the terminal", reports, "\x1b[<0;80;24M", "\x1b[<0;80;24M")
	check("the default encoding", reports, "\x1b[M\x20\x23\x22", "\x1b[M\x20\x23\x22")
	check("a focus report has no position", reports, focusIn, focusIn)
	check("each report of one input", reports, focusIn+"\x1b[<0;3;2M\x1b[<0;3;2m", focusIn+"\x1b[<0;3;2M\x1b[<0;3;2m")
	check("a row below the terminal", reports, "\x1b[<0;3;25M", "")
	check("a column at the right of the terminal", reports, "\x1b[<0;81;2M", "")
	check("a cell outside the terminal in the default encoding", reports, "\x1b[M\x20\x71\x22", "")
	check("only the report inside the terminal stays", reports, "\x1b[<0;81;2M\x1b[<0;80;2M", "\x1b[<0;80;2M")
	check("position 0 is not a cell", reports, "\x1b[<0;0;0M", "")

	// The server cannot check a position in pixels. It passes the report.
	if _, err := state.Apply(history.Event{Kind: "output", Data: []byte("\x1b[?1016h")}); err != nil {
		t.Fatal(err)
	}
	check("a pixel report", state.View().Reports, "\x1b[<0;900;700M", "\x1b[<0;900;700M")
}

// A press on a terminal cell starts a gesture. The application must get its motion and
// its release, also outside the terminal. Without such a press, a cell outside the
// terminal is silent.
func TestAGestureFromTheTerminalEndsOutsideIt(t *testing.T) {
	modes := func(sequences string) Reports {
		t.Helper()
		state := New(protocol.Size{Cols: 80, Rows: 24})
		if _, err := state.Apply(history.Event{Kind: "output", Data: []byte(sequences)}); err != nil {
			t.Fatal(err)
		}
		return state.View().Reports
	}
	type step struct{ data, want string }
	for name, test := range map[string]struct {
		reports Reports
		steps   []step
	}{
		"a drag to the right in the SGR encoding": {modes("\x1b[?1002h\x1b[?1006h"), []step{
			{"\x1b[<0;80;5M", "\x1b[<0;80;5M"},   // Press on the last column.
			{"\x1b[<32;81;5M", "\x1b[<32;80;5M"}, // Motion outside the terminal.
			{"\x1b[<32;95;28M", "\x1b[<32;80;24M"},
			{"\x1b[<0;95;28m", "\x1b[<0;80;24m"}, // Release outside the terminal.
			{"\x1b[<35;96;28M", ""},              // Motion with no button.
			{"\x1b[<0;96;28m", ""},               // A second release.
		}},
		"a click outside the terminal": {modes("\x1b[?1003h\x1b[?1006h"), []step{
			{"\x1b[<0;81;5M", ""}, {"\x1b[<32;82;5M", ""}, {"\x1b[<0;82;5m", ""},
			// The release is on a terminal cell, so the application gets it.
			{"\x1b[<0;81;5M", ""}, {"\x1b[<0;80;5m", "\x1b[<0;80;5m"},
		}},
		"two buttons": {modes("\x1b[?1002h\x1b[?1006h"), []step{
			{"\x1b[<0;80;5M", "\x1b[<0;80;5M"}, {"\x1b[<2;81;5M", ""},
			{"\x1b[<2;81;5m", ""}, // The press of this button was outside the terminal.
			{"\x1b[<32;81;5M", "\x1b[<32;80;5M"},
			{"\x1b[<0;81;5m", "\x1b[<0;80;5m"},
		}},
		"a hover outside the terminal after a release that the view did not report": {modes("\x1b[?1003h\x1b[?1006h"), []step{
			{"\x1b[<0;80;5M", "\x1b[<0;80;5M"},
			{"\x1b[<35;81;5M", ""}, // Motion with no button ends the gesture.
			{"\x1b[<35;82;5M", ""},
			{"\x1b[<35;80;5M", "\x1b[<35;80;5M"},
		}},
		"a hover in the default encoding after such a release": {modes("\x1b[?1003h"), []step{
			{"\x1b[M\x20\x70\x25", "\x1b[M\x20\x70\x25"},
			{"\x1b[M\x43\x71\x25", ""},
		}},
		"a wheel outside the terminal during a drag": {modes("\x1b[?1002h\x1b[?1006h"), []step{
			{"\x1b[<0;80;5M", "\x1b[<0;80;5M"}, {"\x1b[<64;81;5M", ""}, {"\x1b[<0;81;5m", "\x1b[<0;80;5m"},
		}},
		"a drag in the default encoding": {modes("\x1b[?1002h"), []step{
			{"\x1b[M\x20\x70\x25", "\x1b[M\x20\x70\x25"}, // Press on column 80, row 5.
			{"\x1b[M\x40\x71\x25", "\x1b[M\x40\x70\x25"}, // Motion on column 81.
			{"\x1b[M\x23\x71\x3d", "\x1b[M\x23\x70\x38"}, // Release on column 81, row 29.
			{"\x1b[M\x23\x71\x3d", ""},
		}},
	} {
		var held Buttons
		for i, step := range test.steps {
			out, ok := test.reports.Translate([]byte(step.data), &held)
			if !ok || string(out) != step.want {
				t.Errorf("%s, step %d: Translate(%q) = %q, %v, want %q", name, i, step.data, out, ok, step.want)
			}
		}
		if held != 0 {
			t.Errorf("%s: buttons %b stay down", name, held)
		}
	}
	// Input that is not a report does not change the buttons.
	reports, held := modes("\x1b[?1002h\x1b[?1006h"), Buttons(0)
	if _, ok := reports.Translate([]byte("\x1b[<0;80;5Mx"), &held); ok || held != 0 {
		t.Fatalf("mixed input: ok %v, buttons %b", ok, held)
	}
}
