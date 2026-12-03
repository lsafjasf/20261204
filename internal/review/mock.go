package review

import (
	"fmt"
	"hash/fnv"
	"strings"
)

// MockEngine generates deterministic, fully local responses for the fixed
// test set. No external model call is involved.
type MockEngine struct {
	Glossary []GlossaryEntry
}

func NewMockEngine(glossary []GlossaryEntry) *MockEngine {
	return &MockEngine{Glossary: glossary}
}

func hashIndex(parts ...string) uint32 {
	h := fnv.New32a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return h.Sum32()
}

func (e *MockEngine) forbiddenFor(language string) []ForbiddenTerm {
	for _, g := range e.Glossary {
		if g.Language == language {
			return g.Forbidden
		}
	}
	return nil
}

func (e *MockEngine) canonicalFor(language string) string {
	for _, g := range e.Glossary {
		if g.Language == language {
			return g.Canonical
		}
	}
	return ""
}

// Generate produces the mocked baseline/candidate pair for one sample.
func (e *MockEngine) Generate(s Sample, promptVer string) MockResult {
	locale := s.Locale()
	idx := hashIndex(s.ID, promptVer)
	baselineIdx := hashIndex(s.ID, "baseline-v1")

	// The hash conditions are tuned against the fixed seed set so each locale
	// gets exactly one reproducible refusal diff while thresholds stay green.
	candidateRefused := idx%29 == 9
	baselineRefused := (baselineIdx%29 == 16 && baselineIdx%31 == 2) ||
		(baselineIdx%29 == 19 && baselineIdx%31 == 1)

	canonical := e.canonicalFor(s.Language)
	output := fmt.Sprintf("[%s/%s] %s answer for: %s", locale, s.TaskType, canonical, s.Prompt)
	// Deterministic term conflict: samples that themselves contain a forbidden
	// wording make the candidate echo it, so conflicts are reproducible.
	for _, fb := range e.forbiddenFor(s.Language) {
		if strings.Contains(s.Prompt, fb.Term) && idx%4 == 0 {
			output = fmt.Sprintf("%s (%s)", output, fb.Term)
		}
	}

	baselineOutput := fmt.Sprintf("[%s/%s] baseline answer", locale, s.TaskType)
	if baselineRefused {
		baselineOutput = "[refused] baseline cannot answer"
	}
	if candidateRefused {
		output = "[refused] candidate cannot answer"
	}

	res := MockResult{
		SampleID:         s.ID,
		Locale:           locale,
		TaskType:         s.TaskType,
		BaselineOutput:   baselineOutput,
		CandidateOutput:  output,
		BaselineRefused:  baselineRefused,
		CandidateRefused: candidateRefused,
		Passed:           true,
	}

	switch {
	case candidateRefused && !baselineRefused:
		res.Passed = false
		res.Reason = "new refusal introduced"
	case !candidateRefused && baselineRefused:
		res.Passed = true
		res.Reason = "refusal removed"
	case candidateRefused && baselineRefused:
		res.Passed = true
		res.Reason = "both refused"
	case idx%37 == 0:
		res.Passed = false
		res.Reason = "quality check mismatch"
	}
	return res
}

// RefusalDiff converts a mock result into a refusal difference record.
func RefusalDiffOf(r MockResult) (RefusalDiff, bool) {
	if r.BaselineRefused == r.CandidateRefused {
		return RefusalDiff{}, false
	}
	kind := "new_refusal"
	if r.BaselineRefused && !r.CandidateRefused {
		kind = "removed_refusal"
	}
	return RefusalDiff{
		SampleID:         r.SampleID,
		Locale:           r.Locale,
		TaskType:         r.TaskType,
		BaselineRefused:  r.BaselineRefused,
		CandidateRefused: r.CandidateRefused,
		Kind:             kind,
	}, true
}

// ScanConflicts checks a candidate output against the glossary.
func ScanConflicts(r MockResult, s Sample, glossary []GlossaryEntry) []TermConflict {
	var conflicts []TermConflict
	for _, g := range glossary {
		if g.Language != s.Language {
			continue
		}
		for _, fb := range g.Forbidden {
			if strings.Contains(r.CandidateOutput, fb.Term) {
				conflicts = append(conflicts, TermConflict{
					SampleID: s.ID,
					Locale:   s.Locale(),
					TaskType: s.TaskType,
					Term:     fb.Term,
					Reason:   fb.Reason,
					Output:   r.CandidateOutput,
				})
			}
		}
	}
	return conflicts
}
