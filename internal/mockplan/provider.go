// Package mockplan supplies the current model plan from a local, embedded
// JSON fixture. There is no network call and no third-party dependency;
// the "model plan" is entirely mocked on disk.
package mockplan

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"time"

	"takeover/internal/domain"
)

//go:embed sample_plan.json
var samplePlanJSON []byte

// PlanProvider returns the model's current plan. The production
// implementation here is the local mock; the interface keeps the control
// service independent of how plans are sourced.
type PlanProvider interface {
	CurrentPlan() (domain.Plan, error)
	Source() string
}

// MockProvider serves the embedded fixture and stamps a fetch timestamp.
type MockProvider struct {
	fixture []byte
	source  string
	now     func() time.Time
}

// New returns a provider backed by the embedded sample_plan.json.
func New() *MockProvider {
	return &MockProvider{
		fixture: samplePlanJSON,
		source:  "local-mock:sample_plan.json",
		now:     time.Now,
	}
}

// NewFromFile builds a provider from an arbitrary local JSON file, useful
// for tests or alternative mock fixtures.
func NewFromFile(path string) (*MockProvider, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	var probe struct {
		Objective domain.Objective `json:"objective"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("mockplan: invalid fixture %s: %w", path, err)
	}
	return &MockProvider{
		fixture: data,
		source:  "local-mock:" + path,
		now:     time.Now,
	}, nil
}

// Source identifies where the plan came from.
func (m *MockProvider) Source() string { return m.source }

// CurrentPlan decodes the fixture and stamps the fetch time.
func (m *MockProvider) CurrentPlan() (domain.Plan, error) {
	var plan domain.Plan
	if err := json.Unmarshal(m.fixture, &plan); err != nil {
		return domain.Plan{}, fmt.Errorf("mockplan: decode fixture: %w", err)
	}
	plan.Source = m.source
	plan.FetchedAt = m.now().UTC()
	return plan, nil
}
