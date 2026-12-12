package protocol

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
	"time"

	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
)

// Convert maps the matching JSON fields of the domain and generated structs.
// Keep domain IDs, validation and storage formats independent of protobuf.
func Convert[T any](from any) (*T, error) {
	data, err := json.Marshal(from)
	if err != nil {
		return nil, err
	}
	var out T
	if err = json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Conn serializes writes from the view and its control reader. Cancel must
// interrupt a blocked read or write, including during server shutdown.
type Conn struct {
	Read   func() (Message, error)
	Write  func(Message) error
	Cancel func()
	send   sync.Mutex
	mu     sync.Mutex
	timer  *time.Timer
	closed bool
}

func (c *Conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		if c.timer != nil {
			c.timer.Stop()
		}
		c.Cancel()
	}
	return nil
}

func (c *Conn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
	}
	if !t.IsZero() && !c.closed {
		c.timer = time.AfterFunc(time.Until(t), func() { c.Close() })
	}
	return nil
}

func (c *Conn) Send(m Message) error {
	c.send.Lock()
	defer c.send.Unlock()
	timeout := time.AfterFunc(5*time.Second, func() { c.Close() })
	defer timeout.Stop()
	return c.Write(m)
}

func (c *Conn) Receive() (Message, error) { return c.Read() }

func (c *Conn) BindServer(stream rpc.WorkspaceServiceViewServerStream) {
	c.Read = func() (Message, error) {
		v, err := stream.Receive()
		if err != nil {
			return Message{}, err
		}
		return readControl(v)
	}
	c.Write = func(m Message) error {
		v, err := event(m)
		if err != nil {
			return err
		}
		return stream.Send(v)
	}
}

func (c *Conn) BindClient(stream rpc.WorkspaceServiceViewClientStream) {
	c.Read = func() (Message, error) {
		v, err := stream.Receive()
		if err != nil {
			return Message{}, err
		}
		return readEvent(v)
	}
	c.Write = func(m Message) error {
		v, err := control(m)
		if err != nil {
			return err
		}
		return stream.Send(v)
	}
}

func control(m Message) (*pb.Control, error) {
	v := &pb.Control{}
	switch m.Type {
	case "input":
		v.Body = &pb.Control_Input{Input: &pb.Keystrokes{Data: m.Data, Id: m.ID, Report: m.Report}}
	case "frame-ack":
		v.Body = &pb.Control_FrameAck{FrameAck: m.Revision}
	case "ping":
		v.Body = &pb.Control_Ping{Ping: &pb.Empty{}}
	case "signal":
		v.Body = &pb.Control_Signal{Signal: int32(m.Signal)}
	case "resize":
		v.Body = &pb.Control_Resize{Resize: size(m.Size)}
	case "request":
		r := m.Request
		if r == nil {
			return nil, errors.New("missing view request")
		}
		v.Instance, v.Protocol = r.Instance, r.Protocol
		session := string(r.Session)
		switch r.Operation {
		case "session-start":
			v.Body = &pb.Control_SessionStart{SessionStart: &pb.Start{
				Session: session, Size: size(r.Size), Revision: r.Revision, Message: r.Message,
			}}
		case "session-resume":
			v.Body = &pb.Control_SessionResume{SessionResume: &pb.Resume{
				Session: session, Size: size(r.Size), Run: string(r.Run),
			}}
		case "session-continue":
			inputs := make(map[string]string, len(r.Inputs))
			for id, value := range r.Inputs {
				inputs[string(id)] = value
			}
			v.Body = &pb.Control_SessionContinue{SessionContinue: &pb.Continue{
				Session: session, Size: size(r.Size), LatestRun: string(r.LatestRun), Tool: r.Tool,
				Model: r.Model, Effort: r.Effort, Permission: r.Permission, Inputs: inputs, Message: r.Message,
			}}
		case "side-terminal-open":
			v.Body = &pb.Control_SideTerminalOpen{SideTerminalOpen: &pb.Side{Session: session, Size: size(r.Size)}}
		case "side-terminal-resume":
			v.Body = &pb.Control_SideTerminalResume{SideTerminalResume: &pb.Side{Session: session, Size: size(r.Size), Shell: r.Shell}}
		case "status-watch":
			v.Body = &pb.Control_StatusWatch{StatusWatch: &pb.Empty{}}
		case "composer-watch":
			v.Body = &pb.Control_ComposerWatch{ComposerWatch: &pb.WatchDraft{Session: session}}
		default:
			return nil, errors.New("unknown view")
		}
	default:
		return nil, errors.New("unknown control")
	}
	return v, nil
}

func size(s Size) *pb.Size { return &pb.Size{Rows: uint32(s.Rows), Cols: uint32(s.Cols)} }

func readSize(s *pb.Size) (Size, error) {
	if s == nil || s.Rows > math.MaxUint16 || s.Cols > math.MaxUint16 {
		return Size{}, errors.New("invalid terminal size")
	}
	return Size{Rows: uint16(s.Rows), Cols: uint16(s.Cols)}, nil
}

func readControl(v *pb.Control) (Message, error) {
	var operation string
	var body any
	switch b := v.Body.(type) {
	case *pb.Control_Input:
		return Message{Type: "input", ID: b.Input.Id, Report: b.Input.Report, Data: b.Input.Data}, nil
	case *pb.Control_Ping:
		return Message{Type: "ping"}, nil
	case *pb.Control_FrameAck:
		return Message{Type: "frame-ack", Revision: b.FrameAck}, nil
	case *pb.Control_Signal:
		return Message{Type: "signal", Signal: int(b.Signal)}, nil
	case *pb.Control_Resize:
		s, err := readSize(b.Resize)
		if err != nil {
			return Message{}, err
		}
		return Message{Type: "resize", Size: s}, nil
	case *pb.Control_SessionStart:
		operation, body = "session-start", b.SessionStart
	case *pb.Control_SessionResume:
		operation, body = "session-resume", b.SessionResume
	case *pb.Control_SessionContinue:
		operation, body = "session-continue", b.SessionContinue
	case *pb.Control_SideTerminalOpen:
		operation, body = "side-terminal-open", b.SideTerminalOpen
	case *pb.Control_SideTerminalResume:
		operation, body = "side-terminal-resume", b.SideTerminalResume
	case *pb.Control_StatusWatch:
		operation, body = "status-watch", b.StatusWatch
	case *pb.Control_ComposerWatch:
		operation, body = "composer-watch", b.ComposerWatch
	default:
		return Message{}, errors.New("missing control")
	}
	r, err := Convert[Request](body)
	if err != nil {
		return Message{}, err
	}
	r.Operation, r.Protocol, r.Instance = operation, v.Protocol, v.Instance
	return Message{Type: "request", Request: r}, nil
}

func event(m Message) (*pb.Event, error) {
	v := &pb.Event{}
	switch m.Type {
	case "frame":
		v.Body = &pb.Event_Frame{Frame: &pb.Frame{Revision: m.Revision, Full: m.Full, Size: size(m.Size), Data: m.Data}}
	case "input-ack":
		v.Body = &pb.Event_InputAck{InputAck: &pb.Receipt{Id: m.ID, Error: m.Error}}
	case "status":
		v.Body = &pb.Event_Status{Status: m.Status}
	case "error":
		v.Body = &pb.Event_Error{Error: m.Error}
	case "pong":
		v.Body = &pb.Event_Pong{Pong: &pb.Empty{}}
	case "history-end":
		v.Body = &pb.Event_HistoryEnd{HistoryEnd: &pb.Empty{}}
	case "server":
		body, err := Convert[pb.ServerInfo](m.Server)
		if err != nil {
			return nil, err
		}
		v.Body = &pb.Event_Server{Server: body}
	case "session":
		v.Body = &pb.Event_Session{Session: &pb.OpenedSession{
			Session: string(m.Session), Active: m.Active, Shell: m.Shell, Notice: m.Notice, Status: m.Status,
		}}
	case "exit":
		v.Body = &pb.Event_Exit{Exit: &pb.Exit{Code: int32(m.Code), Status: m.Status, Run: string(m.Run), Error: m.Error}}
	case "startup":
		v.Body = &pb.Event_Startup{Startup: &pb.Startup{Status: m.Status, Notice: m.Notice}}
	case "draft":
		body, err := Convert[pb.DraftUpdate](m)
		if err != nil {
			return nil, err
		}
		v.Body = &pb.Event_Draft{Draft: body}
	case "statuses":
		body, err := Convert[pb.Statuses](m)
		if err != nil {
			return nil, err
		}
		v.Body = &pb.Event_Statuses{Statuses: body}
	default:
		return nil, errors.New("unknown event")
	}
	return v, nil
}

func readEvent(v *pb.Event) (Message, error) {
	var kind string
	var body any
	switch b := v.Body.(type) {
	case *pb.Event_Frame:
		s, err := readSize(b.Frame.Size)
		if err != nil {
			return Message{}, err
		}
		return Message{Type: "frame", Size: s, Data: b.Frame.Data, Full: b.Frame.Full, Revision: b.Frame.Revision}, nil
	case *pb.Event_InputAck:
		return Message{Type: "input-ack", ID: b.InputAck.Id, Error: b.InputAck.Error}, nil
	case *pb.Event_Status:
		return Message{Type: "status", Status: b.Status}, nil
	case *pb.Event_Error:
		return Message{Type: "error", Error: b.Error}, nil
	case *pb.Event_Pong:
		return Message{Type: "pong"}, nil
	case *pb.Event_HistoryEnd:
		return Message{Type: "history-end"}, nil
	case *pb.Event_Server:
		info, err := Convert[ServerInfo](b.Server)
		return Message{Type: "server", Server: info}, err
	case *pb.Event_Session:
		kind, body = "session", b.Session
	case *pb.Event_Exit:
		kind, body = "exit", b.Exit
	case *pb.Event_Startup:
		kind, body = "startup", b.Startup
	case *pb.Event_Draft:
		kind, body = "draft", b.Draft
	case *pb.Event_Statuses:
		kind, body = "statuses", b.Statuses
	default:
		return Message{}, errors.New("missing event")
	}
	m, err := Convert[Message](body)
	if err != nil {
		return Message{}, err
	}
	m.Type = kind
	return *m, nil
}
