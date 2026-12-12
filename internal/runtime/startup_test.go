package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// fakeCLI asks for a ticket, as a CLI that needs one at its start. A ticket that starts
// with BAD is not found, and the CLI asks again. Then it reads two lines at its prompt:
// a model command and a message.
const fakeCLI = `#!/bin/sh
sleep "${FAKE_DELAY:-0}"
printf 'Ticket ID (required): '
read ticket
case "$ticket" in BAD*) printf 'Ticket not found\nTicket ID (required): '; read ticket;; esac
printf 'Tracking ticket: %s\n' "$ticket"
printf '> Type your message\n'
read line
printf 'Model selected: %s\n' "${line#/model }"
printf '> Type your message\n'
read message
printf 'GOT[%s]\n' "$message"
sleep 30
`

var fakeManifest = plugin.Manifest{
	Name:   "Fake",
	Models: &plugin.ModelSpec{Source: plugin.SourceStatic, Items: []plugin.ModelItem{{ID: "fast", Name: "Fast"}}},
	Inputs: []plugin.Input{{ID: "ticket", Label: "Ticket"}},
	Terminal: &plugin.TerminalSpec{
		Startup: []plugin.Step{
			{Expect: `Ticket ID \(required\):`, Send: "{input.ticket}", Confirm: `Tracking ticket: {input.ticket}\s`},
			{Expect: `> Type your message`, Send: "/model {model}", Confirm: `Model selected: {model}\s`},
			{Expect: `> Type your message`, Send: "{message}"},
		},
	},
}

// stepsRun is one terminal with startup steps. It collects the output text, the
// reports, and the calls of the message hooks.
type stepsRun struct {
	mu       sync.Mutex
	output   strings.Builder
	reports  []string
	messages int
	sent     []error
	controls chan Control
}

func (r *stepsRun) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.output.String()
}

func (r *stepsRun) reported() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reports...)
}

// until waits until check is true.
func until(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !check(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

// startSteps starts a terminal that runs command with the startup steps of the fake
// plugin. ticket is the value of its launch input. The terminal ends with the test.
func startSteps(t *testing.T, command, ticket string, env ...string) *stepsRun {
	t.Helper()
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession("steps", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := plugin.StartupSteps(fakeManifest, "fast", "", map[plugin.InputID]string{"ticket": ticket}, true)
	if err != nil || len(steps) != 3 {
		t.Fatalf("StartupSteps = %v, %v; want 3 steps", steps, err)
	}
	r := &stepsRun{controls: make(chan Control, 4)}
	launch := Launch{Run: protocol.Run{Workspace: session.Workspace, Command: command, Size: protocol.Size{Rows: 24, Cols: 80}}, Shell: "/bin/sh", Env: append(os.Environ(), env...), Tool: "Fake"}
	launch.Startup = &Startup{
		Steps: steps,
		Message: func() ([]byte, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.messages++
			return []byte("hello\r"), nil
		},
		Sent: func(err error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.sent = append(r.sent, err)
		},
		Report: func(state protocol.StartupState, notice string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.reports = append(r.reports, string(state)+": "+notice)
		},
	}
	parser := &history.Text{}
	publish := func(event history.Event) ([]byte, error) {
		if event.Kind == history.EventOutput {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.output.WriteString(parser.Push(event.Data))
		}
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, store, session, launch, r.controls, publish)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("the terminal did not end")
		}
		store.Close()
	})
	return r
}

func fakeCommand(t *testing.T) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-cli")
	if err := os.WriteFile(script, []byte(fakeCLI), 0700); err != nil {
		t.Fatal(err)
	}
	return "sh " + script
}

func shortWait(t *testing.T, wait time.Duration) {
	t.Helper()
	before := startupWait
	startupWait = wait
	t.Cleanup(func() { startupWait = before })
}

func TestStartupStepsTypeEachValueAtItsPrompt(t *testing.T) {
	r := startSteps(t, fakeCommand(t), "ABC-1")
	until(t, "the CLI got the message", func() bool { return strings.Contains(r.text(), "GOT[hello]") })
	text := r.text()
	for _, want := range []string{"Tracking ticket: ABC-1", "Model selected: fast"} {
		if !strings.Contains(text, want) {
			t.Errorf("output has no %q:\n%s", want, text)
		}
	}
	until(t, "the done report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported(); got[0] != "waiting: bbflow sends the message when Fake shows its prompt." || got[1] != "done: " {
		t.Errorf("reports = %q", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messages != 1 || len(r.sent) != 1 || r.sent[0] != nil {
		t.Errorf("message hooks: %d composed, sent %v; want one of each without an error", r.messages, r.sent)
	}
}

func TestStartupStepsStopWithoutAConfirmation(t *testing.T) {
	// The wait also limits the start of the shell and of the CLI before the first prompt.
	shortWait(t, 3*time.Second)
	r := startSteps(t, fakeCommand(t), "BAD-1")
	until(t, "the stopped report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported()[1]; got != "stopped: Fake did not confirm Ticket in 3 seconds. bbflow did not send the message." {
		t.Errorf("report = %q", got)
	}
	// The CLI asks again, and bbflow types nothing more.
	time.Sleep(300 * time.Millisecond)
	text := r.text()
	if strings.Count(text, "BAD-1") != 1 || strings.Contains(text, "/model") || strings.Contains(text, "hello") {
		t.Errorf("bbflow typed after the stop:\n%s", text)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messages != 0 || len(r.sent) != 0 {
		t.Errorf("message hooks ran: %d composed, sent %v", r.messages, r.sent)
	}
}

func TestInputOfAViewStopsTheStartupSteps(t *testing.T) {
	r := startSteps(t, fakeCommand(t), "ABC-1", "FAKE_DELAY=2")
	until(t, "the waiting report", func() bool { return len(r.reported()) == 1 })
	// A size change is not input of the user.
	r.controls <- Control{TerminalControl: protocol.TerminalControl{Type: "resize", Size: protocol.Size{Rows: 30, Cols: 100}}}
	r.controls <- Control{TerminalControl: protocol.TerminalControl{Type: "input", Data: []byte("x")}}
	until(t, "the stopped report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported()[1]; got != "stopped: bbflow stopped the startup input for Fake, because a view sent input. bbflow did not send the message." {
		t.Errorf("report = %q", got)
	}
	until(t, "the prompt of the CLI", func() bool { return strings.Contains(r.text(), "Ticket ID (required):") })
	time.Sleep(300 * time.Millisecond)
	if text := r.text(); strings.Contains(text, "ABC-1") {
		t.Errorf("bbflow typed after the input of the view:\n%s", text)
	}
}

func TestStartupStepsDoNotTypeIntoTheShell(t *testing.T) {
	// printf is a part of the shell, so the shell keeps the terminal. A match before the
	// first line waits for the CLI until the limit of the wait.
	shortWait(t, 2*time.Second)
	r := startSteps(t, `printf 'Ticket ID (required): '`, "ABC-1")
	until(t, "the stopped report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported()[1]; got != "stopped: bbflow stopped the startup input for Fake, because the shell has the terminal. bbflow did not send the message." {
		t.Errorf("report = %q", got)
	}
	time.Sleep(300 * time.Millisecond)
	if text := r.text(); strings.Contains(text, "ABC-1") {
		t.Errorf("bbflow typed into the shell:\n%s", text)
	}
}

// A CLI that ends during the pause before the Enter of a line gets no Enter, and the
// shell does not run the typed text. The steps stop with a warning.
func TestStartupStepsWriteNoEnterAfterTheCLIEnded(t *testing.T) {
	defer func(pause time.Duration) { enterPause = pause }(enterPause)
	enterPause = 500 * time.Millisecond
	r := startSteps(t, `sh -c "printf 'Ticket ID (required): '; sleep 0.05"`, "pwd")
	until(t, "the stopped report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported()[1]; got != "stopped: The write of Ticket failed: "+errLeftAfterText.Error()+". bbflow did not send the message." {
		t.Errorf("report = %q", got)
	}
	// An Enter would make the shell print its folder.
	time.Sleep(300 * time.Millisecond)
	r.controls <- Control{TerminalControl: protocol.TerminalControl{Type: "input", Data: []byte("\x15echo marker-$((40+2))\r")}}
	until(t, "the marker", func() bool { return strings.Contains(r.text(), "marker-42") })
	if text := r.text(); strings.Count(text, "\n/") > 0 {
		t.Errorf("the shell ran the typed text:\n%s", text)
	}
}

// A prompt of the shell that matches the first expect does not stop the steps. They
// wait for the prompt of the CLI.
func TestStartupStepsWaitForTheCLIAfterAShellPrompt(t *testing.T) {
	r := startSteps(t, fakeCommand(t), "ABC-1", "PS1=Ticket ID (required): ", "FAKE_DELAY=1")
	until(t, "the CLI got the message", func() bool { return strings.Contains(r.text(), "GOT[hello]") })
	until(t, "the done report", func() bool { return len(r.reported()) == 2 })
	if got := r.reported(); got[1] != "done: " || !strings.Contains(r.text(), "Tracking ticket: ABC-1") {
		t.Errorf("reports = %q, output:\n%s", got, r.text())
	}
}

// A launch without a model and without a message has only the step of its input. The
// steps then end after the confirmation of that step, and they report no message.
func TestStartupStepsEndAfterTheLastConfirmation(t *testing.T) {
	store, err := history.Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession("steps", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := plugin.StartupSteps(fakeManifest, "", "", map[plugin.InputID]string{"ticket": "ABC-1"}, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("StartupSteps = %v, %v; want 1 step", steps, err)
	}
	reports := make(chan string, 4)
	launch := Launch{Run: protocol.Run{Workspace: session.Workspace, Command: fakeCommand(t), Size: protocol.Size{Rows: 24, Cols: 80}}, Shell: "/bin/sh", Env: os.Environ(), Tool: "Fake"}
	launch.Startup = &Startup{Steps: steps, Report: func(state protocol.StartupState, notice string) { reports <- string(state) + ": " + notice }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, store, session, launch, make(chan Control), func(history.Event) ([]byte, error) { return nil, nil })
	}()
	defer func() { cancel(); <-done }()
	for _, want := range []string{"waiting: ", "done: "} {
		select {
		case got := <-reports:
			if got != want {
				t.Fatalf("report %q, want %q", got, want)
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("no report %q", want)
		}
	}
}

// The waits of the steps read the output text in its order. A confirmation needs output
// that comes after the line of its step. The text after a match stays for the next
// wait, and a match can come in parts.
func TestStartupWaitsReadTheOutputInOrder(t *testing.T) {
	steps, err := plugin.StartupSteps(fakeManifest, "fast", "", map[plugin.InputID]string{"ticket": "ABC-1"}, false)
	if err != nil || len(steps) != 2 {
		t.Fatalf("StartupSteps = %v, %v; want 2 steps", steps, err)
	}
	var typed, reports []string
	s := newStartup(&Startup{Steps: steps, Report: func(state protocol.StartupState, notice string) { reports = append(reports, string(state)) }}, "Fake",
		func(data []byte) error { typed = append(typed, string(data)); return nil }, func() bool { return true })
	matched := func() bool {
		select {
		case <-s.done():
			s.advance()
			return true
		default:
			return false
		}
	}
	// Output from before the start counts for the first prompt. The text of a
	// confirmation from before the line of its step does not confirm the line.
	s.push("Tracking ticket: ABC-1\nTicket ID (required): ")
	s.begin()
	if !matched() || len(typed) != 1 || typed[0] != "ABC-1\r" {
		t.Fatalf("typed %q after the prompt of the ticket", typed)
	}
	// The terminal shows the typed line. The confirmation comes in two parts.
	s.push("ABC-1\n")
	s.push("Tracking tic")
	if matched() {
		t.Fatal("a part of the confirmation confirmed the ticket")
	}
	// One output has the rest of the confirmation and the next prompt.
	s.push("ket: ABC-1\n> Type your message\n")
	if !matched() || len(typed) != 1 {
		t.Fatalf("typed %q after the confirmation of the ticket", typed)
	}
	if !matched() || len(typed) != 2 || typed[1] != "/model fast\r" {
		t.Fatalf("typed %q after the prompt of the model", typed)
	}
	// A prompt alone does not confirm the model.
	s.push("> Type your message\n")
	if matched() {
		t.Fatal("a prompt confirmed the model")
	}
	s.push("Model selected: fast\n")
	if !matched() || s.active() || len(reports) != 2 || reports[1] != "done" {
		t.Fatalf("after the last confirmation: active %v, reports %q", s.active(), reports)
	}
	// Later output and a late timeout change nothing.
	s.push("Ticket ID (required): ")
	s.timeout()
	s.cancel()
	if matched() || len(typed) != 2 || len(reports) != 2 {
		t.Fatalf("after the end: typed %q, reports %q", typed, reports)
	}
}
