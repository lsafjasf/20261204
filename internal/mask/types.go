package mask

import (
	"fmt"

	"privacygate/internal/policy"
)

// Hit records one sensitive-data match and how it was handled.
type Hit struct {
	// Source is "field" for structured fields or "content:<pattern>" for text scans.
	Source string `json:"source"`
	// Name is the field path or pattern name.
	Name string `json:"name"`
	Mode string `json:"mode"`
	// Count is the number of masked occurrences.
	Count int `json:"count"`
}

// Report is the full sanitization result attached to audit records.
type Report struct {
	OK     bool            `json:"ok"`
	Policy policy.Snapshot `json:"policy"`
	Hits   []Hit           `json:"hits"`
	Errors []string        `json:"errors,omitempty"`
}

func (r *Report) addHit(h Hit) {
	for i := range r.Hits {
		if r.Hits[i].Source == h.Source && r.Hits[i].Name == h.Name && r.Hits[i].Mode == h.Mode {
			r.Hits[i].Count += h.Count
			return
		}
	}
	r.Hits = append(r.Hits, h)
}

func (r *Report) fail(format string, args ...any) {
	r.OK = false
	r.Errors = append(r.Errors, fmt.Sprintf(format, args...))
}
