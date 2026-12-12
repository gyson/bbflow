package protocol

import (
	"bytes"
	"reflect"
	"sync"
	"testing"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/plugin"
	"google.golang.org/protobuf/proto"
)

func TestZeroUsageSurvivesProtobuf(t *testing.T) {
	window := plugin.UsageWindow{Label: "Daily", Used: 0}
	encoded, err := Convert[pb.UsageWindow](window)
	if err != nil {
		t.Fatal(err)
	}
	data, err := proto.Marshal(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var decoded pb.UsageWindow
	if err = proto.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	got, err := Convert[plugin.UsageWindow](&decoded)
	if err != nil || *got != window {
		t.Fatalf("usage: %+v, %v", got, err)
	}
}

func TestViewRoundTrip(t *testing.T) {
	data := []byte{0, 1, 0xff, '<', '&'}
	for _, m := range []Message{
		{Type: "input", Data: data, ID: "id", Report: true},
		{Type: "ping"},
		{Type: "signal", Signal: 2},
		{Type: "resize", Size: Size{24, 80}},
		{Type: "frame-ack", Revision: 23},
		{Type: "request", Request: &Request{Operation: "session-continue", Instance: "instance", Protocol: Version, Session: "id", Size: Size{24, 80}, LatestRun: "run"}},
	} {
		c, err := control(m)
		if err != nil {
			t.Fatal(err)
		}
		b, err := proto.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var wire pb.Control
		if err = proto.Unmarshal(b, &wire); err != nil {
			t.Fatal(err)
		}
		if got, err := readControl(&wire); err != nil || !reflect.DeepEqual(got, m) {
			t.Fatalf("%+v: %+v %v", m, got, err)
		}
	}
	for _, m := range []Message{
		{Type: "frame", Full: true, Revision: 1, Data: data, Size: Size{24, 80}},
		{Type: "input-ack", ID: "id", Error: "failed"},
		{Type: "exit", Status: "stopped", Code: 1, Run: "run"},
		{Type: "session", Session: "id", Active: true},
		{Type: "history-end"},
		{Type: "error", Error: "error"},
		{Type: "pong"},
	} {
		v, err := event(m)
		if err != nil {
			t.Fatal(err)
		}
		b, err := proto.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == "frame" && !bytes.Contains(b, data) {
			t.Fatal("changed frame bytes")
		}
		var wire pb.Event
		if err = proto.Unmarshal(b, &wire); err != nil {
			t.Fatal(err)
		}
		if got, err := readEvent(&wire); err != nil || !reflect.DeepEqual(got, m) {
			t.Fatalf("%+v: %+v %v", m, got, err)
		}
	}
}

func TestInvalidControl(t *testing.T) {
	for _, v := range []*pb.Control{{}, {Body: &pb.Control_Resize{Resize: &pb.Size{Rows: 65537}}}} {
		if _, err := readControl(v); err == nil {
			t.Fatal("accepted invalid control")
		}
	}
}

func TestConcurrentSendsRemainSeparate(t *testing.T) {
	var messages []Message
	c := &Conn{Write: func(m Message) error { messages = append(messages, m); return nil }}
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() { c.Send(Message{Type: "frame", Revision: int64(i)}) })
	}
	wg.Wait()
	if len(messages) != 50 {
		t.Fatal(len(messages))
	}
}
