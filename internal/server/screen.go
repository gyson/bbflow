package server

import (
	"encoding/json"
	"errors"
	"math"

	"bbflow/internal/protocol"
	"bbflow/internal/terminal"
)

// The final view is a derived cache in SQLite. It cannot resume an emulator or process.
// Original output and sizes remain the authoritative record.
type savedScreen struct {
	Format int            `json:"format"`
	View   *terminal.View `json:"view"`
}

func (s *Server) saveScreen(r *runningSession) error {
	r.mu.Lock()
	view, runID := r.terminal.View(), r.runID
	r.mu.Unlock()
	data, err := json.Marshal(savedScreen{Format: 1, View: view})
	if err != nil {
		return err
	}
	return s.store.SaveScreen(r.id, runID, data)
}

// loadScreen returns the final view of one run. A session can have several runs, one
// after another. Each run has its own terminal.
func (s *Server) loadScreen(id, runID string) (*terminal.View, error) {
	data, err := s.store.Screen(id, runID)
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		var saved savedScreen
		if err = json.Unmarshal(data, &saved); err != nil {
			return nil, err
		}
		if saved.Format != 1 || saved.View == nil || !terminal.ValidSize(saved.View.Size) || len(saved.View.Lines) != int(saved.View.Size.Rows) {
			return nil, errors.New("unsupported saved terminal screen")
		}
		// Do not reject a saved screen with more rows than the limit of its width. Its
		// session could then not show it. Keep the newest rows.
		saved.View.TrimHistory()
		return saved.View, nil
	}
	return s.replayScreen(id, runID, math.MaxInt64)
}

// replayScreen returns the view of one run after its events through an event sequence.
// The server emulates interrupted recordings, recordings without a final cache, and the
// terminals that a fork inherits only in part. It sends no historical query replies or
// input to a process or client.
func (s *Server) replayScreen(id, runID string, through int64) (*terminal.View, error) {
	state := terminal.New(protocol.Size{Cols: 80, Rows: 24})
	var after int64
	for {
		events, err := s.store.TerminalPage(id, runID, after, through)
		if err != nil {
			return nil, err
		}
		if len(events) == 0 {
			return state.View(), nil
		}
		for _, event := range events {
			if _, err = state.Apply(event); err != nil {
				return nil, err
			}
			after = event.Seq
		}
	}
}
