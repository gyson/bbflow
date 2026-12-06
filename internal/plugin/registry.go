package plugin

import (
	"fmt"
	"slices"
)

// Registry holds all active built-in and external CLI plugins in deterministic order.
type Registry struct {
	byID      map[ID]Plugin
	builtins  []Plugin
	externals []Plugin
	all       []Plugin
}

// New constructs a Registry from built-in plugins (kept in registration order) and
// validated external manifests (kept in saved order).
func New(builtins []Plugin, externals []Manifest) (*Registry, error) {
	r := &Registry{
		byID:      make(map[ID]Plugin, len(builtins)+len(externals)),
		builtins:  make([]Plugin, 0, len(builtins)),
		externals: make([]Plugin, 0, len(externals)),
		all:       make([]Plugin, 0, len(builtins)+len(externals)),
	}
	for _, p := range builtins {
		if p.Origin() != OriginBuiltin {
			return nil, fmt.Errorf("built-in plugin %q has origin %q", p.Manifest().ID, p.Origin())
		}
		m := p.Manifest()
		if err := ValidateManifest(m, OriginBuiltin); err != nil {
			return nil, fmt.Errorf("built-in plugin %q: %w", m.ID, err)
		}
		if _, dup := r.byID[m.ID]; dup {
			return nil, fmt.Errorf("duplicate built-in plugin %q", m.ID)
		}
		r.byID[m.ID] = p
		r.builtins = append(r.builtins, p)
		r.all = append(r.all, p)
	}
	for _, m := range externals {
		ext, err := NewExternal(m)
		if err != nil {
			return nil, fmt.Errorf("external plugin %q: %w", m.ID, err)
		}
		if _, dup := r.byID[m.ID]; dup {
			return nil, fmt.Errorf("duplicate plugin %q", m.ID)
		}
		r.byID[m.ID] = ext
		r.externals = append(r.externals, ext)
		r.all = append(r.all, ext)
	}
	return r, nil
}

// Get returns the active plugin with the ID, or nil if absent.
func (r *Registry) Get(id ID) Plugin {
	if r == nil {
		return nil
	}
	return r.byID[id]
}

// All returns all active plugins: built-ins in registration order, then externals.
func (r *Registry) All() []Plugin {
	if r == nil {
		return nil
	}
	return slices.Clone(r.all)
}

// Builtins returns the built-in plugins in registration order.
func (r *Registry) Builtins() []Plugin {
	if r == nil {
		return nil
	}
	return slices.Clone(r.builtins)
}

// Externals returns the installed external plugins.
func (r *Registry) Externals() []Plugin {
	if r == nil {
		return nil
	}
	return slices.Clone(r.externals)
}

// Descriptors returns the client-facing capability descriptors of all active plugins.
func (r *Registry) Descriptors() []Descriptor {
	if r == nil {
		return []Descriptor{}
	}
	out := make([]Descriptor, len(r.all))
	for i, p := range r.all {
		out[i] = Describe(p)
	}
	return out
}

// SessionPlugins returns all active plugins with session support, built-ins first then externals.
func (r *Registry) SessionPlugins() []Plugin {
	if r == nil {
		return nil
	}
	var out []Plugin
	for _, p := range r.all {
		if p.Manifest().HasSession() {
			out = append(out, p)
		}
	}
	return out
}

// TitlePlugins returns all active plugins with automatic title support, built-ins first
// then externals.
func (r *Registry) TitlePlugins() []Plugin {
	if r == nil {
		return nil
	}
	var out []Plugin
	for _, p := range r.all {
		if p.Manifest().HasTitle() {
			out = append(out, p)
		}
	}
	return out
}
