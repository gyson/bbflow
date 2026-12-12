package server

import (
	"errors"
	"strings"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
	agent "bbflow/internal/runtime"
)

// startup returns the startup steps of one launch of a terminal of the plugin m, or nil
// when the launch has none. A step types a value of this launch: a launch input, the
// model, or the first message. See plugin.Step. first is the first message of the
// launch, or nil. A step types it only when the manifest has no terminal.message, which
// passes the message in the startup command. A chat turn has no terminal and no steps.
func (s *Server) startup(sid history.SessionID, m plugin.Manifest, mode plugin.Mode, choices history.Choices, inputs map[plugin.InputID]string, first *firstMessage) (*agent.Startup, error) {
	if mode != plugin.ModeTerminal || m.Terminal == nil || len(m.Terminal.Startup) == 0 {
		return nil, nil
	}
	message := first != nil && m.Terminal.Message == nil
	steps, err := plugin.StartupSteps(m, choices.Model, choices.Effort, inputs, message)
	if err != nil || len(steps) == 0 {
		return nil, err
	}
	startup := &agent.Startup{Steps: steps, Report: func(state protocol.StartupState, notice string) {
		if r := s.running(sid); r != nil {
			r.setStartup(state, notice)
		}
	}}
	if message {
		startup.Message, startup.Sent = s.sendAtPrompt(first)
	}
	return startup, nil
}

// sendAtPrompt returns the hooks of the startup step that types the first message. They
// run on the PTY goroutine. The step records the send as the message editor does: the
// draft becomes pending before the input goes to the PTY, and it clears after the PTY
// accepts the input. A failed write leaves the draft pending, because the delivery is
// then not known.
//
// The step runs some time after the start. It sends only the draft revision that the
// start named. A later draft of a view stops it, and that draft stays. The input has the
// form of a send of the editor, see editorBytes.
func (s *Server) sendAtPrompt(first *firstMessage) (message func() ([]byte, error), sent func(error)) {
	sid := first.session
	var pending int64
	message = func() ([]byte, error) {
		r := s.running(sid)
		bracketed := r != nil && r.bracketedPaste()
		if !bracketed && strings.ContainsAny(first.text, "\n\t") {
			return nil, errors.New("the terminal has no bracketed paste for a message with a line break or a tab")
		}
		draft := first.draft
		draft.Pending = true
		state, err := s.saveComposer(sid, &draft, s.store.SaveLatestDraft)
		if errors.Is(err, history.ErrDraftChanged) {
			return nil, errors.New("the message changed after the start")
		}
		if err != nil {
			return nil, err
		}
		pending = state.Draft.Revision
		paste := strings.ReplaceAll(first.text, "\n", "\r")
		if bracketed {
			return []byte("\x1b[200~" + paste + "\x1b[201~\r"), nil
		}
		return []byte(paste + "\r"), nil
	}
	sent = func(err error) {
		if err == nil {
			s.clearSent(sid, pending, first.draft.Text, nil)
		}
	}
	return message, sent
}
