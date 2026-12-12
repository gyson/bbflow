package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

func sideView(t *testing.T, operation string, id history.SessionID) *sessionView {
	t.Helper()
	return openSessionView(t, sideRequest(operation, id))
}

func (c *sessionView) shellID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shell
}

// noSide checks that the session has no live side terminal.
func noSide(t *testing.T, id history.SessionID) {
	t.Helper()
	view := sideView(t, "side-terminal-resume", id)
	select {
	case m := <-view.done:
		if m.Type != "history-end" {
			t.Fatalf("resume without a side terminal = %+v", m)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("resume without a side terminal did not end")
	}
}

func TestSideTerminalIsSeparateFromTheSession(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	startTestServer(t, dataDir)
	store := archive(t, dataDir)
	workspace := t.TempDir()
	canonical, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	main := newShell(t, workspace, "side fixture")
	id := sessionInfos(t, 10)[0].ID
	noSide(t, id)

	// Open starts a shell in the session workspace. The session terminal is not changed.
	side := sideView(t, "side-terminal-open", id)
	waitFor(t, func() bool { return strings.Contains(side.text(), "BBFLOW_SHELL_PROMPT> ") })
	// A long path wraps on the screen. Compare it in the shell.
	if _, err = side.Write([]byte("[ \"$(pwd -P)\" = '" + canonical + "' ] && echo IN-\"WORKSPACE\"; echo \"SIDE-$BBFLOW_SESSION\"\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return strings.Contains(side.text(), "IN-WORKSPACE") && strings.Contains(side.text(), "SIDE-"+string(id))
	})
	if strings.Contains(main.text(), "SIDE-") {
		t.Fatal("side terminal output reached the session terminal")
	}
	if side.status() != "" {
		t.Fatalf("side terminal sent session statuses: %s", side.status())
	}
	if info := sessionInfos(t, 10)[0]; info.Viewers != 1 {
		t.Fatalf("side terminal views count as session viewers: %+v", info)
	}
	events, err := recordedEvents(t, store, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if bytes.Contains(event.Data, []byte("SIDE-")) || bytes.Contains(event.Data, []byte("WORKSPACE")) {
			t.Fatalf("archive recorded side terminal %s event: %q", event.Kind, event.Data)
		}
	}

	// A second open joins the same shell. A closed view leaves the shell running.
	second := sideView(t, "side-terminal-open", id)
	waitFor(t, func() bool { return strings.Contains(second.text(), "SIDE-"+string(id)) })
	side.Close()
	second.Close()
	resumed := sideView(t, "side-terminal-resume", id)
	waitFor(t, func() bool { return strings.Contains(resumed.text(), "SIDE-"+string(id)) })

	// Stop session ends the session terminal only.
	stopTestSession(t, id)
	main.wait(t, 129)
	if _, err = resumed.Write([]byte("echo after-$((40+2))\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(resumed.text(), "after-42") })

	// Stop ends the shell for every view.
	result, err := client.Call(testTarget(t), rpc.WorkspaceServiceClient.SideTerminalStop, &pb.SideTerminalStopRequest{Session: string(id)})
	if err != nil || !result.Stopped {
		t.Fatalf("stop = %v, %v", result, err)
	}
	resumed.wait(t, 129)
	noSide(t, id)
	if result, err = client.Call(testTarget(t), rpc.WorkspaceServiceClient.SideTerminalStop, &pb.SideTerminalStopRequest{Session: string(id)}); err != nil || result.Stopped {
		t.Fatalf("second stop = %v, %v", result, err)
	}

	// A request for an ended shell does not join or stop the next shell.
	first := resumed.shellID()
	exiting := sideView(t, "side-terminal-open", id)
	waitFor(t, func() bool { return strings.Contains(exiting.text(), "BBFLOW_SHELL_PROMPT> ") })
	if first == "" || exiting.shellID() == "" || exiting.shellID() == first {
		t.Fatalf("shell IDs = %q, then %q", first, exiting.shellID())
	}
	stale := openSessionView(t, &pb.Control{Body: &pb.Control_SideTerminalResume{SideTerminalResume: &pb.Side{Session: string(id), Shell: first, Size: protocol.WireSize(protocol.Size{Rows: 24, Cols: 80})}}})
	select {
	case m := <-stale.done:
		if m.Type != "history-end" {
			t.Fatalf("resume of an ended shell = %+v", m)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("resume of an ended shell did not end")
	}
	if result, err = client.Call(testTarget(t), rpc.WorkspaceServiceClient.SideTerminalStop, &pb.SideTerminalStopRequest{Session: string(id), Shell: first}); err != nil || result.Stopped {
		t.Fatalf("stop of an ended shell = %v, %v", result, err)
	}
	current := openSessionView(t, &pb.Control{Body: &pb.Control_SideTerminalResume{SideTerminalResume: &pb.Side{Session: string(id), Shell: exiting.shellID(), Size: protocol.WireSize(protocol.Size{Rows: 24, Cols: 80})}}})
	waitFor(t, func() bool { return strings.Contains(current.text(), "BBFLOW_SHELL_PROMPT> ") })

	// A shell that exits ends the side terminal.
	if _, err = exiting.Write([]byte("exit 3\r")); err != nil {
		t.Fatal(err)
	}
	exiting.wait(t, 3)
	noSide(t, id)

	// Archive stops the side terminal. An archived session cannot open one.
	archived := sideView(t, "side-terminal-open", id)
	waitFor(t, func() bool { return strings.Contains(archived.text(), "BBFLOW_SHELL_PROMPT> ") })
	if _, err = client.Call(testTarget(t), rpc.WorkspaceServiceClient.SessionArchive, &pb.SessionArchiveRequest{Session: string(id), Archived: true}); err != nil {
		t.Fatal(err)
	}
	archived.wait(t, 129)
	refused := sideView(t, "side-terminal-open", id)
	select {
	case m := <-refused.done:
		if m.Type != "error" || !strings.Contains(m.Error, "restore the session") {
			t.Fatalf("archived open = %+v", m)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("archived open did not fail")
	}
	if events, err = recordedEvents(t, store, id); err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if bytes.Contains(event.Data, []byte("after-")) || bytes.Contains(event.Data, []byte("exit 3")) {
			t.Fatalf("archive recorded side terminal %s event: %q", event.Kind, event.Data)
		}
	}
}

// A side terminal takes the size of each view that joins it, unlike a session terminal.
// A web view counts the size of its request as sent, so it would not ask for it again.
func TestSideTerminalTakesTheSizeOfAJoiningView(t *testing.T) {
	t.Parallel()
	startTestServer(t, t.TempDir())
	newShell(t, t.TempDir(), "side size fixture")
	id := sessionInfos(t, 10)[0].ID
	first := sideView(t, "side-terminal-open", id)
	waitFor(t, func() bool { return strings.Contains(first.text(), "BBFLOW_SHELL_PROMPT> ") })
	second := openSessionView(t, &pb.Control{Body: &pb.Control_SideTerminalResume{SideTerminalResume: &pb.Side{Session: string(id), Size: protocol.WireSize(protocol.Size{Rows: 30, Cols: 100})}}})
	waitFor(t, func() bool { return strings.Contains(second.text(), "BBFLOW_SHELL_PROMPT> ") })
	if _, err := second.Write([]byte("echo SIZE-$(stty size | tr ' ' x)\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(second.text(), "SIZE-30x100") })
	if _, err := client.Call(testTarget(t), rpc.WorkspaceServiceClient.SideTerminalStop, &pb.SideTerminalStopRequest{Session: string(id)}); err != nil {
		t.Fatal(err)
	}
	stopTestSession(t, id)
}

func TestSideTerminalNeedsAStartedSession(t *testing.T) {
	t.Parallel()
	startTestServer(t, t.TempDir())
	request := shellStartRequest(t, t.TempDir(), "draft", protocol.Size{Rows: 24, Cols: 80})
	refused := sideView(t, "side-terminal-open", history.SessionID(request.GetSessionStart().Session))
	select {
	case m := <-refused.done:
		if m.Type != "error" || !strings.Contains(m.Error, "start the session") {
			t.Fatalf("draft open = %+v", m)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("draft open did not fail")
	}
	missing := sideView(t, "side-terminal-resume", "missing")
	select {
	case m := <-missing.done:
		if m.Type != "error" {
			t.Fatalf("missing session resume = %+v", m)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("missing session resume did not fail")
	}
}

func sideRequest(operation string, id history.SessionID) *pb.Control {
	side := &pb.Side{Session: string(id), Size: &pb.Size{Rows: 24, Cols: 80}}
	switch operation {
	case "side-terminal-open":
		return &pb.Control{Body: &pb.Control_SideTerminalOpen{SideTerminalOpen: side}}
	case "side-terminal-resume":
		return &pb.Control{Body: &pb.Control_SideTerminalResume{SideTerminalResume: side}}
	default:
		panic(operation)
	}
}
