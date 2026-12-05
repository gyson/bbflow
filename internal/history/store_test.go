package history

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func create(t *testing.T, s *Store) Session {
	t.Helper()
	item, err := s.CreateSession("Synthetic", t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func appendText(t *testing.T, s *Store, sid SessionID, text string) Event {
	t.Helper()
	e, err := s.Append(sid, "fixture", "output", []byte(text), text)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSplitTerminalBytesPreserveDerivedTextAndEvidence(t *testing.T) {
	s := testStore(t)
	session := create(t, s)
	p := &Text{}
	chunks := [][]byte{[]byte("\x1b[3"), []byte("2mHello blue"), []byte("berry \x1b]0;ignore"), []byte(" title\x07"), {0xe4, 0xbd}, {0xa0, 0xe5, 0xa5, 0xbd}, []byte("\x1b[0m\rnext")}
	var all []byte
	var projection string
	for _, data := range chunks {
		all = append(all, data...)
		text := p.Push(data)
		projection += text
		if _, err := s.Append(session.ID, "run", "output", data, text); err != nil {
			t.Fatal(err)
		}
	}
	if projection != "Hello blueberry 你好\nnext" {
		t.Fatalf("wrong projection: %q", projection)
	}
	events, _ := recordedEvents(t, s, session.ID)
	var raw []byte
	for _, e := range events {
		raw = append(raw, e.Data...)
	}
	if !bytes.Equal(all, raw) {
		t.Fatal("raw bytes changed")
	}

}

func TestSQLiteReopenPreservesSessionRunAndEvidence(t *testing.T) {
	store := testStore(t)
	session := create(t, store)
	run, err := store.NewRun(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	output := []byte("\x1b[32msaved café\x1b[0m\r\n")
	parser := &Text{}
	for _, item := range []struct {
		kind EventKind
		raw  []byte
		text string
	}{
		{"start", []byte(`{"command":["/bin/example","--test"],"workspace":"/tmp","cols":80,"rows":24}`), ""},
		{"input", []byte("request\r\x03\x00"), ""},
		{"output", output, parser.Push(output)},
		{"resize", []byte(`{"rows":40,"cols":120}`), ""},
	} {
		if _, err = store.Append(session.ID, run.ID, item.kind, item.raw, item.text); err != nil {
			t.Fatal(err)
		}
	}
	// The end of the run saves its row and appends its run event, a copy of the row, in
	// one transaction.
	run.Status, run.Ended, run.Detail = "exited", Now(), "exit status 7"
	if err = store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	before, err := recordedEvents(t, store, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var copied Run
	if last := before[len(before)-1]; len(before) != 5 || last.Kind != "run" || last.RunID != run.ID || json.Unmarshal(last.Data, &copied) != nil || copied != *run {
		t.Fatalf("wrong run event: %+v", before)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.Session(session.ID)
	session.Run = run
	if err != nil || !reflect.DeepEqual(got, session) {
		t.Fatalf("lost session or run: %+v %v", got, err)
	}
	after, err := recordedEvents(t, reopened, session.ID)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("lost recorded evidence: %+v %v", after, err)
	}
	matches, err := reopened.Query(context.Background(), "SELECT seq FROM events WHERE session_id='"+string(session.ID)+"' AND text LIKE '%saved café%'")
	if err != nil || len(matches.Rows) != 1 || matches.Rows[0][0] != before[2].Seq {
		t.Fatalf("lost search evidence: %+v %v", matches, err)
	}
}

func TestStartupMarksUnfinishedRunsWithoutRepeatingNotices(t *testing.T) {
	s := testStore(t)
	for _, status := range []RunStatus{"starting", "running", "exited"} {
		t.Run(string(status), func(t *testing.T) {
			item := create(t, s)
			run, err := s.NewRun(item.ID)
			if err != nil {
				t.Fatal(err)
			}
			run.Status = status
			if err = s.SaveRun(run); err != nil {
				t.Fatal(err)
			}
			if err = s.MarkInterrupted(); err != nil {
				t.Fatal(err)
			}
			first, err := s.LatestRun(item.ID)
			if err != nil {
				t.Fatal(err)
			}
			if status == "exited" {
				if !reflect.DeepEqual(first, run) {
					t.Fatal("changed finished run", first)
				}
			} else if first.Status != "interrupted" || first.Ended == "" || !strings.Contains(first.Detail, "unknown") {
				t.Fatal("lost interrupted state", first)
			}
			if err = s.MarkInterrupted(); err != nil {
				t.Fatal(err)
			}
			second, err := s.LatestRun(item.ID)
			if err != nil || !reflect.DeepEqual(first, second) {
				t.Fatal("startup changed prior state", second, err)
			}
			events, err := recordedEvents(t, s, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			// The first event is the run event of the saved status.
			if status == "exited" {
				if len(events) != 1 || events[0].Kind != "run" {
					t.Fatal("added notice to finished run", events)
				}
			} else if len(events) != 2 || events[1].Kind != "notice" || events[1].RunID != run.ID {
				t.Fatal("wrong interruption notice", events)
			}
		})
	}
}

func TestConcurrentFirstOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.sqlite")
	start := make(chan struct{})
	results := make(chan error, 4)
	for range cap(results) {
		go func() {
			<-start
			store, err := Open(path)
			if err == nil {
				_, err = store.CreateSession("Concurrent run", "/tmp", "")
				store.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listed, err := store.ListSessions(SessionFilter{Limit: 100})
	sessions := listed.Sessions
	if err != nil || len(sessions) != cap(results) {
		t.Fatal("concurrent initialization lost sessions", sessions, err)
	}
}

// Read evidence through the same SQL path used by the CLI.
func recordedEvents(t *testing.T, store *Store, id SessionID) ([]Event, error) {
	t.Helper()
	result, err := store.Query(context.Background(), "SELECT "+eventColumns+" FROM events WHERE session_id='"+string(id)+"' ORDER BY seq")
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(result.Rows))
	for _, row := range result.Rows {
		events = append(events, Event{Seq: row[0].(int64), SessionID: SessionID(row[1].(string)), RunID: RunID(row[2].(string)), Kind: EventKind(row[3].(string)), Data: row[4].([]byte), Text: row[5].(string), Created: row[6].(string)})
	}
	return events, nil
}

func TestServerPortSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if port, err := s.Port(); err != nil || port != 0 {
		t.Fatal("a new archive has a saved port", port, err)
	}
	for _, invalid := range []int{0, -1, 65536} {
		if err := s.SavePort(invalid); err == nil {
			t.Fatal("saved an invalid port", invalid)
		}
	}
	if err := s.SavePort(49152); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if port, err := s.Port(); err != nil || port != 49152 {
		t.Fatal("lost the saved port", port, err)
	}
}
