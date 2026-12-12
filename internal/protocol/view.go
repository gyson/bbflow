package protocol

import (
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	pb "bbflow/internal/gen/bbflow/v1"
)

type Conn = Stream[pb.Control, pb.Event]
type ClientConn = Stream[pb.Event, pb.Control]

// Stream serializes writes from the view and its control reader. Cancel must
// interrupt a blocked read or write, including during server shutdown.
type Stream[In, Out any] struct {
	Read   func() (*In, error)
	Write  func(*Out) error
	Cancel func()
	send   sync.Mutex
	mu     sync.Mutex
	timer  *time.Timer
	closed bool
}

func (c *Stream[In, Out]) Close() error {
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

func (c *Stream[In, Out]) SetReadDeadline(t time.Time) error {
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

func (c *Stream[In, Out]) Send(m *Out) error {
	c.send.Lock()
	defer c.send.Unlock()
	timeout := time.AfterFunc(5*time.Second, func() { c.Close() })
	defer timeout.Stop()
	return c.Write(m)
}

func (c *Stream[In, Out]) Receive() (*In, error) { return c.Read() }

// WireText makes external program output safe for Protobuf string fields.
// Apply it only when building a message so the archive retains the original bytes.
func WireText(s string) string {
	return strings.ToValidUTF8(s, "\uFFFD")
}

func WireSize(s Size) *pb.Size { return &pb.Size{Rows: uint32(s.Rows), Cols: uint32(s.Cols)} }

func ReadSize(s *pb.Size) (Size, error) {
	if s == nil || s.Rows > math.MaxUint16 || s.Cols > math.MaxUint16 {
		return Size{}, errors.New("invalid terminal size")
	}
	return Size{Rows: uint16(s.Rows), Cols: uint16(s.Cols)}, nil
}
