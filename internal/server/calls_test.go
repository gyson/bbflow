package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/plugin/builtin"
	"bbflow/internal/protocol"

	"github.com/gorilla/websocket"
)

// openCalls opens a shared connection to s. done closes when the server ends the
// connection.
func openCalls(t *testing.T, ctx context.Context, s *Server, conn *protocol.Conn, peer *websocket.Conn) (done chan struct{}) {
	t.Helper()
	done = make(chan struct{})
	go func() { defer close(done); s.handle(ctx, conn) }()
	peer.SetReadDeadline(time.Now().Add(requestLimit))
	var greeting protocol.Message
	if err := peer.ReadJSON(&greeting); err != nil || greeting.Type != "server" {
		t.Fatal(greeting, err)
	}
	if err := peer.WriteJSON(protocol.Message{Type: "request", Request: &protocol.Request{Protocol: protocol.Version, Operation: "calls"}}); err != nil {
		t.Fatal(err)
	}
	return done
}

func sendCall(t *testing.T, peer *websocket.Conn, id string, request protocol.Request) {
	t.Helper()
	if err := peer.WriteJSON(protocol.Message{Type: "request", ID: id, Request: &request}); err != nil {
		t.Fatal(err)
	}
}

func readMessage(t *testing.T, peer *websocket.Conn) protocol.Message {
	t.Helper()
	var message protocol.Message
	peer.SetReadDeadline(time.Now().Add(requestLimit))
	if err := peer.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	return message
}

// waitClosed fails unless the server closes the connection within the limit.
func waitClosed(t *testing.T, peer *websocket.Conn, done chan struct{}, limit time.Duration) {
	t.Helper()
	peer.SetReadDeadline(time.Now().Add(limit))
	var message protocol.Message
	var timeout net.Error
	if err := peer.ReadJSON(&message); err == nil {
		t.Fatalf("got %+v from a connection that must close", message)
	} else if errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatal("the connection stayed open")
	}
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatal("the server did not end the connection")
	}
}

// slowUsage returns a server whose Antigravity usage check runs until it stops. pid is
// the file that holds the process ID of the check.
func slowUsage(t *testing.T) (s *Server, pid string) {
	t.Helper()
	pid = filepath.Join(t.TempDir(), "pid")
	agy := usageScript(t, "agy", "echo $$ > '"+pid+"'\nexec sleep 30\n")
	return usageServer(t, map[string]string{string(builtin.AgyID): agy}, string(builtin.AgyID)), pid
}

// waitProcess waits until the process of the file starts, or until it ends.
func waitProcess(t *testing.T, pid string, running bool) {
	t.Helper()
	deadline := time.Now().Add(requestLimit)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(pid)
		if id, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if (syscall.Kill(id, 0) == nil) == running {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the usage check did not reach running=%v", running)
}

var slowCall = protocol.Request{Operation: "tool-usage", ToolType: string(builtin.AgyID), Refresh: true}

func TestSharedConnectionAnswersEachCallWithItsID(t *testing.T) {
	s, sid := composerServer(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "1", protocol.Request{Operation: "settings-get"})
	sendCall(t, peer, "2", protocol.Request{Operation: "session-config", Session: sid})
	sendCall(t, peer, "3", protocol.Request{Operation: "no-such-operation"})
	sendCall(t, peer, "4", protocol.Request{Operation: "session-resume", Session: sid})
	sendCall(t, peer, "5", protocol.Request{Operation: "calls"})
	if err := peer.WriteJSON(protocol.Message{Type: "ping"}); err != nil {
		t.Fatal(err)
	}
	replies := map[string]protocol.Message{}
	for range 6 {
		message := readMessage(t, peer)
		replies[message.ID] = message
	}
	if replies["1"].Type != "result" || replies[""].Type != "pong" {
		t.Fatalf("got %+v", replies)
	}
	var session protocol.SessionDetail
	if err := json.Unmarshal(replies["2"].Result, &session); err != nil || session.ID != sid {
		t.Fatalf("session reply: %+v %v", replies["2"], err)
	}
	for id, want := range map[string]string{"3": "unknown request", "4": "session-resume needs a connection of its own", "5": "calls needs a connection of its own"} {
		if replies[id].Type != "error" || replies[id].Error != want {
			t.Fatalf("%s: got %+v, want %q", id, replies[id], want)
		}
	}
	// A request without an ID breaks the protocol, so the server closes the connection.
	sendCall(t, peer, "", protocol.Request{Operation: "settings-get"})
	waitClosed(t, peer, done, requestLimit)
}

// Each call needs a larger ID than the call before it. An ID that returns, also at once
// after its reply, closes the connection, whatever the order of the server work.
func TestSharedConnectionRejectsAnIDThatIsNotLarger(t *testing.T) {
	s, _ := composerServer(t)
	for _, test := range []struct{ name, id string }{{"the same ID after its reply", "7"}, {"a smaller ID", "6"}, {"a leading zero", "08"}, {"zero", "0"}, {"a word", "next"}} {
		t.Run(test.name, func(t *testing.T) {
			conn, peer := attachmentPair(t)
			done := openCalls(t, context.Background(), s, conn, peer)
			sendCall(t, peer, "7", protocol.Request{Operation: "settings-get"})
			if reply := readMessage(t, peer); reply.ID != "7" || reply.Type != "result" {
				t.Fatalf("got %+v", reply)
			}
			sendCall(t, peer, test.id, protocol.Request{Operation: "settings-get"})
			waitClosed(t, peer, done, requestLimit)
		})
	}
}

// A failed write leaves the socket without a writer. The server must close the shared
// connection, so that it accepts no call whose reply cannot arrive.
func TestSharedConnectionClosesAfterAFailedReply(t *testing.T) {
	s, _ := composerServer(t)
	raw, peer := socketPair(t)
	done := openCalls(t, context.Background(), s, protocol.Wrap(raw), peer)
	sendCall(t, peer, "1", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "1" {
		t.Fatalf("got %+v", reply)
	}
	// Writes of the server fail from now on. Its reads still work.
	if err := raw.NetConn().(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	sendCall(t, peer, "2", protocol.Request{Operation: "settings-get"})
	select {
	case <-done:
	case <-time.After(requestLimit):
		t.Fatal("the shared connection stayed open after a failed reply")
	}
}

// A result above the message limit gets an error in its place. The connection stays
// usable, because the size check comes before the write.
func TestOversizedResultKeepsTheConnection(t *testing.T) {
	conn, peer := attachmentPair(t)
	c := call{conn: conn, id: "3"}
	go c.reply(strings.Repeat("x", 17<<20), nil)
	if reply := readMessage(t, peer); reply.ID != "3" || reply.Type != "error" || reply.Error != "the result exceeds 16 MiB" {
		t.Fatalf("got %+v", reply)
	}
	go call{conn: conn, id: "4"}.reply(map[string]bool{"ok": true}, nil)
	if reply := readMessage(t, peer); reply.ID != "4" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
}

func TestSharedConnectionRunsCallsAtTheSameTimeAndCancelsOne(t *testing.T) {
	s, pid := slowUsage(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "1", slowCall)
	waitProcess(t, pid, true)
	// The slow call does not delay a later call.
	sendCall(t, peer, "2", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "2" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	if err := peer.WriteJSON(protocol.Message{Type: "cancel", ID: "1"}); err != nil {
		t.Fatal(err)
	}
	waitProcess(t, pid, false)
	// A canceled call gets no reply, and the connection stays open for other calls.
	if err := peer.WriteJSON(protocol.Message{Type: "ping"}); err != nil {
		t.Fatal(err)
	}
	if reply := readMessage(t, peer); reply.Type != "pong" {
		t.Fatalf("got %+v", reply)
	}
	sendCall(t, peer, "3", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "3" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	peer.Close()
	<-done
}

func TestSharedConnectionCloseCancelsItsCalls(t *testing.T) {
	s, pid := slowUsage(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "1", slowCall)
	waitProcess(t, pid, true)
	peer.Close()
	waitProcess(t, pid, false)
	select {
	case <-done:
	case <-time.After(requestLimit):
		t.Fatal("the server did not end the connection")
	}
}

// A browser keeps its shared connection open. A server stop must not wait for it.
func TestSharedConnectionClosesAtServerStop(t *testing.T) {
	s, _ := composerServer(t)
	conn, peer := attachmentPair(t)
	ctx, stop := context.WithCancel(context.Background())
	done := openCalls(t, ctx, s, conn, peer)
	sendCall(t, peer, "1", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "1" {
		t.Fatalf("got %+v", reply)
	}
	stop()
	// The fallback for a stalled peer closes after five seconds.
	waitClosed(t, peer, done, 3*time.Second)
}

// A change of remote access closes the remote connections. The shared connection of the
// save closes after the reply of the save.
func TestRemoteSaveClosesItsSharedConnectionAfterTheReply(t *testing.T) {
	const host, login = "my-mac.example.ts.net", "user@example.com"
	s, _ := composerServer(t)
	settings, err := s.store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	settings.RemoteOn, settings.RemoteHost, settings.RemoteLogin = true, host, login
	if settings, err = s.store.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	s.remote.saved(settings, nil)
	conn, peer := attachmentPair(t)
	other, otherPeer := attachmentPair(t)
	if !s.remote.add(conn, remoteRequest(host, login)) || !s.remote.add(other, remoteRequest(host, login)) {
		t.Fatal("the remote connections were not admitted")
	}
	done := openCalls(t, context.Background(), s, conn, peer)
	// A save without a change of remote access keeps the connection.
	sendCall(t, peer, "1", protocol.Request{Operation: "settings-save", Settings: &settings})
	var same history.Settings
	if reply := readMessage(t, peer); reply.ID != "1" || reply.Type != "result" || json.Unmarshal(reply.Result, &same) != nil {
		t.Fatalf("got %+v", reply)
	}
	same.RemoteLogin = "other@example.com"
	sendCall(t, peer, "2", protocol.Request{Operation: "settings-save", Settings: &same})
	if reply := readMessage(t, peer); reply.ID != "2" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	waitClosed(t, peer, done, requestLimit)
	otherPeer.SetReadDeadline(time.Now().Add(requestLimit))
	var timeout net.Error
	if _, _, err := otherPeer.ReadMessage(); err == nil || errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("the other remote connection stayed open: %v", err)
	}
}

// revealServer returns a server with one session whose workspace has notes.md, and the
// request that shows that file. reveal replaces the Finder call of workspace-reveal.
func revealServer(t *testing.T, reveal func(context.Context, string) error) (*Server, protocol.Request) {
	t.Helper()
	s := diffServer(t)
	s.reveal = reveal
	workspace := t.TempDir()
	writeFiles(t, workspace, map[string]string{"notes.md": "# Notes\n"})
	id := diffSession(t, s, workspace)
	return s, protocol.Request{Operation: "workspace-reveal", Session: id, Diff: &protocol.DiffRequest{Path: "notes.md"}}
}

// A call runs in a goroutine of its own, outside the recovery of net/http. A panic of
// its operation must not end the server. The call gets an error, and the connection
// stays usable.
func TestSharedConnectionRecoversAPanicOfACall(t *testing.T) {
	s, reveal := revealServer(t, func(context.Context, string) error { panic("fixture panic in an operation") })
	var logged strings.Builder
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "1", reveal)
	if reply := readMessage(t, peer); reply.ID != "1" || reply.Type != "error" || reply.Error != "workspace-reveal failed with an internal error; server.log has the details" {
		t.Fatalf("got %+v", reply)
	}
	sendCall(t, peer, "2", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "2" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	peer.Close()
	<-done
	if text := logged.String(); !strings.Contains(text, "workspace-reveal: panic in a call: fixture panic in an operation") || !strings.Contains(text, "goroutine") {
		t.Fatalf("the log has no panic with a stack: %q", text)
	}
}

// At server stop, a new call gets an error. The running call still sends its reply, and
// the connection closes after it.
func TestSharedConnectionStopsAfterItsRunningCall(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s, reveal := revealServer(t, func(context.Context, string) error {
		close(started)
		<-release
		return nil
	})
	conn, peer := attachmentPair(t)
	ctx, stop := context.WithCancel(context.Background())
	done := openCalls(t, ctx, s, conn, peer)
	sendCall(t, peer, "1", reveal)
	<-started
	stop()
	sendCall(t, peer, "2", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "2" || reply.Type != "error" || reply.Error != "server is stopping" {
		t.Fatalf("got %+v", reply)
	}
	close(release)
	var result map[string]bool
	if reply := readMessage(t, peer); reply.ID != "1" || reply.Type != "result" || json.Unmarshal(reply.Result, &result) != nil || !result["revealed"] {
		t.Fatalf("got %+v", reply)
	}
	waitClosed(t, peer, done, 3*time.Second)
}
