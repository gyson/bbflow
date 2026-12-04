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
	"bbflow/internal/models"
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
	// The program of the built-in Claude Code tool writes its arguments to a file.
	bin := t.TempDir()
	program, arguments := filepath.Join(bin, "claude"), filepath.Join(bin, "arguments")
	script := "#!/bin/sh\nfor argument in \"$@\"; do printf '%s\\0' \"$argument\"; done > " + arguments + ".new\nmv " + arguments + ".new " + arguments + "\n"
	if err = os.WriteFile(program, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	for i := range settings.Tools {
		if tool := &settings.Tools[i]; tool.Type == models.Claude {
			tool.Enabled, tool.Path = true, program
			settings.DefaultTool = tool.ID
		}
	}
	if _, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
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
	if _, _, err = s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision+1, size); err == nil || !strings.Contains(err.Error(), "message changed") {
		t.Fatalf("a start with a stale message: %v", err)
	}
	session, run, err := s.launchPrepared(ctx, draft.ID, draft.Preparation.Revision, state.Draft.Revision, size)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.info.DataDir, firstMessageDirectory, draft.ID+".txt")
	if want := program + ` -- "$(cat '` + file + `')"`; run.Command != want {
		t.Fatalf("startup command %q, want %q", run.Command, want)
	}
	// The draft is not pending before the run starts.
	if page, err := s.sentMessages(draft.ID, 0); err != nil || len(page.Messages) != 0 {
		t.Fatalf("sent messages before the run: %+v, %v", page, err)
	}
	runContext, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := agent.Run(runContext, s.store, session, *run, make(chan agent.Control), func(history.Event) ([]byte, error) { return nil, nil })
		done <- err
	}()
	var got []byte
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got, err = os.ReadFile(arguments); err == nil {
			break
		}
	}
	stop()
	if runErr := <-done; runErr != nil {
		t.Fatal(runErr)
	}
	if want := "--\x00" + message + "\x00"; string(got) != want {
		t.Fatalf("the agent got %q, want %q (%v)", got, want, err)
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
	if _, _, err = s.launchPrepared(context.Background(), draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80}); err == nil || !strings.Contains(err.Error(), "takes no first message") {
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
		if tool := &settings.Tools[i]; tool.Type == models.Claude {
			if tool.FirstMessage != models.FirstArgument {
				t.Fatalf("the default of a built-in tool: %q", tool.FirstMessage)
			}
			tool.Enabled, tool.FirstMessage = true, models.FirstManual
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
	if draft.Preparation.ToolType != models.Claude {
		t.Fatalf("the tool of the draft: %+v", draft.Preparation)
	}
	state, err := s.composer(draft.ID, &protocol.Draft{Text: "Hello", Attachments: []int64{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.launchPrepared(context.Background(), draft.ID, draft.Preparation.Revision, state.Draft.Revision, protocol.Size{Rows: 24, Cols: 80}); err == nil || !strings.Contains(err.Error(), "in the message editor") {
		t.Fatalf("a start with a message for a tool that keeps it in the editor: %v", err)
	}
	if current, err := s.store.Session(draft.ID); err != nil || current.Preparation.State != "draft" {
		t.Fatalf("the draft after a rejected start: %+v, %v", current.Preparation, err)
	}
}
