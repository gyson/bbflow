package main

import (
	"encoding/json"
	"testing"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/gen/bridge"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
	"bbflow/internal/testview"
)

func testRPC[In, Out any](t *testing.T, target client.Target, method client.Method[In, Out], req *In) *Out {
	t.Helper()
	reply, err := client.Call(target, method, req)
	if err != nil {
		t.Fatalf("%T: %v", req, err)
	}
	return reply
}

func connectView(t client.Target, req *pb.Control) (*testview.View, error) {
	c, err := t.Connect(req)
	if err != nil {
		return nil, err
	}
	return &testview.View{ClientConn: c}, nil
}

func queryResult(t *testing.T, r *pb.QueryResult) history.QueryResult {
	t.Helper()
	out := history.QueryResult{Columns: r.Columns, Truncated: r.Truncated}
	for _, row := range r.Rows {
		var v []any
		if err := json.Unmarshal(row, &v); err != nil {
			t.Fatal(err)
		}
		out.Rows = append(out.Rows, v)
	}
	return out
}

func projectRows(r *pb.Projects) []history.Project {
	var out []history.Project
	for _, p := range r.GetProjects() {
		out = append(out, bridge.FromProject(p))
	}
	return out
}

func terminalRows(r *pb.Terminals) []protocol.Terminal {
	var out []protocol.Terminal
	for _, v := range r.Terminals {
		out = append(out, bridge.FromTerminal(v))
	}
	return out
}
