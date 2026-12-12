package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// startupWait limits each wait of a startup step: for the prompt of the step, and for
// the confirmation of its line. Tests make it shorter.
var startupWait = 60 * time.Second

// startupBuffer limits the output text that a wait keeps for its pattern.
const startupBuffer = 16 << 10

// Startup holds the startup steps of a launch. A step types a value that the user chose
// for this start: a launch input, the model, or the first message. See plugin.Step.
//
// Message runs when the prompt of the message step shows, before any byte of the
// message goes to the PTY. It returns the input of the message, as the message editor
// sends it. An error stops the steps, and nothing goes out. Sent runs after the write
// of that input, with its error. The server uses them to record the send. Both are nil
// when no step types the message.
//
// Report tells the state of the steps after each change. notice is a sentence for the
// user, or empty.
type Startup struct {
	Steps   []plugin.StartupStep
	Message func() ([]byte, error)
	Sent    func(error)
	Report  func(state protocol.StartupState, notice string)
}

// startup runs the startup steps of one terminal. The reader of the PTY gives it the
// text of each output. The control loop of the terminal calls the other methods, so that
// a line of a step and the input of a view never mix.
//
// A step never types at a guess. It needs the output that its expect names, and the
// steps stop at the first wait that takes too long, at input of a view, and when the
// shell has the terminal.
type startup struct {
	request Startup
	tool    string
	// write records one input and writes it to the PTY.
	write func([]byte) error
	// running reports that a program other than the shell is the foreground job of the
	// terminal. Text for the CLI must not go to the shell, which would run it as commands.
	running func() bool

	// The control loop owns these fields. index is the current step. confirming tells
	// that the step typed its line and waits for the confirmation. timer limits the
	// current wait. It is nil before the first wait and after the last one.
	index      int
	confirming bool
	timer      *time.Timer

	// mu guards the fields below. pattern is the pattern of the current wait, or nil
	// between two waits. text is the output text that the pattern did not match yet.
	// ended tells that the steps ended, so the text is not kept. matched gets a value
	// when pattern matches text.
	mu      sync.Mutex
	pattern *regexp.Regexp
	text    string
	ended   bool
	matched chan struct{}
}

// newStartup returns the steps of a launch. A launch without steps gets steps that
// never run.
func newStartup(request *Startup, tool string, write func([]byte) error, running func() bool) *startup {
	s := &startup{tool: tool, write: write, running: running, matched: make(chan struct{}, 1)}
	if request != nil {
		s.request = *request
	}
	if s.request.Report == nil {
		s.request.Report = func(protocol.StartupState, string) {}
	}
	// Without both hooks of the message, no step types the message.
	if s.request.Message == nil || s.request.Sent == nil {
		s.request.Message, s.request.Sent = nil, nil
		s.request.Steps = slices.DeleteFunc(slices.Clone(s.request.Steps), func(step plugin.StartupStep) bool { return step.Kind == plugin.StepMessage })
	}
	s.ended = len(s.request.Steps) == 0
	return s
}

// push adds the text of one output. The reader of the PTY calls it.
func (s *startup) push(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.text += text
	if over := len(s.text) - startupBuffer; over > 0 {
		for over < len(s.text) && !utf8.RuneStart(s.text[over]) {
			over++
		}
		s.text = s.text[over:]
	}
	s.match()
}

// match ends the current wait when its pattern matches. The text after the match stays
// for the next wait. Requires s.mu.
func (s *startup) match() {
	if s.pattern == nil {
		return
	}
	found := s.pattern.FindStringIndex(s.text)
	if found == nil {
		return
	}
	s.text, s.pattern = s.text[found[1]:], nil
	select {
	case s.matched <- struct{}{}:
	default:
	}
}

// wait starts the wait for pattern. With fresh, the wait reads only output that comes
// from now on. A confirmation is fresh, so that output from before the line of the step
// does not confirm it.
func (s *startup) wait(pattern *regexp.Regexp, fresh bool) {
	if s.timer == nil {
		s.timer = time.NewTimer(startupWait)
	} else {
		s.timer.Reset(startupWait)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh {
		s.text = ""
	}
	s.pattern = pattern
	s.match()
}

// active reports that the steps started and did not end yet.
func (s *startup) active() bool { return s.timer != nil }

// begin starts the wait of the first step. The terminal calls it after the startup
// command went to the PTY.
func (s *startup) begin() {
	if len(s.request.Steps) == 0 {
		return
	}
	notice := ""
	if s.request.Message != nil {
		notice = fmt.Sprintf("bbflow sends the message when %s shows its prompt.", s.tool)
	}
	s.request.Report(protocol.StartupWaiting, notice)
	s.wait(s.request.Steps[0].Expect, false)
}

// done returns the channel that gets a value when the current wait found its output.
// It returns nil when no steps run, so that a select never takes it.
func (s *startup) done() <-chan struct{} {
	if !s.active() {
		return nil
	}
	return s.matched
}

// expired returns the channel of the limit of the current wait, or nil.
func (s *startup) expired() <-chan time.Time {
	if s.timer == nil {
		return nil
	}
	return s.timer.C
}

// close ends the waits of the steps and drops their text.
func (s *startup) close() {
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = nil
	s.mu.Lock()
	s.pattern, s.text, s.ended = nil, "", true
	s.mu.Unlock()
}

// end ends the steps. With a reason, the steps stopped before the last one.
func (s *startup) end(reason string) {
	if !s.active() {
		return
	}
	s.close()
	if reason == "" {
		s.request.Report(protocol.StartupDone, "")
		return
	}
	// The message step is the last step, so a stop before the end sent no message. The
	// user can still send it from the message editor.
	if s.request.Message != nil {
		reason += " bbflow did not send the message."
	}
	s.request.Report(protocol.StartupStopped, reason)
}

// timeout stops the steps when the current wait took too long.
func (s *startup) timeout() {
	if !s.active() {
		return
	}
	step := s.request.Steps[s.index]
	seconds := int(startupWait / time.Second)
	if s.index == 0 && !s.confirming && !s.running() {
		s.shellStop()
		return
	}
	if s.confirming {
		s.end(fmt.Sprintf("%s did not confirm %s in %d seconds.", s.tool, step.Label, seconds))
		return
	}
	s.end(fmt.Sprintf("%s did not show its prompt for %s in %d seconds.", s.tool, step.Label, seconds))
}

// shellStop stops the steps because the shell is the foreground job of the terminal.
func (s *startup) shellStop() {
	s.end(fmt.Sprintf("bbflow stopped the startup input for %s, because the shell has the terminal.", s.tool))
}

// cancel stops the steps before input of a view goes to the PTY. The user then enters
// the remaining values.
func (s *startup) cancel() {
	if s.active() {
		s.end(fmt.Sprintf("bbflow stopped the startup input for %s, because a view sent input.", s.tool))
	}
}

// advance runs after the current wait found its output. After a confirmation, it starts
// the wait of the next step. After a prompt, it types the line of the step.
func (s *startup) advance() {
	if !s.active() {
		return
	}
	step := s.request.Steps[s.index]
	if s.confirming {
		s.confirming = false
		if s.index++; s.index == len(s.request.Steps) {
			s.end("")
			return
		}
		s.wait(s.request.Steps[s.index].Expect, false)
		return
	}
	if !s.running() {
		// Before the first line, the prompt of the shell or the echo of the startup
		// command can match before the CLI starts. The wait then goes on, in its limit.
		if s.index == 0 {
			s.mu.Lock()
			s.pattern = step.Expect
			s.match()
			s.mu.Unlock()
			return
		}
		s.shellStop()
		return
	}
	if message, sent := s.request.Message, s.request.Sent; step.Kind == plugin.StepMessage && message != nil && sent != nil {
		data, err := message()
		if err != nil {
			s.close()
			s.request.Report(protocol.StartupStopped, fmt.Sprintf("bbflow did not send the message: %v.", err))
			return
		}
		err = s.write(data)
		sent(err)
		s.close()
		if err != nil {
			// The draft stays pending, because a part of the message can be in the PTY.
			s.request.Report(protocol.StartupStopped, fmt.Sprintf("The write of the message failed: %v. Check the terminal before you send it again.", err))
			return
		}
		s.request.Report(protocol.StartupDone, "")
		return
	}
	// Start the wait before the write, so that it reads each output after the line.
	s.confirming = true
	s.wait(step.Confirm, true)
	if err := s.write([]byte(step.Line + "\r")); err != nil {
		s.end(fmt.Sprintf("The write of %s failed: %v.", step.Label, err))
	}
}
