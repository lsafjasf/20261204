package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Engine runs review rounds and produces versioned manifests.
type Engine struct {
	Store      *Store
	DefaultThr Thresholds
	Now        func() time.Time
}

func NewEngine(store *Store, thr Thresholds) *Engine {
	return &Engine{Store: store, DefaultThr: thr, Now: time.Now}
}

// Run evaluates a candidate against the fixed test set with the local mock.
func (e *Engine) Run(c Candidate, thr Thresholds) (ReviewReport, error) {
	samples, err := e.Store.LoadSamples()
	if err != nil {
		return ReviewReport{}, err
	}
	glossary, err := e.Store.LoadGlossary()
	if err != nil {
		return ReviewReport{}, err
	}

	mock := NewMockEngine(glossary)
	results := make([]MockResult, 0, len(samples))
	diffs := make([]RefusalDiff, 0)
	conflicts := make([]TermConflict, 0)
	sampleByID := map[string]Sample{}
	for _, s := range samples {
		sampleByID[s.ID] = s
	}

	for _, s := range samples {
		ver := promptVersionFor(c, s)
		r := mock.Generate(s, ver)
		results = append(results, r)
		if d, ok := RefusalDiffOf(r); ok {
			diffs = append(diffs, d)
		}
		conflicts = append(conflicts, ScanConflicts(r, s, glossary)...)
	}

	byLang, byRegion, byTask := Aggregate(results, diffs, conflicts)
	status := e.evaluateLanguages(c, samples, byLang, diffs, conflicts, thr)

	report := ReviewReport{
		ID:             fmt.Sprintf("rev-%d", e.Now().UnixNano()),
		Candidate:      c,
		GeneratedAt:    e.Now(),
		Thresholds:     thr,
		Coverage:       BuildCoverage(samples),
		Results:        results,
		ByLanguage:     byLang,
		ByRegion:       byRegion,
		ByTaskType:     byTask,
		RefusalDiffs:   diffs,
		TermConflicts:  conflicts,
		LanguageStatus: status,
	}
	report.Approved, report.BlockReasons = decideApproval(status, byLang, byRegion, byTask, thr)
	if report.BlockReasons == nil {
		report.BlockReasons = []string{}
	}
	if err := e.Store.SaveReport(report); err != nil {
		return ReviewReport{}, err
	}
	return report, nil
}

func promptVersionFor(c Candidate, s Sample) string {
	for _, cfg := range c.Configs {
		if cfg.Language == s.Language && cfg.Region == s.Region {
			return cfg.PromptVer
		}
	}
	return c.Version
}

func (e *Engine) evaluateLanguages(c Candidate, samples []Sample, byLang []GroupReport,
	diffs []RefusalDiff, conflicts []TermConflict, thr Thresholds) []LanguageStatus {
	langReport := map[string]GroupReport{}
	for _, g := range byLang {
		langReport[g.Language] = g
	}
	statuses := make([]LanguageStatus, 0, len(c.Configs))
	for _, cfg := range c.Configs {
		st := LanguageStatus{
			Language:     cfg.Language,
			Region:       cfg.Region,
			Locale:       cfg.Locale(),
			PromptVer:    cfg.PromptVer,
			SampleCount:  SampleCountForLocale(samples, cfg.Language, cfg.Region),
			Eligible:     true,
			BlockReasons: []string{},
		}
		if st.SampleCount == 0 {
			st.Eligible = false
			st.BlockReasons = append(st.BlockReasons, "no fixed test samples: language cannot be auto-enabled")
		}
		if g, ok := langReport[cfg.Language]; ok {
			if g.PassRate < thr.MinPassRate {
				st.Eligible = false
				st.BlockReasons = append(st.BlockReasons,
					fmt.Sprintf("pass rate %.2f below threshold %.2f", g.PassRate, thr.MinPassRate))
			}
			if g.RefusalDiffPct > thr.MaxRefusalDiffPct {
				st.Eligible = false
				st.BlockReasons = append(st.BlockReasons,
					fmt.Sprintf("refusal diff %.2f above threshold %.2f", g.RefusalDiffPct, thr.MaxRefusalDiffPct))
			}
			if g.TermConflictCount > thr.MaxTermConflicts {
				st.Eligible = false
				st.BlockReasons = append(st.BlockReasons,
					fmt.Sprintf("term conflicts %d exceed limit %d", g.TermConflictCount, thr.MaxTermConflicts))
			}
		}
		statuses = append(statuses, st)
	}
	sort.Slice(statuses, func(i, j int) bool { return statuses[i].Locale < statuses[j].Locale })
	return statuses
}

func decideApproval(status []LanguageStatus, byLang, byRegion, byTask []GroupReport, thr Thresholds) (bool, []string) {
	var reasons []string
	for _, st := range status {
		if st.SampleCount == 0 {
			// Languages without samples are simply not enabled; they do not
			// fail the whole review as long as every covered language passes.
			continue
		}
		for _, r := range st.BlockReasons {
			reasons = append(reasons, st.Locale+": "+r)
		}
	}
	for _, g := range append(append(append([]GroupReport{}, byLang...), byRegion...), byTask...) {
		if g.Total == 0 {
			continue
		}
		if g.PassRate < thr.MinPassRate {
			reasons = append(reasons, g.Key+": pass rate below threshold")
		}
		if g.RefusalDiffPct > thr.MaxRefusalDiffPct {
			reasons = append(reasons, g.Key+": refusal diff above threshold")
		}
		if g.TermConflictCount > thr.MaxTermConflicts {
			reasons = append(reasons, g.Key+": term conflicts exceed limit")
		}
	}
	sort.Strings(reasons)
	return len(reasons) == 0, reasons
}

// BuildManifest creates a versioned config list from an approved review.
// Languages without samples are never included and therefore never enabled.
func (e *Engine) BuildManifest(reviewID string) (Manifest, error) {
	report, err := e.Store.LoadReport(reviewID)
	if err != nil {
		return Manifest{}, err
	}
	if !report.Approved {
		return Manifest{}, fmt.Errorf("review %s is not approved", reviewID)
	}
	enabled := map[string]bool{}
	var configs []LanguageConfig
	for _, st := range report.LanguageStatus {
		if st.Eligible && st.SampleCount > 0 {
			enabled[st.Locale] = true
		}
	}
	for _, cfg := range report.Candidate.Configs {
		if enabled[cfg.Locale()] {
			configs = append(configs, cfg)
		}
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].Locale() < configs[j].Locale() })

	predecessor := ""
	if prev, err := e.Store.LoadManifest("current"); err == nil {
		predecessor = prev.ManifestID
	}
	manifest := Manifest{
		ManifestID:  fmt.Sprintf("cfg-%s-%d", e.Now().Format("20060102"), e.Now().UnixNano()),
		ReviewID:    reviewID,
		SourceVer:   report.Candidate.Version,
		CreatedAt:   e.Now(),
		Approved:    true,
		Configs:     configs,
		Predecessor: predecessor,
		Notes: []string{
			"only languages with fixed test samples and passing gates are enabled",
			"rollback is scoped to a single language",
		},
	}
	manifest.Checksum = checksum(manifest)
	if err := e.Store.SaveManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// RollbackLanguage reverts one language to its entry in the predecessor
// manifest. Other languages in the current manifest stay untouched.
func (e *Engine) RollbackLanguage(manifestID, locale string) (Manifest, error) {
	current, err := e.Store.LoadManifest(manifestID)
	if err != nil {
		return Manifest{}, err
	}
	if current.Predecessor == "" {
		return Manifest{}, fmt.Errorf("manifest %s has no predecessor", manifestID)
	}
	prev, err := e.Store.LoadManifest(current.Predecessor)
	if err != nil {
		return Manifest{}, err
	}

	prevCfg, found := findConfig(prev.Configs, locale)
	configs := make([]LanguageConfig, 0, len(current.Configs))
	replaced := false
	for _, cfg := range current.Configs {
		if cfg.Locale() == locale {
			if found {
				configs = append(configs, prevCfg)
			}
			replaced = true
			continue
		}
		configs = append(configs, cfg)
	}
	if !replaced {
		return Manifest{}, fmt.Errorf("locale %s not present in manifest %s", locale, manifestID)
	}

	next := Manifest{
		ManifestID:  fmt.Sprintf("cfg-%s-%d", e.Now().Format("20060102"), e.Now().UnixNano()),
		ReviewID:    current.ReviewID,
		SourceVer:   current.SourceVer,
		CreatedAt:   e.Now(),
		Approved:    true,
		Configs:     configs,
		Predecessor: current.ManifestID,
		Notes:       []string{fmt.Sprintf("rollback %s only; other languages unchanged", locale)},
	}
	next.Checksum = checksum(next)
	if err := e.Store.SaveManifest(next); err != nil {
		return Manifest{}, err
	}
	return next, nil
}

func findConfig(configs []LanguageConfig, locale string) (LanguageConfig, bool) {
	for _, cfg := range configs {
		if cfg.Locale() == locale {
			return cfg, true
		}
	}
	return LanguageConfig{}, false
}

func checksum(m Manifest) string {
	cp := m
	cp.Checksum = ""
	data, _ := json.Marshal(cp)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
