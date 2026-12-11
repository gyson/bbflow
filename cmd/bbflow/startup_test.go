package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bbflow/internal/client"
	"bbflow/internal/history"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// A plugin with startup steps starts its CLI in a real server. The CLI asks for a ticket
// and then reads a message at its prompt. The steps type both, each view gets the state
// of the steps, and the message is a confirmed send. A second terminal gets input of a
// view before the prompt of the CLI, so its steps stop, and the message stays a draft.
// Each send writes its Enter alone.
func TestStartupStepsTypeValuesInARealServer(t *testing.T) {
	directory, workspace := t.TempDir(), t.TempDir()
	startTestServer(t, directory)
	target := client.Target{Dir: directory}
	rpc := func(request protocol.Request, result any) {
		t.Helper()
		data, err := target.Call(request)
		if err != nil {
			t.Fatal(request.Operation, err)
		}
		if result != nil {
			if err = json.Unmarshal(data, result); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The CLI writes its variable, its ticket, and its message to a file. Its mode comes
	// from session.env. It waits first when a file with the name of its ticket exists.
	bin := t.TempDir()
	program, output := filepath.Join(bin, "steps-cli"), filepath.Join(bin, "output")
	script := `#!/bin/sh
printf 'Ticket ID (required): '
read ticket
printf 'Tracking ticket: %s\n' "$ticket"
if [ -e ` + bin + `/slow ]; then sleep 2; fi
printf '> Type your message\n'
read message
printf '%s\n%s\n%s\n' "$STEPS_MODE" "$ticket" "$message" > ` + output + `.new
mv ` + output + `.new ` + output + `
sleep 60
`
	if err := os.WriteFile(program, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"apiVersion":2,"id":"test/steps","name":"Steps","program":"` + program + `",` +
		`"inputs":[{"id":"ticket","label":"Ticket"}],"terminal":{"env":{"STEPS_MODE":"on"},"startup":[` +
		`{"expect":"Ticket ID \\(required\\):","send":"{input.ticket}","confirm":"Tracking ticket: {input.ticket}\\s"},` +
		`{"expect":"> Type your message","send":"{message}"}]}}`
	var added protocol.PluginAddResult
	rpc(protocol.Request{Operation: "plugin-add", Enable: true, Plugin: json.RawMessage(manifest)}, &added)
	tool := ""
	for _, saved := range added.Settings.Tools {
		if saved.Type == "test/steps" {
			tool = saved.ID
		}
	}
	settings := added.Settings
	settings.DefaultTool, settings.Worktree = tool, false
	rpc(protocol.Request{Operation: "settings-save", Settings: &settings}, nil)
	var project history.Project
	rpc(protocol.Request{Operation: "project-add", Workspace: workspace}, &project)
	var session history.Session
	rpc(protocol.Request{Operation: "project-draft", Project: project.ID}, &session)
	inputs := map[plugin.InputID]string{"ticket": "ABC-1"}
	rpc(protocol.Request{Operation: "session-config", Session: session.ID, Name: "Steps", Preparation: &protocol.PreparationConfig{
		Revision: session.Preparation.Revision, ToolID: tool, Base: "HEAD", Inputs: inputs,
	}}, &session)
	var draft protocol.Composer
	rpc(protocol.Request{Operation: "composer-draft", Session: session.ID, Draft: &protocol.Draft{Text: "Hello from the editor", Attachments: []int64{}}}, &draft)
	size := protocol.Size{Rows: 24, Cols: 80}
	first := openSessionView(t, protocol.Request{Operation: "session-start", Session: session.ID, Revision: session.Preparation.Revision, Message: draft.Draft.Revision, Size: size})
	// A view gets the latest state at its status check. This CLI shows its prompts at
	// once, so the steps can end before the view gets the waiting state.
	const waiting = "waiting: bbflow sends the message when Steps shows its prompt."
	waitFor(t, func() bool { return strings.HasSuffix(first.startup(), "done: ") })
	if got := first.startup(); got != "done: " && got != waiting+"\ndone: " {
		t.Fatalf("startup messages %q", got)
	}
	waitFor(t, func() bool { _, err := os.Stat(output); return err == nil })
	if data, err := os.ReadFile(output); err != nil || string(data) != "on\nABC-1\nHello from the editor\n" {
		t.Fatalf("the CLI got %q, %v", data, err)
	}
	var sent protocol.SentPage
	rpc(protocol.Request{Operation: "composer-sent", Session: session.ID}, &sent)
	if len(sent.Messages) != 1 || sent.Messages[0].Text != "Hello from the editor" || !sent.Messages[0].Confirmed {
		t.Fatalf("sent messages: %+v", sent.Messages)
	}
	// A view that joins after the steps ended gets no report of them.
	late := resumeView(t, session.ID)
	waitFor(t, func() bool { return strings.Contains(late.text(), "Tracking ticket: ABC-1") })
	if got := late.startup(); got != "" {
		t.Fatalf("a late view got the startup messages %q", got)
	}
	stopTestSession(t, session.ID)
	first.wait(t, 129)

	// The second terminal gets a key of a view while the CLI waits. The steps stop, and
	// the message stays in the editor.
	if err := os.WriteFile(filepath.Join(bin, "slow"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(output); err != nil {
		t.Fatal(err)
	}
	// The next draft follows the clear draft of the first send.
	rpc(protocol.Request{Operation: "composer-draft", Session: session.ID}, &draft)
	rpc(protocol.Request{Operation: "composer-draft", Session: session.ID, Draft: &protocol.Draft{Revision: draft.Draft.Revision, Text: "Second message", Attachments: []int64{}}}, &draft)
	var current history.Session
	rpc(protocol.Request{Operation: "session-config", Session: session.ID}, &current)
	// The startup command goes to the shell in one write. Each line of a step writes its
	// Enter alone.
	written := func(run history.RunID) []string {
		t.Helper()
		var query history.QueryResult
		rpc(protocol.Request{Operation: "query", SQL: fmt.Sprintf("SELECT CAST(data AS TEXT) FROM %s WHERE kind='input' AND run_id='%s' ORDER BY seq", recording(session.ID), run)}, &query)
		var texts []string
		for _, row := range query.Rows {
			texts = append(texts, row[0].(string))
		}
		return texts
	}
	if got := written(current.Run.ID); len(got) != 5 || !strings.HasSuffix(got[0], "\r") || strings.Join(got[1:], "|") != "ABC-1|\r|Hello from the editor|\r" {
		t.Fatalf("inputs of the first terminal %q", got)
	}
	second := openSessionView(t, protocol.Request{Operation: "session-continue", Session: session.ID, LatestRun: current.Run.ID, Tool: tool, Inputs: inputs, Message: draft.Draft.Revision, Size: size})
	// The CLI waits two seconds before its prompt, so the view gets the waiting state.
	waitFor(t, func() bool {
		return strings.Contains(second.text(), "Tracking ticket: ABC-1") && second.startup() == waiting
	})
	if _, err := second.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(second.startup(), "stopped: ") })
	if want := waiting + "\nstopped: bbflow stopped the startup input for Steps, because a view sent input. bbflow did not send the message."; second.startup() != want {
		t.Fatalf("startup messages %q, want %q", second.startup(), want)
	}
	waitFor(t, func() bool { return strings.Contains(second.text(), "> Type your message") })
	var latest protocol.Composer
	rpc(protocol.Request{Operation: "composer-draft", Session: session.ID}, &latest)
	if latest.Draft.Text != "Second message" || latest.Draft.Pending {
		t.Fatalf("the draft after the stop: %+v", latest.Draft)
	}
	if _, err := os.Stat(output); err == nil {
		t.Fatal("the CLI got a message after the stop")
	}
	// A send of the message editor writes its Enter alone. A key of a view stays one write.
	if err := second.conn.Send(protocol.Message{Type: "input", Data: []byte("Late message\r"), ID: "draft-1"}); err != nil {
		t.Fatal(err)
	}
	rpc(protocol.Request{Operation: "session-config", Session: session.ID}, &current)
	waitFor(t, func() bool { got := written(current.Run.ID); return len(got) > 0 && got[len(got)-1] == "\r" })
	if got := written(current.Run.ID); len(got) != 6 || strings.Join(got[1:], "|") != "ABC-1|\r|x|Late message|\r" {
		t.Fatalf("inputs of the second terminal %q", got)
	}
	stopTestSession(t, session.ID)
	second.wait(t, 129)
}
