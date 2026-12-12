package history

// TerminalPage reads the original display events of one run from the start of its
// recording: its start, resize, and output events. Never start at an arbitrary byte
// offset. Cursor state and split escape sequences depend on earlier output. Each run has
// its own terminal, so never combine the events of two runs. A page has at most 64 rows,
// or the events of one block of a compacted run. Release the database between pages to
// let other history operations continue. No events means the end.
func (s *Store) TerminalPage(sessionID SessionID, runID RunID, after, through int64) ([]Event, error) {
	page, err := recordingPage(sqlSource{s.db, sessionID, runID}, displayKinds, after, through)
	if err != nil {
		return nil, err
	}
	events := make([]Event, len(page))
	for i, e := range page {
		events[i] = e.event(sessionID, runID)
	}
	return events, nil
}

// chatKinds are the events of a chat turn that ran without a PTY. They stay rows.
var chatKinds = kindSet{EventStdin, EventStdout, EventStderr}

// ChatPage reads the stdin, stdout, and stderr events of a chat turn after the event
// sequence after and through the sequence through, in sequence order. A page has at most
// 64 events. No events means the end.
func (s *Store) ChatPage(sessionID SessionID, runID RunID, after, through int64) ([]Event, error) {
	page, err := sqlSource{s.db, sessionID, runID}.rows(chatKinds, after, through)
	if err != nil {
		return nil, err
	}
	events := make([]Event, len(page))
	for i, e := range page {
		events[i] = e.event(sessionID, runID)
	}
	return events, nil
}
