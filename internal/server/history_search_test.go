package server

import (
	pb "bbflow/internal/gen/bbflow/v1"
	"testing"
)

func TestHistoryRequestValidation(t *testing.T) {
	s, _ := composerServer(t)
	client, open := testRPC(t, s, false)
	ctx, cancel := open()
	defer cancel()
	if _, err := client.HistorySearch(ctx, &pb.HistorySearchRequest{}); err == nil {
		t.Fatal("missing search accepted")
	}
	ctx, cancel = open()
	defer cancel()
	if _, err := client.HistoryContext(ctx, &pb.HistoryContextRequest{}); err == nil {
		t.Fatal("missing context accepted")
	}
}
