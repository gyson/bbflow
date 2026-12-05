package server

import (
	"context"
	"log"

	"bbflow/internal/history"
)

// compactTerminals compacts the ended terminals in the background: each terminal after
// it left the sessions, and each terminal that waits. It runs until the server stops.
// The server start compacted the earlier terminals before the server served, for a
// limited time. The first pass compacts the terminals that the start left.
func (s *Server) compactTerminals(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.compaction:
		}
		s.compactPass(ctx)
	}
}

// compactPass compacts the ended terminals that wait. Then it returns the freed pages
// of the database file to the system. A terminal that is still in the sessions can set
// quiet flags and save its screen, so its runs wait. Its end asks for the next pass.
func (s *Server) compactPass(ctx context.Context) {
	live := func(id history.SessionID) bool { return s.running(id) != nil }
	if _, _, err := s.store.CompactEnded(ctx, live); err != nil {
		if ctx.Err() != nil {
			return
		}
		// A terminal that failed keeps its rows, which every reader reads. The next end of
		// a terminal or the next server start tries again.
		log.Printf("cannot compact some ended terminals: %v", err)
	}
	if err := s.store.FreePages(ctx); err != nil && ctx.Err() == nil {
		log.Printf("cannot free the pages of the compacted terminals: %v", err)
	}
}

// compactLater asks for the compaction of the ended terminals.
func (s *Server) compactLater() {
	select {
	case s.compaction <- struct{}{}:
	default:
	}
}
