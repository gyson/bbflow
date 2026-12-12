package main

import (
	"strings"
	"testing"

	"bbflow/internal/protocol"
)

// A slow session start sends running statuses before its session message.
func TestAwaitSessionSkipsRunningStatuses(t *testing.T) {
	messages := []protocol.Message{
		{Type: "status", Status: "running"},
		{Type: "status", Status: "running"},
		{Type: "session", Session: "one", Active: true},
		{Type: "error", Error: "fixture error"},
	}
	conn := &protocol.Conn{Read: func() (protocol.Message, error) { m := messages[0]; messages = messages[1:]; return m, nil }}
	if message, err := awaitSession(conn); err != nil || message.Session != "one" {
		t.Fatal(message, err)
	}
	// Any other first reply is still an error.
	if _, err := awaitSession(conn); err == nil || !strings.Contains(err.Error(), "fixture error") {
		t.Fatal(err)
	}
}
