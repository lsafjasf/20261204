package review

import (
	"sort"
)

// BuildCoverage summarizes the fixed test set into language/region/task cells.
func BuildCoverage(samples []Sample) []CoverageCell {
	type cellKey struct {
		Language string
		Region   string
		TaskType string
	}
	counts := map[cellKey]int{}
	for _, s := range samples {
		k := cellKey{s.Language, s.Region, s.TaskType}
		counts[k]++
	}
	cells := make([]CoverageCell, 0, len(counts))
	for k, n := range counts {
		locale := k.Language
		if k.Region != "" {
			locale = k.Language + "-" + k.Region
		}
		cells = append(cells, CoverageCell{
			Language: k.Language,
			Region:   k.Region,
			Locale:   locale,
			TaskType: k.TaskType,
			Samples:  n,
		})
	}
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].Locale != cells[j].Locale {
			return cells[i].Locale < cells[j].Locale
		}
		return cells[i].TaskType < cells[j].TaskType
	})
	return cells
}

// SampleCountForLocale returns the number of fixed samples for a locale.
func SampleCountForLocale(samples []Sample, language, region string) int {
	n := 0
	for _, s := range samples {
		if s.Language == language && s.Region == region {
			n++
		}
	}
	return n
}

type groupAccum struct {
	report      GroupReport
	diffSet     map[string]bool
	conflictSet map[string]bool
}

func newGroupAccum(key, language, region, taskType string) *groupAccum {
	return &groupAccum{
		report: GroupReport{
			Key:           key,
			Language:      language,
			Region:        region,
			TaskType:      taskType,
			RefusalDiffs:  []RefusalDiff{},
			TermConflicts: []TermConflict{},
		},
		diffSet:     map[string]bool{},
		conflictSet: map[string]bool{},
	}
}

func (g *groupAccum) add(r MockResult, diffs []RefusalDiff, conflicts []TermConflict) {
	g.report.Total++
	if r.Passed {
		g.report.Passed++
	}
	for _, d := range diffs {
		if !g.diffSet[d.SampleID] {
			g.diffSet[d.SampleID] = true
			g.report.RefusalDiffs = append(g.report.RefusalDiffs, d)
		}
	}
	for _, c := range conflicts {
		key := c.SampleID + "|" + c.Term
		if !g.conflictSet[key] {
			g.conflictSet[key] = true
			g.report.TermConflicts = append(g.report.TermConflicts, c)
		}
	}
}

func (g *groupAccum) finalize() GroupReport {
	r := g.report
	if r.Total > 0 {
		r.PassRate = float64(r.Passed) / float64(r.Total)
		r.RefusalDiffPct = float64(len(r.RefusalDiffs)) / float64(r.Total)
	}
	r.RefusalDiffCount = len(r.RefusalDiffs)
	r.TermConflictCount = len(r.TermConflicts)
	return r
}

// Aggregate builds reports grouped by language, region and task type.
func Aggregate(results []MockResult, diffs []RefusalDiff, conflicts []TermConflict) (byLanguage, byRegion, byTaskType []GroupReport) {
	diffBySample := map[string]RefusalDiff{}
	for _, d := range diffs {
		diffBySample[d.SampleID] = d
	}
	conflictsBySample := map[string][]TermConflict{}
	for _, c := range conflicts {
		conflictsBySample[c.SampleID] = append(conflictsBySample[c.SampleID], c)
	}

	langGroups := map[string]*groupAccum{}
	regionGroups := map[string]*groupAccum{}
	taskGroups := map[string]*groupAccum{}

	for _, r := range results {
		language, region := splitLocale(r.Locale)
		d := []RefusalDiff{}
		if v, ok := diffBySample[r.SampleID]; ok {
			d = []RefusalDiff{v}
		}
		c := conflictsBySample[r.SampleID]

		if _, ok := langGroups[language]; !ok {
			langGroups[language] = newGroupAccum("lang:"+language, language, "", "")
		}
		langGroups[language].add(r, d, c)

		regionKey := r.Locale
		if _, ok := regionGroups[regionKey]; !ok {
			regionGroups[regionKey] = newGroupAccum("region:"+regionKey, language, region, "")
		}
		regionGroups[regionKey].add(r, d, c)

		if _, ok := taskGroups[r.TaskType]; !ok {
			taskGroups[r.TaskType] = newGroupAccum("task:"+r.TaskType, "", "", r.TaskType)
		}
		taskGroups[r.TaskType].add(r, d, c)
	}

	byLanguage = finalizeGroups(langGroups)
	byRegion = finalizeGroups(regionGroups)
	byTaskType = finalizeGroups(taskGroups)
	return
}

func finalizeGroups(groups map[string]*groupAccum) []GroupReport {
	out := make([]GroupReport, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.finalize())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func splitLocale(locale string) (language, region string) {
	for i := 0; i < len(locale); i++ {
		if locale[i] == '-' {
			return locale[:i], locale[i+1:]
		}
	}
	return locale, ""
}
