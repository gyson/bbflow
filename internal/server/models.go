package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"bbflow/internal/plugin"
	"bbflow/internal/protocol"
)

type cachedModelList struct {
	list    protocol.ToolModels
	program string
	gen     int64
}

// modelLists keeps the last model list of each plugin ID until a refresh, a change of
// its program, or a plugin update/removal. Each ID has its own lock, so a slow list does
// not delay the list of another plugin.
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

func (m *modelLists) clear(kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, kind)
}

// toolModels returns the model list of a plugin. A static plugin returns its static
// catalog immediately with an empty Loaded time. A command-backed plugin runs its
// ModelLister on the first request, on refresh, after a program change, or after a
// plugin update. A failed command saves no list, so the next request runs it again.
func (s *Server) toolModels(ctx context.Context, kind string, refresh bool) (protocol.ToolModels, error) {
	reg, settings, err := s.registry()
	if err != nil {
		return protocol.ToolModels{}, err
	}
	plug := reg.Get(plugin.ID(kind))
	if plug == nil {
		if kind == "" || kind == plugin.Custom {
			return protocol.ToolModels{}, fmt.Errorf("Custom has no model list")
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
	lister, ok := plug.(plugin.ModelLister)
	if !ok {
		return protocol.ToolModels{}, fmt.Errorf("%s has no model list", m.Name)
	}
	program := toolPrograms(settings)[kind]
	gen := s.plugins.Load()
	lock := s.models.lock(kind)
	lock.Lock()
	defer lock.Unlock()
	s.models.mu.Lock()
	cached, found := s.models.entries[kind]
	found = found && cached.program == program && cached.gen == gen
	s.models.mu.Unlock()
	if found && !refresh {
		return cached.list, nil
	}
	catalog, err := lister.ListModels(ctx, cliRunner, program)
	if err != nil {
		return protocol.ToolModels{}, err
	}
	list := protocol.ToolModels{Catalog: catalog, Loaded: time.Now().UTC().Format(time.RFC3339)}
	if s.plugins.Load() == gen {
		s.models.mu.Lock()
		s.models.entries[kind] = cachedModelList{list: list, program: program, gen: gen}
		s.models.mu.Unlock()
	}
	return list, nil
}
