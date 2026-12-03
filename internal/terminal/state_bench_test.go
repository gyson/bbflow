package terminal_test

import (
	"fmt"
	"strings"
	"testing"

	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"bbflow/internal/terminal"
)

func seedBenchState(cols, rows uint16, lines int) *terminal.State {
	s := terminal.New(protocol.Size{Cols: cols, Rows: rows})
	var buf strings.Builder
	for i := range lines {
		switch i % 3 {
		case 0:
			fmt.Fprintf(&buf, "\x1b[38;2;80;250;123m+ %05d\x1b[0m \x1b[1;38;2;139;233;253mfunc\x1b[0m handleFrame(id \x1b[3;38;2;255;121;198mstring\x1b[0m) // internal/terminal/state.go\r\n", i)
		case 1:
			fmt.Fprintf(&buf, "\x1b[38;5;214m[%05d]\x1b[0m \x1b[4:3;58;2;255;85;85mwarning:\x1b[0m \x1b[1m中文测试\x1b[0m 🚀 session row %d\r\n", i, i)
		case 2:
			fmt.Fprintf(&buf, "  line %05d: \x1b[48;2;40;42;54;38;2;248;248;242m SELECT seq, kind FROM terminal_events WHERE id = %04d \x1b[0m\r\n", i, i%1000)
		}
		if buf.Len() >= 4096 {
			_, _ = s.Apply(history.Event{Kind: "output", Data: []byte(buf.String())})
			buf.Reset()
		}
	}
	if buf.Len() > 0 {
		_, _ = s.Apply(history.Event{Kind: "output", Data: []byte(buf.String())})
	}
	return s
}

func BenchmarkFrame10kScroll(b *testing.B) {
	s := seedBenchState(120, 40, 10200)
	prev := s.View()
	spinners := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	steps := make([][]byte, 64)
	for i := range steps {
		steps[i] = fmt.Appendf(nil,
			"\x1b[38;1H\r\n\x1b[38;2;80;250;123m[%03d]\x1b[0m Streaming token batch %d: \x1b[3mupdating terminal state\x1b[0m\r\n"+
				"\x1b[38;5;244m      detail %d CJK 终端 RGB \x1b[38;2;255;184;108mhighlight\x1b[0m\r\n"+
				"\x1b[39;1H\x1b[2K\x1b[48;2;30;32;48;38;2;139;233;253m %s Agent running | step %03d \x1b[0m"+
				"\x1b[40;1H\x1b[2K\x1b[2mCtrl+C to interrupt | Tab to switch pane\x1b[0m",
			i, i, i, spinners[i%len(spinners)], i,
		)
	}
	b.ResetTimer()
	var sink int
	i := 0
	for b.Loop() {
		_, _ = s.Apply(history.Event{Kind: "output", Data: steps[i&63]})
		v := s.View()
		frame, _ := v.Render(prev)
		sink += len(frame)
		prev = v
		i++
	}
	_ = sink
}

func BenchmarkFrame10kSpinnerOnly(b *testing.B) {
	s := seedBenchState(120, 40, 10200)
	prev := s.View()
	spinners := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	steps := make([][]byte, 64)
	for i := range steps {
		steps[i] = fmt.Appendf(nil,
			"\x1b[39;1H\x1b[2K\x1b[48;2;30;32;48;38;2;139;233;253m %s Thinking... (%ds) | tokens: %d \x1b[0m",
			spinners[i%len(spinners)], i, i*17,
		)
	}
	b.ResetTimer()
	var sink int
	i := 0
	for b.Loop() {
		_, _ = s.Apply(history.Event{Kind: "output", Data: steps[i&63]})
		v := s.View()
		frame, _ := v.Render(prev)
		sink += len(frame)
		prev = v
		i++
	}
	_ = sink
}

func BenchmarkViewFor10kNarrow(b *testing.B) {
	s := seedBenchState(120, 40, 10200)
	var cache terminal.Cache
	narrow := protocol.Size{Cols: 80, Rows: 40}
	prev := s.ViewFor(narrow, &cache)
	spinners := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	steps := make([][]byte, 64)
	for i := range steps {
		steps[i] = fmt.Appendf(nil,
			"\x1b[38;1H\r\n\x1b[38;2;80;250;123m[%03d]\x1b[0m Narrow view update %d\r\n"+
				"\x1b[39;1H\x1b[2K\x1b[48;2;30;32;48;38;2;139;233;253m %s Running %03d \x1b[0m",
			i, i, spinners[i%len(spinners)], i,
		)
	}
	b.ResetTimer()
	var sink int
	i := 0
	for b.Loop() {
		_, _ = s.Apply(history.Event{Kind: "output", Data: steps[i&63]})
		v := s.ViewFor(narrow, &cache)
		frame, _ := v.Render(prev)
		sink += len(frame)
		prev = v
		i++
	}
	_ = sink
}

func BenchmarkInitialSync10k(b *testing.B) {
	for b.Loop() {
		b.StopTimer()
		s := seedBenchState(120, 40, 10200)
		b.StartTimer()
		v := s.View()
		if len(v.History) == 0 {
			b.Fatal("empty history")
		}
	}
}
