package registry

import (
	"errors"
	"sort"
)

type Cost struct {
	Currency string `json:"currency"`
	PerCall  int    `json:"perCall"`
	Tier     string `json:"tier"`
}

type Latency struct {
	P50Millis int `json:"p50Millis"`
	P95Millis int `json:"p95Millis"`
	TimeoutMs int `json:"timeoutMs"`
}

type OutputContract struct {
	Schema     string `json:"schema"`
	Format     string `json:"format"`
	Version    string `json:"version"`
	SamplePath string `json:"samplePath"`
}

type Tool struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Vendor         string         `json:"vendor"`
	Version        string         `json:"version"`
	Capabilities   []string       `json:"capabilities"`
	Keywords       []string       `json:"keywords"`
	RequiredScopes []string       `json:"requiredScopes"`
	Cost           Cost           `json:"cost"`
	Latency        Latency        `json:"latency"`
	OutputContract OutputContract `json:"outputContract"`
	Deprecated     bool           `json:"deprecated"`
}

type Registry struct {
	SchemaVersion string `json:"schemaVersion"`
	UpdatedAt     string `json:"updatedAt"`
	Tools         []Tool `json:"tools"`
}

func (r *Registry) Find(id string) (Tool, bool) {
	for _, tool := range r.Tools {
		if tool.ID == id {
			return tool, true
		}
	}
	return Tool{}, false
}

func (t Tool) CapabilitySet() map[string]bool {
	set := make(map[string]bool, len(t.Capabilities))
	for _, capability := range t.Capabilities {
		set[capability] = true
	}
	return set
}

func (t Tool) ScopeSet() map[string]bool {
	set := make(map[string]bool, len(t.RequiredScopes))
	for _, scope := range t.RequiredScopes {
		set[scope] = true
	}
	return set
}

func sortedUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		seen[value] = true
	}
	out := make([]string, 0, len(seen))
	for value := range seen {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func validate(reg *Registry) error {
	var errs []error
	if reg.SchemaVersion == "" {
		errs = append(errs, errors.New("registry.schemaVersion is required"))
	}
	if len(reg.Tools) == 0 {
		errs = append(errs, errors.New("registry.tools must not be empty"))
	}
	ids := make(map[string]bool)
	for i := range reg.Tools {
		tool := &reg.Tools[i]
		if tool.ID == "" {
			errs = append(errs, errors.New("tool.id is required"))
			continue
		}
		if ids[tool.ID] {
			errs = append(errs, errors.New("duplicate tool id: "+tool.ID))
		}
		ids[tool.ID] = true
		if tool.Version == "" {
			errs = append(errs, errors.New("tool "+tool.ID+" missing version"))
		}
		if len(tool.Capabilities) == 0 {
			errs = append(errs, errors.New("tool "+tool.ID+" has no capabilities"))
		}
		if tool.OutputContract.Schema == "" || tool.OutputContract.Format == "" {
			errs = append(errs, errors.New("tool "+tool.ID+" has incomplete output contract"))
		}
		if tool.Cost.Currency == "" || tool.Cost.PerCall < 0 {
			errs = append(errs, errors.New("tool "+tool.ID+" has invalid cost"))
		}
		if tool.Latency.P50Millis <= 0 || tool.Latency.P95Millis < tool.Latency.P50Millis {
			errs = append(errs, errors.New("tool "+tool.ID+" has invalid latency"))
		}
		tool.Capabilities = sortedUnique(tool.Capabilities)
		tool.RequiredScopes = sortedUnique(tool.RequiredScopes)
		tool.Keywords = sortedUnique(tool.Keywords)
	}
	return errors.Join(errs...)
}
