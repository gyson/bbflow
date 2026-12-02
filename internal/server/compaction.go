package server

import (
	"context"
	"log"
)

// compactTerminals compacts the ended terminals in the background: each terminal after
// it ends, and each terminal that waits. It then returns the freed pages of the database
// file to the system. It runs until the server stops. The server start compacted the
// earlier terminals before the server served.
func (s *Server) compactTerminals(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.compaction:
		}
		if _, _, err := s.store.CompactEnded(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			// The terminal keeps its rows, which every reader reads. The next end of a
			// terminal or the next server start tries again.
			log.Printf("cannot compact the ended terminals: %v", err)
			continue
		}
		if err := s.store.FreePages(ctx); err != nil && ctx.Err() == nil {
			log.Printf("cannot free the pages of the compacted terminals: %v", err)
		}
	}
}

// compactLater asks for the compaction of the ended terminals.
func (s *Server) compactLater() {
	select {
	case s.compaction <- struct{}{}:
	default:
	}
}
