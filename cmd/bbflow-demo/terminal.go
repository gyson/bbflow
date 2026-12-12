package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	"bbflow/internal/history"
	"bbflow/internal/protocol"
)

var size = protocol.Size{Rows: 30, Cols: 100}

const timeout = 30 * time.Second

// terminal is one view of a terminal stream, as a browser tab is. It acknowledges each
// frame, as the protocol requires.
type terminal struct {
	session  history.SessionID
	conn     *protocol.ClientConn
	receipts chan *pb.Receipt
	exited   chan struct{}
	closed   chan struct{}
	inputs   int
}

// open sends a request that starts a terminal stream, then joins the stream.
func open(target client.Target, request *pb.Control) *terminal {

	conn, err := target.Connect(request)
	if err != nil {
		panic(failure{err})
	}
	first, err := awaitSession(conn)
	if err != nil {
		conn.Close()
		fail("open terminal: %w", err)
	}
	conn.SetReadDeadline(time.Time{})
	t := &terminal{
		session:  history.SessionID(first.Session),
		conn:     conn,
		receipts: make(chan *pb.Receipt, 8),
		exited:   make(chan struct{}),
		closed:   make(chan struct{}),
	}
	framed := make(chan struct{})
	go t.read(framed)
	go t.ping()
	// The server accepts input only after the first frame acknowledgment.
	select {
	case <-framed:
	case <-t.closed:
		fail("the server closed the terminal stream")
	case <-time.After(timeout):
		t.close()
		fail("no first frame in %s", timeout)
	}
	return t
}

// awaitSession reads the reply of a request that starts a terminal stream. A slow
// session start sends running statuses before its session message. Each status
// extends the wait.
func awaitSession(conn *protocol.ClientConn) (*pb.OpenedSession, error) {
	for {
		conn.SetReadDeadline(time.Now().Add(timeout))
		message, err := conn.Receive()
		switch {
		case err != nil:
			return nil, err
		case message.GetStatus() != "":
			continue
		case message.GetSession() == nil:
			return nil, fmt.Errorf("unexpected reply %T %s", message.Body, message.GetError())
		}
		return message.GetSession(), nil
	}
}

func (t *terminal) read(framed chan struct{}) {
	defer close(t.closed)
	var first, exit sync.Once
	for {
		message, err := t.conn.Receive()
		if err != nil {
			return
		}
		switch b := message.Body.(type) {
		case *pb.Event_Frame:
			t.conn.Send(&pb.Control{Body: &pb.Control_FrameAck{FrameAck: b.Frame.Revision}})
			first.Do(func() { close(framed) })
		case *pb.Event_InputAck:
			t.receipts <- b.InputAck
		case *pb.Event_Exit:
			exit.Do(func() { close(t.exited) })
		}
	}
}

func (t *terminal) ping() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			t.conn.Send(&pb.Control{Body: &pb.Control_Ping{Ping: &pb.Empty{}}})
		case <-t.closed:
			return
		}
	}
}

// input writes text to the terminal and waits for its receipt.
func (t *terminal) input(text string) {
	t.inputs++
	id := fmt.Sprintf("seed-%d", t.inputs)
	check(t.conn.Send(&pb.Control{Body: &pb.Control_Input{Input: &pb.Keystrokes{Id: id, Data: []byte(text)}}}))
	select {
	case receipt := <-t.receipts:
		if receipt.Id != id || receipt.Error != "" {
			fail("input %q: receipt %q %s", text, receipt.Id, receipt.Error)
		}
	case <-t.closed:
		fail("input %q: the server closed the terminal stream", text)
	case <-time.After(timeout):
		fail("input %q: no receipt in %s", text, timeout)
	}
}

// wait waits until the process of the terminal ends.
func (t *terminal) wait() {
	select {
	case <-t.exited:
	case <-time.After(timeout):
		fail("session %s did not end in %s", t.session, timeout)
	}
}

// close leaves the view. The process continues.
func (t *terminal) close() {
	t.conn.Close()
	<-t.closed
}

// output waits until the recorded output of a session contains text count times. It
// reads the recording, because rendered frames repeat the text of a changed row.
func output(target client.Target, session history.SessionID, text string, count int) {
	// terminal_events reads the output of each terminal of the session, also of an ended
	// terminal that the server compacted.
	sql := "SELECT CAST(e.data AS TEXT) FROM runs AS r, terminal_events(r.id) AS e WHERE r.session_id='" +
		strings.ReplaceAll(string(session), "'", "''") + "' AND e.kind='output' ORDER BY e.seq"
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		var recorded strings.Builder
		for _, row := range queryRows(target, sql) {
			if chunk, ok := row[0].(string); ok {
				recorded.WriteString(chunk)
			}
		}
		if strings.Count(recorded.String(), text) >= count {
			return
		}
	}
	fail("session %s did not print %q %d time(s) in %s", session, text, count, timeout)
}
