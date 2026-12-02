package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"bbflow/internal/history"
	"bbflow/internal/models"
	"bbflow/internal/protocol"
	"bbflow/internal/usage"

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
	return usageServer(t, map[string]usage.Check{models.Agy: {Command: agy}}, models.Agy), pid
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

var slowCall = protocol.Request{Operation: "tool-usage", ToolType: models.Agy, Refresh: true}

func TestSharedConnectionAnswersEachCallWithItsID(t *testing.T) {
	s, sid := composerServer(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "settings", protocol.Request{Operation: "settings-get"})
	sendCall(t, peer, "session", protocol.Request{Operation: "session-config", Session: sid})
	sendCall(t, peer, "unknown", protocol.Request{Operation: "no-such-operation"})
	sendCall(t, peer, "stream", protocol.Request{Operation: "session-resume", Session: sid})
	sendCall(t, peer, "nested", protocol.Request{Operation: "calls"})
	if err := peer.WriteJSON(protocol.Message{Type: "ping"}); err != nil {
		t.Fatal(err)
	}
	replies := map[string]protocol.Message{}
	for range 6 {
		message := readMessage(t, peer)
		replies[message.ID] = message
	}
	if replies["settings"].Type != "result" || replies[""].Type != "pong" {
		t.Fatalf("got %+v", replies)
	}
	var session protocol.SessionDetail
	if err := json.Unmarshal(replies["session"].Result, &session); err != nil || session.ID != sid {
		t.Fatalf("session reply: %+v %v", replies["session"], err)
	}
	for id, want := range map[string]string{"unknown": "unknown request", "stream": "session-resume needs a connection of its own", "nested": "calls needs a connection of its own"} {
		if replies[id].Type != "error" || replies[id].Error != want {
			t.Fatalf("%s: got %+v, want %q", id, replies[id], want)
		}
	}
	// A request without an ID breaks the protocol, so the server closes the connection.
	sendCall(t, peer, "", protocol.Request{Operation: "settings-get"})
	waitClosed(t, peer, done, requestLimit)
}

func TestSharedConnectionRunsCallsAtTheSameTimeAndCancelsOne(t *testing.T) {
	s, pid := slowUsage(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "slow", slowCall)
	waitProcess(t, pid, true)
	// The slow call does not delay a later call.
	sendCall(t, peer, "fast", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "fast" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	if err := peer.WriteJSON(protocol.Message{Type: "cancel", ID: "slow"}); err != nil {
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
	sendCall(t, peer, "again", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "again" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	peer.Close()
	<-done
}

func TestSharedConnectionCloseCancelsItsCalls(t *testing.T) {
	s, pid := slowUsage(t)
	conn, peer := attachmentPair(t)
	done := openCalls(t, context.Background(), s, conn, peer)
	sendCall(t, peer, "slow", slowCall)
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
	sendCall(t, peer, "settings", protocol.Request{Operation: "settings-get"})
	if reply := readMessage(t, peer); reply.ID != "settings" {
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
	sendCall(t, peer, "same", protocol.Request{Operation: "settings-save", Settings: &settings})
	var same history.Settings
	if reply := readMessage(t, peer); reply.ID != "same" || reply.Type != "result" || json.Unmarshal(reply.Result, &same) != nil {
		t.Fatalf("got %+v", reply)
	}
	same.RemoteLogin = "other@example.com"
	sendCall(t, peer, "change", protocol.Request{Operation: "settings-save", Settings: &same})
	if reply := readMessage(t, peer); reply.ID != "change" || reply.Type != "result" {
		t.Fatalf("got %+v", reply)
	}
	waitClosed(t, peer, done, requestLimit)
	otherPeer.SetReadDeadline(time.Now().Add(requestLimit))
	var timeout net.Error
	if _, _, err := otherPeer.ReadMessage(); err == nil || errors.As(err, &timeout) && timeout.Timeout() {
		t.Fatalf("the other remote connection stayed open: %v", err)
	}
}
