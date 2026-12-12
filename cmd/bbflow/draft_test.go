package main

import (
	"testing"
	"time"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
	"bbflow/internal/gen/bridge"
	"bbflow/internal/protocol"
	"bbflow/internal/testview"
)

func TestDraftWatchSyncsEveryView(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	startTestServer(t, directory)
	target := client.Target{Dir: directory}
	project := bridge.FromProject(testRPC(t, target, rpc.WorkspaceServiceClient.ProjectAdd, &pb.ProjectAddRequest{Workspace: t.TempDir()}))
	session := bridge.FromSessionDetail(testRPC(t, target, rpc.WorkspaceServiceClient.ProjectDraft, &pb.ProjectDraftRequest{Project: string(project.ID)})).Session
	read := func(conn *testview.View) testview.Event {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		m, err := conn.Receive()
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	views := make([]*testview.View, 2)
	for i := range views {
		conn, err := connectView(target, &pb.Control{Body: &pb.Control_ComposerWatch{ComposerWatch: &pb.WatchDraft{Session: string(session.ID)}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if m := read(conn); m.Type != "draft" || m.Composer == nil || m.Composer.Draft.Revision != 0 {
			t.Fatalf("initial draft: %+v", m)
		}
		views[i] = conn
	}
	saved := bridge.FromComposer(testRPC(t, target, rpc.WorkspaceServiceClient.ComposerDraft, &pb.ComposerDraftRequest{Session: string(session.ID), Draft: &pb.Draft{Text: "typed in one view"}}))
	for _, view := range views {
		if m := read(view); m.Type != "draft" || m.Composer.Draft.Revision != saved.Draft.Revision || m.Composer.Draft.Text != "typed in one view" {
			t.Fatalf("view did not receive the saved draft: %+v", m)
		}
	}
	// A send from one view reaches the other view. A stale save gets it back instead.
	var sending, stale protocol.Composer
	sending = bridge.FromComposer(testRPC(t, target, rpc.WorkspaceServiceClient.ComposerDraft, &pb.ComposerDraftRequest{Session: string(session.ID), Draft: &pb.Draft{Revision: saved.Draft.Revision, Text: "typed in one view", Pending: true}}))
	stale = bridge.FromComposer(testRPC(t, target, rpc.WorkspaceServiceClient.ComposerDraft, &pb.ComposerDraftRequest{Session: string(session.ID), Draft: &pb.Draft{Revision: saved.Draft.Revision, Text: "stale edit"}}))
	if !stale.Rejected || stale.Draft.Revision != sending.Draft.Revision || !stale.Draft.Pending {
		t.Fatalf("stale save replaced a send: %+v", stale)
	}
	for _, view := range views {
		if m := read(view); !m.Composer.Draft.Pending || m.Composer.Draft.Revision != sending.Draft.Revision {
			t.Fatalf("view did not receive the pending draft: %+v", m)
		}
		if err := view.Send(&pb.Control{Body: &pb.Control_Ping{Ping: &pb.Empty{}}}); err != nil {
			t.Fatal(err)
		}
		if m := read(view); m.Type != "pong" {
			t.Fatalf("expected pong after the rejected save: %+v", m)
		}
	}
}
