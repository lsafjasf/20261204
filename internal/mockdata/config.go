package mockdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"searchfault/internal/faults"
)

type Config struct {
	Indexes      IndexCatalog
	StageTimings StageTimingCatalog
	Repairs      RepairCatalog
	Scenarios    []Scenario
	Sources      Sources
}

type Sources struct {
	Timings     string `json:"timings"`
	Suggestions string `json:"suggestions"`
}

type IndexCatalog struct {
	DefaultIndex  string            `json:"default_index"`
	DefaultTenant string            `json:"default_tenant"`
	Indexes       []IndexDefinition `json:"indexes"`
}

type IndexDefinition struct {
	Name           string     `json:"name"`
	Title          string     `json:"title"`
	Status         string     `json:"status"`
	AllowedTenants []string   `json:"allowed_tenants"`
	RerankMode     string     `json:"rerank_mode"`
	Documents      []Document `json:"documents"`
}

type Document struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Terms []string `json:"terms,omitempty"`
}

func (c *IndexCatalog) Lookup(name string) (IndexDefinition, bool) {
	for _, index := range c.Indexes {
		if index.Name == name {
			return index, true
		}
	}
	return IndexDefinition{}, false
}

func (c *IndexCatalog) Names() []string {
	names := make([]string, 0, len(c.Indexes))
	for _, index := range c.Indexes {
		names = append(names, index.Name)
	}
	return names
}

type StageTimingCatalog struct {
	Stages map[faults.StageName]StageTiming `json:"stages"`
}

type StageTiming struct {
	DurationMS int64 `json:"duration_ms"`
}

type RepairCatalog struct {
	Failures map[faults.FailureKind]RepairRule `json:"failures"`
}

type RepairRule struct {
	Label            string             `json:"label"`
	AffectedStages   []faults.StageName `json:"affected_stages"`
	SuggestedActions []string           `json:"suggested_actions"`
	AutoFix          AutoFix            `json:"auto_fix"`
}

type AutoFix struct {
	Query      string `json:"query,omitempty"`
	Index      string `json:"index,omitempty"`
	Tenant     string `json:"tenant,omitempty"`
	RerankMode string `json:"rerank_mode,omitempty"`
}

func (f AutoFix) Apply(in faults.SearchRequest) faults.SearchRequest {
	if f.Query != "" {
		in.Query = f.Query
	}
	if f.Index != "" {
		in.Index = f.Index
	}
	if f.Tenant != "" {
		in.Tenant = f.Tenant
	}
	if f.RerankMode != "" {
		in.RerankMode = f.RerankMode
	}
	return in
}

type Scenario struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Request     faults.SearchRequest `json:"request"`
}

func Load(dir string) (*Config, error) {
	indexPath := filepath.Join(dir, "indexes.json")
	timingPath := filepath.Join(dir, "stage_timings.json")
	repairPath := filepath.Join(dir, "repair_suggestions.json")
	scenarioPath := filepath.Join(dir, "demo_scenarios.json")

	var indexes IndexCatalog
	if err := decodeFile(indexPath, &indexes); err != nil {
		return nil, err
	}
	var timings StageTimingCatalog
	if err := decodeFile(timingPath, &timings); err != nil {
		return nil, err
	}
	var repairs RepairCatalog
	if err := decodeFile(repairPath, &repairs); err != nil {
		return nil, err
	}
	var scenarios []Scenario
	if err := decodeOptionalFile(scenarioPath, &scenarios); err != nil {
		return nil, err
	}

	config := &Config{
		Indexes:      indexes,
		StageTimings: timings,
		Repairs:      repairs,
		Scenarios:    scenarios,
		Sources: Sources{
			Timings:     timingPath,
			Suggestions: repairPath,
		},
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return config, nil
}

func (c *Config) Validate() error {
	if len(c.Indexes.Indexes) == 0 {
		return errors.New("mock data has no indexes")
	}
	if c.Indexes.DefaultIndex == "" {
		return errors.New("mock data default_index is required")
	}
	if _, ok := c.Indexes.Lookup(c.Indexes.DefaultIndex); !ok {
		return fmt.Errorf("default index %q is not defined", c.Indexes.DefaultIndex)
	}
	seen := make(map[string]bool, len(c.Indexes.Indexes))
	for _, index := range c.Indexes.Indexes {
		if index.Name == "" {
			return errors.New("mock index name is required")
		}
		if seen[index.Name] {
			return fmt.Errorf("duplicate mock index %q", index.Name)
		}
		seen[index.Name] = true
		switch index.Status {
		case "ready", "missing":
		default:
			return fmt.Errorf("index %q has unsupported status %q", index.Name, index.Status)
		}
		switch index.RerankMode {
		case "healthy", "faulty":
		default:
			return fmt.Errorf("index %q has unsupported rerank_mode %q", index.Name, index.RerankMode)
		}
		if len(index.AllowedTenants) == 0 {
			return fmt.Errorf("index %q has no allowed tenants", index.Name)
		}
	}
	for _, stage := range faults.StageOrder {
		timing, ok := c.StageTimings.Stages[stage]
		if !ok {
			return fmt.Errorf("mock timing for stage %q is missing", stage)
		}
		if timing.DurationMS < 0 {
			return fmt.Errorf("mock timing for stage %q is negative", stage)
		}
	}
	for _, kind := range faults.FailureKinds {
		rule, ok := c.Repairs.Failures[kind]
		if !ok {
			return fmt.Errorf("mock repair rule for failure %q is missing", kind)
		}
		if len(rule.AffectedStages) == 0 {
			return fmt.Errorf("mock repair rule for failure %q has no affected stages", kind)
		}
		if len(rule.SuggestedActions) == 0 {
			return fmt.Errorf("mock repair rule for failure %q has no suggested actions", kind)
		}
		for _, stage := range rule.AffectedStages {
			if !stage.Valid() {
				return fmt.Errorf("mock repair rule for failure %q has invalid stage %q", kind, stage)
			}
		}
	}
	for _, scenario := range c.Scenarios {
		if scenario.ID == "" {
			return errors.New("demo scenario id is required")
		}
		if err := scenario.Request.Validate(); err != nil {
			return fmt.Errorf("demo scenario %q: %w", scenario.ID, err)
		}
	}
	return nil
}

func (c *Config) Defaults() (index, tenant string) {
	return c.Indexes.DefaultIndex, c.Indexes.DefaultTenant
}

func (c *Config) Timing(stage faults.StageName) int64 {
	return c.StageTimings.Stages[stage].DurationMS
}

func (c *Config) RepairRule(kind faults.FailureKind) (RepairRule, bool) {
	rule, ok := c.Repairs.Failures[kind]
	return rule, ok
}

func (c *Config) AllTenants() []string {
	seen := make(map[string]bool)
	var tenants []string
	for _, index := range c.Indexes.Indexes {
		for _, tenant := range index.AllowedTenants {
			if tenant == "*" {
				continue
			}
			if !seen[tenant] {
				seen[tenant] = true
				tenants = append(tenants, tenant)
			}
		}
	}
	return tenants
}

func decodeFile(path string, into any) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read mock %s: %w", path, err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("decode mock %s: %w", path, err)
	}
	if err := ensureEOF(decoder); err != nil {
		return fmt.Errorf("decode mock %s: %w", path, err)
	}
	return nil
}

func decodeOptionalFile(path string, into any) error {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat mock %s: %w", path, err)
	}
	return decodeFile(path, into)
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("trailing JSON content")
}

func NormalizeTenant(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
