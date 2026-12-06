package plugin

import (
	"fmt"
	"slices"
)

// Registry holds all active built-in and external CLI plugins in deterministic order.
type Registry struct {
	byID map[ID]*Plugin
	all  []*Plugin
}

// New constructs a Registry from the built-in manifests (kept in their order) and the
// saved external manifests (kept in saved order). It validates each external manifest.
func New(builtins, externals []Manifest) (*Registry, error) {
	r := &Registry{
		byID: make(map[ID]*Plugin, len(builtins)+len(externals)),
		all:  make([]*Plugin, 0, len(builtins)+len(externals)),
	}
	add := func(m Manifest, origin Origin) {
		p := &Plugin{manifest: m, origin: origin}
		r.byID[m.ID] = p
		r.all = append(r.all, p)
	}
	for _, m := range builtins {
		add(m, OriginBuiltin)
	}
	for _, m := range externals {
		if err := ValidateManifest(m, OriginExternal); err != nil {
			return nil, fmt.Errorf("external plugin %q: %w", m.ID, err)
		}
		if _, dup := r.byID[m.ID]; dup {
			return nil, fmt.Errorf("duplicate plugin %q", m.ID)
		}
		add(m, OriginExternal)
	}
	return r, nil
}

// Get returns the active plugin with the ID, or nil if absent.
func (r *Registry) Get(id ID) *Plugin {
	return r.byID[id]
}

// All returns all active plugins: built-ins in registration order, then externals.
func (r *Registry) All() []*Plugin {
	return slices.Clone(r.all)
}

// Descriptors returns the client-facing capability descriptors of all active plugins.
func (r *Registry) Descriptors() []Descriptor {
	out := make([]Descriptor, len(r.all))
	for i, p := range r.all {
		out[i] = Describe(p)
	}
	return out
}

// TitlePlugins returns all active plugins with automatic title support, built-ins first
// then externals.
func (r *Registry) TitlePlugins() []*Plugin {
	var out []*Plugin
	for _, p := range r.all {
		if p.Manifest().HasTitle() {
			out = append(out, p)
		}
	}
	return out
}
