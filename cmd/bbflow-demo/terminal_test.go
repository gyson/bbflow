package main

import (
	"strings"
	"testing"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/protocol"
)

// A slow session start sends running statuses before its session message.
func TestAwaitSessionSkipsRunningStatuses(t *testing.T) {
	messages := []*pb.Event{
		{Body: &pb.Event_Status{Status: "running"}},
		{Body: &pb.Event_Status{Status: "running"}},
		{Body: &pb.Event_Session{Session: &pb.OpenedSession{Session: "one", Active: true}}},
		{Body: &pb.Event_Error{Error: "fixture error"}},
	}
	conn := &protocol.ClientConn{Cancel: func() {}, Read: func() (*pb.Event, error) { m := messages[0]; messages = messages[1:]; return m, nil }}
	t.Cleanup(func() { conn.Close() })
	if message, err := awaitSession(conn); err != nil || message.Session != "one" {
		t.Fatal(message, err)
	}
	// Any other first reply is still an error.
	if _, err := awaitSession(conn); err == nil || !strings.Contains(err.Error(), "fixture error") {
		t.Fatal(err)
	}
}
