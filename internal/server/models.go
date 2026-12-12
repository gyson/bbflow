package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

// A CLI can learn new models without an update. A request without refresh reuses a
// list that is less than modelListFresh old.
const modelListFresh = 10 * time.Minute

type cachedModelList struct {
	list    protocol.ToolModels
	program string
	gen     int64
	loaded  time.Time
}

// modelLists keeps the last model list of each plugin ID until it expires, a refresh, a
// change of its program, or a new plugin revision. Each ID has its own lock, so a slow
// list does not delay the list of another plugin.
type modelLists struct {
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
	entries map[string]cachedModelList
}

func (m *modelLists) lock(kind string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks == nil {
		m.locks, m.entries = map[string]*sync.Mutex{}, map[string]cachedModelList{}
	}
	if m.locks[kind] == nil {
		m.locks[kind] = &sync.Mutex{}
	}
	return m.locks[kind]
}

// toolModels returns the model list of a plugin. A static plugin returns its static
// catalog immediately with an empty Loaded time. A command-backed plugin runs its
// models.command on the first request, after the list expires, on refresh, after a
// program change, or after a new plugin revision. A failed command saves no list, so the
// next request runs it again.
func (s *Server) toolModels(ctx context.Context, kind string, refresh bool) (protocol.ToolModels, error) {
	// The revision comes before the manifests, so a list of an old manifest never gets a
	// new revision.
	gen := s.plugins.Load()
	reg, settings, err := s.registry()
	if err != nil {
		return protocol.ToolModels{}, err
	}
	plug := reg.Get(plugin.ID(kind))
	if plug == nil {
		if kind == "" {
			return protocol.ToolModels{}, errors.New("Shell has no model list")
		}
		return protocol.ToolModels{}, fmt.Errorf("%s has no model list", kind)
	}
	m := plug.Manifest()
	if m.Models == nil {
		return protocol.ToolModels{}, fmt.Errorf("%s has no model list", m.Name)
	}
	if m.Models.Source == plugin.SourceStatic {
		return protocol.ToolModels{Catalog: plugin.StaticCatalog(m)}, nil
	}
	program := toolPrograms(settings)[kind]
	lock := s.models.lock(kind)
	lock.Lock()
	defer lock.Unlock()
	s.models.mu.Lock()
	cached, found := s.models.entries[kind]
	found = found && cached.program == program && cached.gen == gen && time.Since(cached.loaded) < modelListFresh
	s.models.mu.Unlock()
	if found && !refresh {
		return cached.list, nil
	}
	catalog, err := plug.ListModels(ctx, CLIRunner{}, program)
	if err != nil {
		return protocol.ToolModels{}, err
	}
	loaded := time.Now()
	list := protocol.ToolModels{Catalog: catalog, Loaded: loaded.UTC().Format(time.RFC3339)}
	if s.plugins.Load() == gen {
		s.models.mu.Lock()
		s.models.entries[kind] = cachedModelList{list: list, program: program, gen: gen, loaded: loaded}
		s.models.mu.Unlock()
	}
	return list, nil
}
