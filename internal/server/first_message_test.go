package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"
	agent "bbflow/internal/runtime"
)

// A start with a first message passes the message to the agent in its startup command,
// through a real shell. The archive records the send as the message editor does.
func TestStartPassesTheFirstMessageInTheStartupCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Message project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program, arguments := standInClaude(t, s)
	draft, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// The shell must not read the message as options, quotes, or expansions.
	message := "-Fix the 'login' redirect\nsecond \"line\" with $HOME and `id` and $(id)"
	state, err := s.composer(draft.ID, &protocol.Draft{Text: message, Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	size := protocol.Size{Rows: 24, Cols: 80}
	// A start that names another revision keeps the draft.
	if _, _, err = s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision+1, size, false); err == nil || !strings.Contains(err.Error(), "message changed") {
		t.Fatalf("a start with a stale message: %v", err)
	}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision, size, false)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.info.DataDir, firstMessageDirectory, string(draft.ID)+".txt")
	if want := program + ` -- "$(cat '` + file + `')"`; run.Command != want {
		t.Fatalf("startup command %q, want %q", run.Command, want)
	}
	// The draft is not pending before the run starts.
	if page, err := s.sentMessages(draft.ID, 0); err != nil || len(page.Messages) != 0 {
		t.Fatalf("sent messages before the run: %+v, %v", page, err)
	}
	if got, want := runUntilArguments(t, ctx, s, session, run, arguments), "--\x00"+message+"\x00"; got != want {
		t.Fatalf("the agent got %q, want %q", got, want)
	}
	// The send is in the list of the sent messages, with a receipt, inside the run.
	page, err := s.sentMessages(draft.ID, 0)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != message || !page.Messages[0].Confirmed {
		t.Fatalf("sent messages: %+v, %v", page, err)
	}
	runs, err := s.store.Runs(draft.ID)
	if err != nil || len(runs) != 1 || page.Messages[0].Created < runs[0].Started {
		t.Fatalf("the send at %s is before the run start: %+v, %v", page.Messages[0].Created, runs, err)
	}
	if latest, err := s.composer(draft.ID, nil); err != nil || latest.Draft.Text != "" || latest.Draft.Pending {
		t.Fatalf("the draft after the start: %+v, %v", latest.Draft, err)
	}
	// The message is the first message of the session.
	if claimed, err := s.store.ClaimTitle(draft.ID, page.Messages[0].Revision, "", false); err != nil || claimed {
		t.Fatalf("the start did not record the title event: %v, %v", claimed, err)
	}
	// The message file is private. The server removes it when the terminal ends, and it
	// removes all message files at its start.
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0400 {
		t.Fatalf("the message file: %v, %v", info, err)
	}
	s.removeFirstMessage(draft.ID)
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the message file after the terminal: %v", err)
	}
	if err = os.WriteFile(file, []byte("stale"), 0400); err != nil {
		t.Fatal(err)
	}
	s.removeFirstMessages()
	if _, err := os.Stat(filepath.Dir(file)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the message files after a server start: %v", err)
	}
}

// Only a tool type with a prompt argument takes a first message at its start.
func TestStartWithMessageNeedsATypedTool(t *testing.T) {
	s, _ := composerServer(t)
	project, err := s.addProject("Shell project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	draft, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.composer(draft.ID, &protocol.Draft{Text: "Hello", Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.launchPrepared(context.Background(), draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80}, false); err == nil || !strings.Contains(err.Error(), "takes no first message") {
		t.Fatalf("a Shell start with a message: %v", err)
	}
	if current, err := s.store.Session(draft.ID); err != nil || current.Preparation.State != "draft" {
		t.Fatalf("the draft after a rejected start: %+v, %v", current.Preparation, err)
	}
}

// A tool whose first message stays in the message editor takes no message in its
// startup command. The user sends the message after the start.
func TestStartWithMessageFollowsTheToolSetting(t *testing.T) {
	s, _ := composerServer(t)
	project, err := s.addProject("Editor project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if tool := &settings.Tools[i]; tool.Type == string(builtin.ClaudeID) {
			if tool.FirstMessage != plugin.FirstArgument {
				t.Fatalf("the default of a built-in tool: %q", tool.FirstMessage)
			}
			tool.Enabled, tool.FirstMessage = true, plugin.FirstManual
			settings.DefaultTool = tool.ID
		}
	}
	if settings, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	draft, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if draft.Preparation.ToolType != string(builtin.ClaudeID) {
		t.Fatalf("the tool of the draft: %+v", draft.Preparation)
	}
	state, err := s.composer(draft.ID, &protocol.Draft{Text: "Hello", Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.launchPrepared(context.Background(), draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80}, false); err == nil || !strings.Contains(err.Error(), "in the message editor") {
		t.Fatalf("a start with a message for a tool that keeps it in the editor: %v", err)
	}
	current, err := s.store.Session(draft.ID)
	if err != nil || current.Preparation.State != "draft" {
		t.Fatalf("the draft after a rejected start: %+v, %v", current.Preparation, err)
	}
	// A chat turn always passes its message, so the setting does not apply to it.
	first, err := s.firstMessage(current, builtinManifest(builtin.ClaudeID), plugin.ModeChat, settings, draft.Preparation.ToolID, state.Draft.Revision)
	if err != nil || first == nil || first.text != "Hello" {
		t.Fatalf("the message of a chat turn with a tool that keeps it in the editor: %+v, %v", first, err)
	}
}

// standInClaude makes a program the CLI of the built-in Claude Code tool, turns the tool
// on, and makes it the default tool. The program writes its arguments to a file, each
// with a NUL byte after it. The result is the program and that file.
func standInClaude(t *testing.T, s *Server) (program, arguments string) {
	t.Helper()
	bin := t.TempDir()
	program, arguments = filepath.Join(bin, "claude"), filepath.Join(bin, "arguments")
	script := "#!/bin/sh\nfor argument in \"$@\"; do printf '%s\\0' \"$argument\"; done > " + arguments + ".new\nmv " + arguments + ".new " + arguments + "\n"
	if err := os.WriteFile(program, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if tool := &settings.Tools[i]; tool.Type == string(builtin.ClaudeID) {
			tool.Enabled, tool.Path = true, program
			settings.DefaultTool = tool.ID
		}
	}
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	return program, arguments
}

// runUntilArguments runs the terminal of a launch until the stand-in program wrote its
// arguments, then stops it. The result is the arguments.
func runUntilArguments(t *testing.T, ctx context.Context, s *Server, session history.Session, run *agent.Launch, arguments string) string {
	t.Helper()
	runContext, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := agent.Run(runContext, s.store, session, *run, make(chan agent.Control), func(history.Event) ([]byte, error) { return nil, nil })
		done <- err
	}()
	var got []byte
	var err error
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got, err = os.ReadFile(arguments); err == nil {
			break
		}
	}
	stop()
	if runErr := <-done; runErr != nil {
		t.Fatal(runErr)
	}
	if err != nil {
		t.Fatalf("the stand-in program did not run: %v", err)
	}
	return string(got)
}

// A view saves a later draft after the start named its message, for example during the
// checkout of a worktree. The agent still gets the message of the start, and the editor
// keeps the later draft.
func TestStartKeepsADraftThatAnotherViewSavedLater(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Two views project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, arguments := standInClaude(t, s)
	draft, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.composer(draft.ID, &protocol.Draft{Text: "Message of the start", Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80}, false)
	if err != nil {
		t.Fatal(err)
	}
	later, err := s.composer(draft.ID, &protocol.Draft{Revision: state.Draft.Revision, Text: "Draft of the second view", Attachments: []int64{}})
	if err != nil || later.Rejected {
		t.Fatalf("the save of the second view: %+v, %v", later, err)
	}
	if got, want := runUntilArguments(t, ctx, s, session, run, arguments), "--\x00Message of the start\x00"; got != want {
		t.Fatalf("the agent got %q, want %q", got, want)
	}
	page, err := s.sentMessages(draft.ID, 0)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "Message of the start" || !page.Messages[0].Confirmed {
		t.Fatalf("sent messages: %+v, %v", page, err)
	}
	if page.Messages[0].Revision <= later.Draft.Revision {
		t.Fatalf("the send %d does not follow the later draft %d", page.Messages[0].Revision, later.Draft.Revision)
	}
	if latest, err := s.composer(draft.ID, nil); err != nil || latest.Draft.Text != "Draft of the second view" || latest.Draft.Pending {
		t.Fatalf("the draft after the start: %+v, %v", latest.Draft, err)
	}
}

// A message with a terminal control character does not start the session. The message
// editor refuses the same characters before a send.
func TestStartRefusesAControlCharacterInTheMessage(t *testing.T) {
	s, _ := composerServer(t)
	project, err := s.addProject("Control project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	standInClaude(t, s)
	draft, err := s.prepareProject(context.Background(), project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	base := int64(0)
	// The escape character, the delete character, and the C1 control sequence introducer.
	for _, text := range []string{"Clear \x1b[2J", "Delete \x7f", "Introducer \u009b31m"} {
		state, err := s.composer(draft.ID, &protocol.Draft{Revision: base, Text: text, Attachments: []int64{}})
		if err != nil {
			t.Fatal(err)
		}
		base = state.Draft.Revision
		if _, _, err = s.launchPrepared(context.Background(), draft.ID, draft.Preparation.Revision, base, protocol.Size{Rows: 24, Cols: 80}, false); err == nil || !strings.Contains(err.Error(), "terminal control character") {
			t.Fatalf("a start with %q: %v", text, err)
		}
	}
	if current, err := s.store.Session(draft.ID); err != nil || current.Preparation.State != "draft" {
		t.Fatalf("the draft after the rejected starts: %+v, %v", current.Preparation, err)
	}
}

// A view unlocks the pending draft of a start and saves its own draft while the command
// goes to the PTY. That newest draft stays. The server does not clear it, and it does
// not save an earlier draft of another view over it.
func TestStartKeepsTheNewestDraftOfAView(t *testing.T) {
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Unlock project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	standInClaude(t, s)
	save := func(sid history.SessionID, draft protocol.Draft) protocol.Draft {
		t.Helper()
		draft.Attachments = []int64{}
		state, err := s.composer(sid, &draft)
		if err != nil || state.Rejected {
			t.Fatalf("the save of %q: %+v, %v", draft.Text, state, err)
		}
		return state.Draft
	}
	launch := func() (history.Session, *agent.Launch) {
		t.Helper()
		draft, err := s.prepareProject(ctx, project.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		message := save(draft.ID, protocol.Draft{Text: "Message of the start"})
		session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, message.Revision, protocol.Size{Rows: 24, Cols: 80}, false)
		if err != nil {
			t.Fatal(err)
		}
		// A second view saves its draft before the terminal starts.
		save(draft.ID, protocol.Draft{Revision: message.Revision, Text: "Draft of the second view"})
		return session, run
	}
	latest := func(sid history.SessionID) protocol.Draft {
		t.Helper()
		state, err := s.composer(sid, nil)
		if err != nil {
			t.Fatal(err)
		}
		return state.Draft
	}

	// The view unlocks and edits between the pending draft and the end of the write.
	session, run := launch()
	if err = run.Before(); err != nil {
		t.Fatal(err)
	}
	pending := latest(session.ID)
	if !pending.Pending || pending.Text != "Message of the start" {
		t.Fatalf("the pending draft: %+v", pending)
	}
	unlocked := save(session.ID, protocol.Draft{Revision: pending.Revision, Text: pending.Text})
	save(session.ID, protocol.Draft{Revision: unlocked.Revision, Text: "Newest edit"})
	run.After(nil)
	if got := latest(session.ID); got.Text != "Newest edit" || got.Pending {
		t.Fatalf("the draft after an unlock during the write: %+v", got)
	}
	// The agent got the message, so the session has its title event.
	if claimed, err := s.store.ClaimTitle(session.ID, pending.Revision, "", false); err != nil || claimed {
		t.Fatalf("the start did not record the title event: %v, %v", claimed, err)
	}

	// Without such an edit, the draft of the second view is the latest draft again.
	session, run = launch()
	if err = run.Before(); err != nil {
		t.Fatal(err)
	}
	run.After(nil)
	if got := latest(session.ID); got.Text != "Draft of the second view" || got.Pending {
		t.Fatalf("the draft after the start: %+v", got)
	}
	if page, err := s.sentMessages(session.ID, 0); err != nil || len(page.Messages) != 1 || !page.Messages[0].Confirmed {
		t.Fatalf("sent messages: %+v, %v", page, err)
	}
}

// A new terminal in an ended session can pass the message of the editor in its startup
// command, as a start of a draft does. The start event records the choices, and the view
// offers the handoff prompt only until the draft changes after the end of a terminal.
func TestContinuePassesTheMessageAndRecordsTheChoices(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	s, _ := composerServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	t.Cleanup(func() { cancel(); s.jobs.Wait() })
	project, err := s.addProject("Continue project", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program, arguments := standInClaude(t, s)
	draft, err := s.prepareProject(ctx, project.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	size := protocol.Size{Rows: 24, Cols: 80}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, 0, size, false)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Offer {
		t.Fatalf("a live terminal offers the handoff prompt: %+v, %v", info, err)
	}
	runUntilArguments(t, ctx, s, session, run, arguments)
	if err = os.Remove(arguments); err != nil {
		t.Fatal(err)
	}
	if info, err := s.handoffInfo(draft.ID); err != nil || !info.Offer {
		t.Fatalf("an ended terminal does not offer the handoff prompt: %+v, %v", info, err)
	}
	handoff := s.handoff(session)
	message := handoff.Prompt + "\n\nRun the tests."
	state, err := s.composer(draft.ID, &protocol.Draft{Text: message, Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := s.handoffInfo(draft.ID); err != nil || info.Offer {
		t.Fatalf("a changed draft still offers the handoff prompt: %+v, %v", info, err)
	}
	stored, err := s.store.Session(draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	request := &protocol.Continue{Session: draft.ID, LatestRun: stored.Run.ID, Tool: settings.DefaultTool, Model: "opus", Message: state.Draft.Revision, Size: size}
	stale := *request
	stale.Message++
	if _, _, err = s.prepareContinue(&stale, false); err == nil || !strings.Contains(err.Error(), "message changed") {
		t.Fatalf("a new terminal with a stale message: %v", err)
	}
	session, run, err = s.prepareContinue(request, false)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.info.DataDir, firstMessageDirectory, string(draft.ID)+".txt")
	if want := program + ` --model opus -- "$(cat '` + file + `')"`; run.Command != want {
		t.Fatalf("startup command %q, want %q", run.Command, want)
	}
	if got, want := runUntilArguments(t, ctx, s, session, run, arguments), "--model\x00opus\x00--\x00"+message+"\x00"; got != want {
		t.Fatalf("the agent got %q, want %q", got, want)
	}
	if latest, err := s.composer(draft.ID, nil); err != nil || latest.Draft.Text != "" || latest.Draft.Pending {
		t.Fatalf("the draft after the start: %+v, %v", latest.Draft, err)
	}
	terminals, err := s.terminals(draft.ID)
	if err != nil || len(terminals) != 2 || terminals[1].Choices == nil || *terminals[1].Choices != (history.Choices{Model: "opus"}) {
		t.Fatalf("the terminals do not have the choices: %+v, %v", terminals, err)
	}
	// The first terminal recorded the choices of its draft.
	if terminals[0].Choices == nil || *terminals[0].Choices != (history.Choices{Model: draft.Preparation.Model, Effort: draft.Preparation.Effort, Permission: draft.Preparation.Permission}) {
		t.Fatalf("the first terminal: %+v", terminals[0].Choices)
	}
}
