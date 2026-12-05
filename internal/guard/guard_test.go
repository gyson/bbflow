package guard

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

// logBuffer holds the log of one test. A goroutine of Go writes it while the test reads
// it.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// capture sends the log to a buffer for one test.
func capture(t *testing.T) *logBuffer {
	t.Helper()
	buf := &logBuffer{}
	writer, flags := log.Writer(), log.Flags()
	log.SetOutput(buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
	return buf
}

func TestRunReturnsNilWithoutPanic(t *testing.T) {
	logged := capture(t)
	called := false
	if err := Run("a task", func() { called = true }); err != nil || !called {
		t.Fatalf("Run = %v, called %v; want nil and a call", err, called)
	}
	if logged.String() != "" {
		t.Fatalf("Run logged %q without a panic", logged)
	}
}

func TestRunReturnsPanicAsError(t *testing.T) {
	logged := capture(t)
	err := Run("the row log of session 1", func() {
		var rows []int
		_ = rows[3]
	})
	if err == nil || !strings.Contains(err.Error(), "the row log of session 1 failed with an internal error") {
		t.Fatalf("Run = %v; want an error that names the task", err)
	}
	// The log has the cause and the stack. The error for a view has neither.
	for _, want := range []string{"the row log of session 1: panic:", "index out of range", "guard_test.go"} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("log %q does not contain %q", logged, want)
		}
	}
	if strings.Contains(err.Error(), "index out of range") {
		t.Errorf("error %q shows the cause of the panic", err)
	}
}

func TestRunUnlocksDeferredCalls(t *testing.T) {
	capture(t)
	released := false
	Run("a task", func() {
		defer func() { released = true }()
		panic("stop")
	})
	if !released {
		t.Fatal("a deferred call of the function did not run")
	}
}

func TestGoContainsPanic(t *testing.T) {
	logged := capture(t)
	done := make(chan struct{})
	Go("a background job", func() {
		defer close(done)
		panic("stop")
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the goroutine did not run")
	}
	// The process is still here. Wait until the goroutine wrote the log.
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(logged.String(), "a background job: panic: stop"); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("log %q does not report the panic", logged)
		}
	}
}
