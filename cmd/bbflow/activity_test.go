package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
	"bbflow/internal/gen/bridge"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"bbflow/internal/testview"
)

// Views, size changes, and output do not move a session in the session list. Input does.
func TestOnlyInputMovesASession(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	startTestServer(t, directory)
	store := archive(t, directory)
	trigger := filepath.Join(t.TempDir(), "emit")
	first := launchAgent(t, t.TempDir(), "activity", trigger)
	waitFor(t, func() bool { return strings.Contains(first.text(), "READY") })
	firstID := sessionInfos(t, 10)[0].ID
	first.Close()
	waitFor(t, func() bool { return sessionInfos(t, 10)[0].Viewers == 0 })
	second := newShell(t, t.TempDir(), "more recent")
	before := settledInfos(t)
	if len(before) != 2 || before[0].ID == firstID {
		t.Fatalf("newer shell is not first: %+v", before)
	}
	resumed := resumeView(t, firstID)
	waitFor(t, func() bool { return strings.Contains(resumed.text(), "READY") })
	// An unchanged viewport must remain display-only.
	if err := resumed.conn.Send(testview.Resize(protocol.Size{Rows: 24, Cols: 80})); err != nil {
		t.Fatal(err)
	}
	// Allow the runtime to process controls and any accidental SIGWINCH output.
	time.Sleep(250 * time.Millisecond)
	after := sessionInfos(t, 10)
	if len(after) != len(before) {
		t.Fatalf("viewing changed session count: %+v", after)
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Updated != before[i].Updated {
			t.Fatalf("viewing changed the order: before=%+v after=%+v", before, after)
		}
	}
	events, err := recordedEvents(t, store, firstID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "resize" {
			t.Fatal("same-size reattachment recorded a resize")
		}
	}
	// A real dimension change still reaches the PTY and notifies the application.
	if err = resumed.conn.Send(testview.Resize(protocol.Size{Rows: 30, Cols: 100})); err != nil {
		t.Fatal(err)
	}
	// The redraw after a size change is a quiet event. The server marks the output quiet
	// just after it records the output.
	waitFor(t, func() bool {
		result, err := store.Query(context.Background(), "SELECT count(*) FROM "+recording(firstID)+" WHERE kind='output' AND quiet=1 AND instr(CAST(data AS TEXT),'RESIZED=30x100')>0")
		return err == nil && result.Rows[0][0] == int64(1)
	})
	if sessionInfos(t, 10)[0].ID == firstID {
		t.Fatal("the redraw after a size change promoted the first session")
	}
	events, err = recordedEvents(t, store, firstID)
	if err != nil {
		t.Fatal(err)
	}
	resizes := 0
	for _, event := range events {
		if event.Kind == "resize" {
			resizes++
		}
	}
	if resizes != 1 {
		t.Fatalf("recorded %d resizes; want one actual size change", resizes)
	}
	resumed.Close()
	waitFor(t, func() bool {
		for _, info := range sessionInfos(t, 10) {
			if info.ID == firstID {
				return info.Viewers == 0
			}
		}
		return false
	})
	if _, err = second.Write([]byte("printf 'newer-%s\\n' activity\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(second.text(), "newer-activity") })
	if sessionInfos(t, 10)[0].ID == firstID {
		t.Fatal("terminal interaction did not promote the second session")
	}
	// Output after the 300 milliseconds of the size change is application output. It does
	// not move the session, also after the screen stays the same for one second.
	time.Sleep(400 * time.Millisecond)
	if err = os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(recordedOutput(t, store, firstID), "BACKGROUND_ACTIVITY") })
	time.Sleep(1500 * time.Millisecond)
	if sessionInfos(t, 10)[0].ID == firstID {
		t.Fatal("detached output promoted the first session")
	}
	typed := resumeView(t, firstID)
	waitFor(t, func() bool { return strings.Contains(typed.text(), "READY") })
	if _, err = typed.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return sessionInfos(t, 10)[0].ID == firstID })
}

// Stop session and Stop family end terminals. The end of a terminal is not a recency
// event, so the stopped sessions keep their places and their update times.
func TestStopDoesNotMoveSessions(t *testing.T) {
	t.Parallel()
	startTestServer(t, t.TempDir())
	target := testTarget(t)
	newShell(t, t.TempDir(), "Parent")
	parent := sessionInfos(t, 10)[0].ID
	data, err := client.Call(target, rpc.WorkspaceServiceClient.ProjectDraft, &pb.ProjectDraftRequest{Parent: string(parent)})
	if err != nil {
		t.Fatalf("sub-session draft: %s %v", data, err)
	}
	child := bridge.FromSessionDetail(data).Session
	view := openSessionView(t, &pb.Control{Body: &pb.Control_SessionStart{SessionStart: &pb.Start{Session: string(child.ID), Revision: child.Preparation.Revision, Size: protocol.WireSize(protocol.Size{Rows: 24, Cols: 80})}}})
	waitFor(t, func() bool { return strings.Contains(view.text(), "BBFLOW_SHELL_PROMPT> ") })
	newShell(t, t.TempDir(), "Single")
	single := sessionInfos(t, 10)[0].ID
	newShell(t, t.TempDir(), "Newest")
	before := settledInfos(t)
	if len(before) != 4 || before[0].ID == single || before[0].ID == parent {
		t.Fatalf("wrong order before the stops: %+v", before)
	}
	stopTestSession(t, single)
	if output, err := client.Call(target, rpc.WorkspaceServiceClient.SessionStop, &pb.SessionStopRequest{Session: string(parent), Members: &pb.Family{Ids: []string{string(parent), string(child.ID)}}}); err != nil {
		t.Fatalf("stop family: %s %v", output, err)
	}
	after := sessionInfos(t, 10)
	stopped := map[history.SessionID]bool{single: true, parent: true, child.ID: true}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Updated != before[i].Updated {
			t.Fatalf("a stop changed the order: before=%+v after=%+v", before, after)
		}
		if stopped[after[i].ID] && after[i].Status != "ended" {
			t.Fatalf("session %s did not stop: %+v", after[i].ID, after[i])
		}
	}
}

func TestSessionStatusFollowsApplicationOutput(t *testing.T) {
	t.Parallel()
	startTestServer(t, t.TempDir())
	trigger := filepath.Join(t.TempDir(), "emit")
	view := launchAgent(t, t.TempDir(), "activity", trigger)
	waitFor(t, func() bool { return strings.Contains(view.text(), "READY") })
	listed := func() protocol.SessionStatus { return sessionInfos(t, 10)[0].Status }
	// The fixture writes no more output. The session becomes idle without a view action.
	waitFor(t, func() bool { return listed() == "idle" && view.status() == "running,idle" })
	id := sessionInfos(t, 10)[0].ID
	watch := watchStatuses(t)
	// The terminal echoes typed input. This echo is not application activity.
	if _, err := view.Write([]byte("typed")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(view.text(), "typed") })
	time.Sleep(500 * time.Millisecond)
	if got := listed(); got != "idle" {
		t.Fatalf("typed input changed the status to %s", got)
	}
	// Output without a view action is application activity.
	if err := os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return listed() == "running" && view.status() == "running,idle,running" })
	waitFor(t, func() bool { return listed() == "idle" && view.status() == "running,idle,running,idle" })
	// A view that joins later gets the current status.
	second := resumeView(t, id)
	waitFor(t, func() bool { return second.status() == "idle" })
	// A status watch gets each change without a view of the session.
	waitFor(t, func() bool { return watch.of(id) == "idle,running,idle" })
	stopTestSession(t, id)
	if got := listed(); got != "ended" {
		t.Fatalf("a stopped session has status %s", got)
	}
	// A session whose terminal ended is absent from the watch.
	waitFor(t, func() bool { return watch.of(id) == "idle,running,idle,absent" })
}

// An agent CLI that waits for input can write output that changes nothing on the screen.
// The session becomes idle anyway. That output and a focus report of a view are quiet
// events. Like other output, they do not move the session in the session list.
func TestOutputThatChangesNothingKeepsTheSessionIdle(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	startTestServer(t, directory)
	store := archive(t, directory)
	trigger := filepath.Join(t.TempDir(), "emit")
	view := launchAgent(t, t.TempDir(), "waiting", trigger)
	waitFor(t, func() bool { return strings.Contains(view.text(), "READY") })
	id := sessionInfos(t, 10)[0].ID
	status := func() string {
		for _, info := range sessionInfos(t, 10) {
			if info.ID == id {
				return string(info.Status)
			}
		}
		return "absent"
	}
	// quiet counts the recorded events of the session of a kind and a quiet flag.
	quiet := func(kind string, flag int) int64 {
		result, err := store.Query(context.Background(), fmt.Sprintf("SELECT count(*) FROM %s WHERE kind='%s' AND quiet=%d", recording(id), kind, flag))
		if err != nil {
			t.Fatal(err)
		}
		return result.Rows[0][0].(int64)
	}
	waitFor(t, func() bool { return status() == "idle" })
	newShell(t, t.TempDir(), "newer")
	before := settledInfos(t)
	if len(before) != 2 || before[0].ID == id {
		t.Fatalf("the newer shell is not first: %+v", before)
	}
	// The view shows the frame that turns focus reports on, so the server accepts the
	// report.
	if err := view.conn.Send(testview.Input(&pb.Keystrokes{Report: true, Data: []byte("\x1b[I")})); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return quiet("input", 1) == 1 })
	frames := quiet("output", 1)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if infos := sessionInfos(t, 10); infos[0].ID == id {
			t.Fatalf("a frame that changes nothing promoted the session: %+v", infos)
		}
	}
	if got := quiet("output", 1); got < frames+20 {
		t.Fatalf("the fixture wrote %d quiet frames in 3 seconds", got-frames)
	}
	after := sessionInfos(t, 10)
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Updated != before[i].Updated {
			t.Fatalf("quiet events changed the order: before=%+v after=%+v", before, after)
		}
	}
	if got := status(); got != "idle" {
		t.Fatalf("output that changes nothing gave the status %s", got)
	}
	// Output that changes the screen is application output. It changes the status, not the
	// order.
	if err := os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return status() == "running" })
	if infos := sessionInfos(t, 10); infos[0].ID == id {
		t.Fatalf("application output promoted the session: %+v", infos)
	}
}

// A view that reconnects sends its size again. The runtime ignores an unchanged size, so
// the application does not redraw. The output that follows is application activity.
func TestUnchangedResizeDoesNotHideApplicationOutput(t *testing.T) {
	t.Parallel()
	startTestServer(t, t.TempDir())
	trigger := filepath.Join(t.TempDir(), "emit")
	view := launchAgent(t, t.TempDir(), "activity", trigger)
	waitFor(t, func() bool { return strings.Contains(view.text(), "READY") })
	listed := func() protocol.SessionStatus { return sessionInfos(t, 10)[0].Status }
	waitFor(t, func() bool { return listed() == "idle" })
	if err := view.conn.Send(testview.Resize(protocol.Size{Rows: 24, Cols: 80})); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(view.text(), "BACKGROUND_ACTIVITY") })
	if strings.Contains(view.text(), "RESIZED") {
		t.Fatalf("an unchanged size reached the application: %q", view.text())
	}
	waitFor(t, func() bool { return listed() == "running" })
}

// An agent CLI can show a notice while it waits and erase it soon after. The session
// stays idle, and both frames are quiet.
func TestNoticeThatIsErasedKeepsTheSessionIdle(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	startTestServer(t, directory)
	store := archive(t, directory)
	trigger := filepath.Join(t.TempDir(), "emit")
	view := launchAgent(t, t.TempDir(), "notice", trigger)
	waitFor(t, func() bool { return strings.Contains(view.text(), "READY") })
	id := sessionInfos(t, 10)[0].ID
	status := func() string {
		for _, info := range sessionInfos(t, 10) {
			if info.ID == id {
				return string(info.Status)
			}
		}
		return "absent"
	}
	waitFor(t, func() bool { return status() == "idle" })
	newShell(t, t.TempDir(), "newer")
	before := settledInfos(t)
	if len(before) != 2 || before[0].ID == id {
		t.Fatalf("the newer shell is not first: %+v", before)
	}
	// frames counts the quiet frames of the notice and of its erase.
	frames := func() int64 {
		result, err := store.Query(context.Background(), "SELECT count(*) FROM "+recording(id)+" WHERE kind='output' AND quiet=1 AND instr(CAST(data AS TEXT),'[24;50H')>0")
		if err != nil {
			t.Fatal(err)
		}
		return result.Rows[0][0].(int64)
	}
	if err := os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// List reads at any time must not count the frames.
	for deadline := time.Now().Add(5 * time.Second); frames() < 2; {
		if time.Now().After(deadline) {
			t.Fatalf("%d of the two frames are quiet", frames())
		}
		if infos := sessionInfos(t, 10); infos[0].ID == id || status() != "idle" {
			t.Fatalf("a notice that the application erased changed the session: status %s, list %+v", status(), infos)
		}
	}
	after := sessionInfos(t, 10)
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Updated != before[i].Updated {
			t.Fatalf("the notice changed the order: before=%+v after=%+v", before, after)
		}
	}
	if got := status(); got != "idle" {
		t.Fatalf("a notice that the application erased gave the status %s", got)
	}
}

// statusWatch records the messages of one status watch stream.
type statusWatch struct {
	mu   sync.Mutex
	seen []map[history.SessionID]protocol.SessionStatus
}

func watchStatuses(t *testing.T) *statusWatch {
	t.Helper()
	conn, err := connectView(testTarget(t), &pb.Control{Body: &pb.Control_StatusWatch{StatusWatch: &pb.Empty{}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	w := &statusWatch{}
	go func() {
		for {
			m, err := conn.Receive()
			if err != nil || m.Type != "statuses" {
				return
			}
			w.mu.Lock()
			w.seen = append(w.seen, m.Statuses)
			w.mu.Unlock()
		}
	}()
	return w
}

// of returns each status that the watch sent for one session, in order. A session
// without a live terminal is absent.
func (w *statusWatch) of(id history.SessionID) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var statuses []string
	for _, message := range w.seen {
		status := string(message[id])
		if status == "" {
			status = "absent"
		}
		if len(statuses) == 0 || statuses[len(statuses)-1] != status {
			statuses = append(statuses, status)
		}
	}
	return strings.Join(statuses, ",")
}

// settledInfos returns the session list when two reads 1.5 seconds apart agree.
func settledInfos(t *testing.T) []protocol.SessionInfo {
	t.Helper()
	order := func(infos []protocol.SessionInfo) string {
		var entries []string
		for _, info := range infos {
			entries = append(entries, fmt.Sprint(info.ID, " ", info.Updated))
		}
		return strings.Join(entries, ",")
	}
	infos := sessionInfos(t, 10)
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		time.Sleep(1500 * time.Millisecond)
		next := sessionInfos(t, 10)
		if order(next) == order(infos) {
			return next
		}
		infos = next
	}
	t.Fatal("the session list did not settle")
	return nil
}
