package capability

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var ErrUnknownModel = errors.New("unknown model")

type ProbeModel struct {
	Provider     string
	ModelID      string
	Name         string
	Capabilities Capabilities
}

type ModelChange struct {
	ModelID     string       `json:"model_id"`
	Name        string       `json:"name"`
	Revision    int64        `json:"revision"`
	Added       []Capability `json:"added_capabilities"`
	Removed     []Capability `json:"removed_capabilities"`
	ContextFrom int          `json:"context_from"`
	ContextTo   int          `json:"context_to"`
	Changed     bool         `json:"changed"`
}

type ProbeUpdate struct {
	Revision int64         `json:"revision"`
	ProbedAt time.Time     `json:"probed_at"`
	Changed  bool          `json:"changed"`
	Changes  []ModelChange `json:"changes"`
}

type Registry struct {
	mu       sync.RWMutex
	models   map[string]Model
	revision int64
	probedAt time.Time
	prober   string
}

func NewRegistry() *Registry {
	return &Registry{models: make(map[string]Model)}
}

func (r *Registry) ApplyProbe(provider string, probedAt time.Time, probed []ProbeModel) ProbeUpdate {
	r.mu.Lock()
	defer r.mu.Unlock()

	next := make(map[string]Model, len(probed))
	changes := make([]ModelChange, 0)
	for _, item := range probed {
		model := Model{
			ID:           item.ModelID,
			Provider:     item.Provider,
			Name:         item.Name,
			Capabilities: item.Capabilities.Clone(),
			ProbedAt:     probedAt,
			Fingerprint:  item.Capabilities.Fingerprint(),
		}
		next[model.ID] = model
		if previous, ok := r.models[model.ID]; ok {
			added, removed := capabilityDiff(previous.Capabilities, model.Capabilities)
			changed := len(added) > 0 || len(removed) > 0 ||
				previous.Capabilities.ContextLength != model.Capabilities.ContextLength
			if changed {
				changes = append(changes, ModelChange{
					ModelID:     model.ID,
					Name:        model.Name,
					Added:       added,
					Removed:     removed,
					ContextFrom: previous.Capabilities.ContextLength,
					ContextTo:   model.Capabilities.ContextLength,
					Changed:     true,
				})
			}
		} else {
			changes = append(changes, ModelChange{
				ModelID:     model.ID,
				Name:        model.Name,
				Added:       model.Capabilities.Names(),
				ContextFrom: 0,
				ContextTo:   model.Capabilities.ContextLength,
				Changed:     true,
			})
		}
	}

	for id, previous := range r.models {
		if _, ok := next[id]; !ok {
			changes = append(changes, ModelChange{
				ModelID:     id,
				Name:        previous.Name,
				Removed:     previous.Capabilities.Names(),
				ContextFrom: previous.Capabilities.ContextLength,
				Changed:     true,
			})
		}
	}

	revisionChanged := len(changes) > 0
	if revisionChanged {
		r.revision++
		if r.revision == 0 {
			r.revision = 1
		}
	}
	r.models = next
	r.probedAt = probedAt
	r.prober = provider
	sort.Slice(changes, func(i, j int) bool { return changes[i].ModelID < changes[j].ModelID })
	for index := range changes {
		changes[index].Revision = r.revision
	}

	return ProbeUpdate{
		Revision: r.revision,
		ProbedAt: probedAt,
		Changed:  revisionChanged,
		Changes:  changes,
	}
}

func capabilityDiff(from, to Capabilities) ([]Capability, []Capability) {
	added := make([]Capability, 0)
	removed := make([]Capability, 0)
	for _, value := range orderedCapabilities {
		if value == ContextLength {
			continue
		}
		if !from.Supports(value) && to.Supports(value) {
			added = append(added, value)
		}
		if from.Supports(value) && !to.Supports(value) {
			removed = append(removed, value)
		}
	}
	return added, removed
}

func (r *Registry) Snapshot() ([]Model, int64, time.Time) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	models := make([]Model, 0, len(r.models))
	for _, model := range r.models {
		model.Capabilities = model.Capabilities.Clone()
		models = append(models, model)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Provider != models[j].Provider {
			return models[i].Provider < models[j].Provider
		}
		return models[i].ID < models[j].ID
	})
	return models, r.revision, r.probedAt
}

func (r *Registry) Lookup(id string) (Model, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	model, ok := r.models[id]
	if ok {
		model.Capabilities = model.Capabilities.Clone()
	}
	return model, ok
}

func (r *Registry) Revision() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.revision
}

func (r *Registry) Prober() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.prober
}

func (r *Registry) ProbedAt() time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.probedAt
}
