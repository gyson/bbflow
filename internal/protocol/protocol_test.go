package protocol_test

import (
	"bytes"
	"math"
	"slices"
	"sync"
	"testing"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/gen/bridge"
	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
	"google.golang.org/protobuf/proto"
)

func TestZeroUsageSurvivesProtobuf(t *testing.T) {
	window := plugin.UsageWindow{Label: "Daily", Used: 0}
	encoded := bridge.ToUsageWindow(window)
	if encoded.Used == nil {
		t.Fatal("missing zero reading")
	}
	data, err := proto.Marshal(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var decoded pb.UsageWindow
	if err = proto.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	got := bridge.FromUsageWindow(&decoded)
	if got != window {
		t.Fatalf("usage: %+v, %v", got, err)
	}
}

func TestViewRoundTrip(t *testing.T) {
	data := []byte{0, 1, 0xff, '<', '&'}
	event := &pb.Event{Body: &pb.Event_Frame{Frame: &pb.Frame{Data: data, Size: protocol.WireSize(protocol.Size{Rows: 24, Cols: 80}), Revision: math.MaxInt64, Full: true}}}
	b, err := proto.Marshal(event)
	if err != nil || !bytes.Contains(b, data) {
		t.Fatal(err)
	}
	var wire pb.Event
	if err = proto.Unmarshal(b, &wire); err != nil || !proto.Equal(event, &wire) {
		t.Fatal("frame changed", err)
	}
}

func TestInvalidSize(t *testing.T) {
	for _, size := range []*pb.Size{nil, {Rows: 65537}, {Cols: 65536}} {
		if _, err := protocol.ReadSize(size); err == nil {
			t.Fatal("accepted invalid size")
		}
	}
}

func TestConcurrentSendsRemainSeparate(t *testing.T) {
	var messages []*pb.Event
	c := &protocol.Conn{Cancel: func() {}, Write: func(m *pb.Event) error { messages = append(messages, m); return nil }}
	t.Cleanup(func() { c.Close() })
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() { c.Send(&pb.Event{Body: &pb.Event_Frame{Frame: &pb.Frame{Revision: int64(i)}}}) })
	}
	wg.Wait()
	if len(messages) != 50 {
		t.Fatal(len(messages))
	}
}

func TestModelRoundTrip(t *testing.T) {
	config := protocol.Configure{Session: "id", Preparation: &protocol.PreparationConfig{
		Revision: math.MaxInt64, ToolID: "tool", Inputs: map[plugin.InputID]string{"ticket": "ABC-1"},
	}}
	wire := bridge.ToSessionConfigRequest(config)
	config.Preparation.Inputs["ticket"] = "changed"
	var decoded pb.SessionConfigRequest
	data, err := proto.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err = proto.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	got := bridge.FromSessionConfigRequest(&decoded)
	if got.Session != config.Session || got.Preparation == nil || got.Preparation.Revision != math.MaxInt64 || got.Preparation.Inputs["ticket"] != "ABC-1" {
		t.Fatalf("configuration changed: %+v", got)
	}
	for _, changes := range [][]protocol.LineChange{nil, {}, {{OldFrom: 1, NewTo: 2}}} {
		input := protocol.WorkspaceFile{Changes: changes}
		data, err := proto.Marshal(bridge.ToWorkspaceFile(input))
		if err != nil {
			t.Fatal(err)
		}
		var reply pb.WorkspaceFile
		if err = proto.Unmarshal(data, &reply); err != nil {
			t.Fatal(err)
		}
		file := bridge.FromWorkspaceFile(&reply)
		if (file.Changes == nil) != (changes == nil) || !slices.Equal(file.Changes, changes) {
			t.Fatalf("changes: %#v, want %#v", file.Changes, changes)
		}
	}
}

func TestDisplayTextPreservesSourceAndBinaryData(t *testing.T) {
	source := protocol.WorkspaceFiles{Paths: []string{"path-\xff"}}
	files := bridge.ToWorkspaceFiles(source)
	if files.Paths[0] != "path-\uFFFD" || source.Paths[0] != "path-\xff" {
		t.Fatal("invalid display text or changed source")
	}
	side := protocol.FileSide{Data: []byte{0xff, 0, 0xfe}}
	if !bytes.Equal(bridge.ToFileSide(side).Data, side.Data) {
		t.Fatal("changed binary data")
	}
}
