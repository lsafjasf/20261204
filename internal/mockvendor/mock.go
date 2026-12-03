package mockvendor

import (
	"context"
	"fmt"
	"sync"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/provider"
)

type modelSpec struct {
	ID      string
	Name    string
	Stable  capability.Capabilities
	Drifted capability.Capabilities
}

type Mock struct {
	mu      sync.RWMutex
	drifted bool
	models  []modelSpec
}

func New() *Mock {
	return &Mock{
		models: []modelSpec{
			{
				ID:   "aurora-7b",
				Name: "Aurora 7B",
				Stable: capability.Capabilities{
					ToolCalling: true, Streaming: true, StructuredJSON: true,
					Multimodal: true, ContextLength: 32768,
				},
				Drifted: capability.Capabilities{
					ToolCalling: true, Streaming: true, StructuredJSON: true,
					Multimodal: false, ContextLength: 24576,
				},
			},
			{
				ID:   "sprint-3b",
				Name: "Sprint 3B",
				Stable: capability.Capabilities{
					ToolCalling: false, Streaming: true, StructuredJSON: true,
					Multimodal: false, ContextLength: 8192,
				},
				Drifted: capability.Capabilities{
					ToolCalling: true, Streaming: false, StructuredJSON: true,
					Multimodal: false, ContextLength: 8192,
				},
			},
			{
				ID:   "vision-4b",
				Name: "Vision 4B",
				Stable: capability.Capabilities{
					ToolCalling: false, Streaming: true, StructuredJSON: true,
					Multimodal: true, ContextLength: 16384,
				},
				Drifted: capability.Capabilities{
					ToolCalling: false, Streaming: true, StructuredJSON: false,
					Multimodal: true, ContextLength: 12288,
				},
			},
			{
				ID:   "pocket-1b",
				Name: "Pocket 1B",
				Stable: capability.Capabilities{
					ToolCalling: false, Streaming: false, StructuredJSON: true,
					Multimodal: false, ContextLength: 2048,
				},
				Drifted: capability.Capabilities{
					ToolCalling: false, Streaming: false, StructuredJSON: true,
					Multimodal: false, ContextLength: 2048,
				},
			},
		},
	}
}

func (m *Mock) Name() string {
	return "local-mock"
}

func (m *Mock) Drifted() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.drifted
}

func (m *Mock) SetDrift(enabled bool) {
	m.mu.Lock()
	m.drifted = enabled
	m.mu.Unlock()
}

func (m *Mock) Probe(ctx context.Context) ([]capability.ProbeModel, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]capability.ProbeModel, 0, len(m.models))
	for _, spec := range m.models {
		caps := spec.Stable
		if m.drifted {
			caps = spec.Drifted
		}
		result = append(result, capability.ProbeModel{
			Provider:     m.Name(),
			ModelID:      spec.ID,
			Name:         spec.Name,
			Capabilities: caps,
		})
	}
	return result, nil
}

func (m *Mock) model(id string) (modelSpec, capability.Capabilities, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, spec := range m.models {
		if spec.ID != id {
			continue
		}
		caps := spec.Stable
		if m.drifted {
			caps = spec.Drifted
		}
		return spec, caps, nil
	}
	return modelSpec{}, capability.Capabilities{}, fmt.Errorf("mock model %q not found", id)
}

func validateRequest(req provider.CompletionRequest, caps capability.Capabilities) error {
	if len(req.Tools) > 0 && !caps.ToolCalling {
		return fmt.Errorf("%w: tools", provider.ErrIncompatibleParameter)
	}
	if req.Structured != nil && !caps.StructuredJSON {
		return fmt.Errorf("%w: response_format", provider.ErrIncompatibleParameter)
	}
	if len(req.Images) > 0 && !caps.Multimodal {
		return fmt.Errorf("%w: images", provider.ErrIncompatibleParameter)
	}
	if req.Stream && !caps.Streaming {
		return fmt.Errorf("%w: stream", provider.ErrIncompatibleParameter)
	}
	if caps.ContextLength > 0 && req.ContextLength > caps.ContextLength {
		return fmt.Errorf("%w: %d > %d", provider.ErrContextExceeded, req.ContextLength, caps.ContextLength)
	}
	return nil
}
