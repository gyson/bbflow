// Package testview gives stream tests a common set of assertions for
// server attachments and full Connect clients.
package testview

import (
	"fmt"

	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/gen/bridge"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

type View struct{ *protocol.ClientConn }

type Event struct {
	Type, ID, Error, Status, Shell, Notice string
	Session                                history.SessionID
	Run                                    history.RunID
	Code                                   int
	Active, Full                           bool
	Size                                   protocol.Size
	Revision                               int64
	Data                                   []byte
	Composer                               *protocol.Composer
	Release                                *protocol.Release
	Statuses                               map[history.SessionID]protocol.SessionStatus
}

func (c View) Receive() (Event, error) {
	v, err := c.ClientConn.Receive()
	if err != nil {
		return Event{}, err
	}
	switch b := v.Body.(type) {
	case *pb.Event_Frame:
		f := b.Frame
		size, err := protocol.ReadSize(f.Size)
		return Event{Type: "frame", Full: f.Full, Size: size, Revision: f.Revision, Data: f.Data}, err
	case *pb.Event_InputAck:
		return Event{Type: "input-ack", ID: b.InputAck.Id, Error: b.InputAck.Error}, nil
	case *pb.Event_Error:
		return Event{Type: "error", Error: b.Error}, nil
	case *pb.Event_Pong:
		return Event{Type: "pong"}, nil
	case *pb.Event_HistoryEnd:
		return Event{Type: "history-end"}, nil
	case *pb.Event_Status:
		return Event{Type: "status", Status: b.Status}, nil
	case *pb.Event_Session:
		s := b.Session
		return Event{Type: "session", Session: history.SessionID(s.Session), Active: s.Active, Status: s.Status, Shell: s.Shell, Notice: s.Notice}, nil
	case *pb.Event_Exit:
		e := b.Exit
		return Event{Type: "exit", Status: e.Status, Code: int(e.Code), Run: history.RunID(e.Run), Error: e.Error}, nil
	case *pb.Event_Startup:
		return Event{Type: "startup", Status: b.Startup.Status, Notice: b.Startup.Notice}, nil
	case *pb.Event_Draft:
		d := bridge.FromComposer(b.Draft.Composer)
		return Event{Type: "draft", Session: history.SessionID(b.Draft.Session), Composer: &d}, nil
	case *pb.Event_Statuses:
		s := b.Statuses
		r := bridge.FromRelease(s.Release)
		statuses := make(map[history.SessionID]protocol.SessionStatus)
		for k, v := range s.Statuses {
			statuses[history.SessionID(k)] = protocol.SessionStatus(v)
		}
		return Event{Type: "statuses", Revision: s.Revision, Statuses: statuses, Release: &r}, nil
	default:
		return Event{}, fmt.Errorf("unexpected event %T", v.Body)
	}
}

func Ack(revision int64) *pb.Control {
	return &pb.Control{Body: &pb.Control_FrameAck{FrameAck: revision}}
}
func Resize(size protocol.Size) *pb.Control {
	return &pb.Control{Body: &pb.Control_Resize{Resize: protocol.WireSize(size)}}
}
func Input(in *pb.Keystrokes) *pb.Control { return &pb.Control{Body: &pb.Control_Input{Input: in}} }
