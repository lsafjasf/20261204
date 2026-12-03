package glossary

import "xling/internal/langdetect"

// Seed returns the demo glossary. It deliberately includes terms with
// competing candidates (e.g. "container") so conflict handling is visible.
func Seed() []Entry {
	return []Entry{
		{
			ID:     "g-en-001",
			Term:   "container",
			Source: langdetect.English,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.Chinese: {
					{Text: "容器", Confidence: 0.92},
					{Text: "集装箱", Confidence: 0.45},
				},
				langdetect.Japanese: {
					{Text: "コンテナ", Confidence: 0.9},
				},
			},
		},
		{
			ID:     "g-en-002",
			Term:   "latency",
			Source: langdetect.English,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.Chinese: {
					{Text: "延迟", Confidence: 0.88},
					{Text: "时延", Confidence: 0.61},
				},
			},
		},
		{
			ID:     "g-en-003",
			Term:   "throughput",
			Source: langdetect.English,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.Chinese: {
					{Text: "吞吐量", Confidence: 0.9},
				},
				langdetect.Japanese: {
					{Text: "スループット", Confidence: 0.8},
				},
			},
		},
		{
			ID:     "g-en-004",
			Term:   "backup",
			Source: langdetect.English,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.Chinese: {
					{Text: "备份", Confidence: 0.85},
					{Text: "备用", Confidence: 0.4},
				},
				langdetect.French: {
					{Text: "sauvegarde", Confidence: 0.82},
				},
			},
		},
		{
			ID:     "g-zh-001",
			Term:   "数据库",
			Source: langdetect.Chinese,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.English: {
					{Text: "database", Confidence: 0.95},
				},
				langdetect.Japanese: {
					{Text: "データベース", Confidence: 0.85},
				},
			},
		},
		{
			ID:     "g-zh-002",
			Term:   "缓存",
			Source: langdetect.Chinese,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.English: {
					{Text: "cache", Confidence: 0.94},
				},
			},
		},
		{
			ID:     "g-zh-003",
			Term:   "备份",
			Source: langdetect.Chinese,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.English: {
					{Text: "backup", Confidence: 0.9},
				},
			},
		},
		{
			ID:     "g-fr-001",
			Term:   "sauvegarde",
			Source: langdetect.French,
			Targets: map[langdetect.Code][]Candidate{
				langdetect.English: {
					{Text: "backup", Confidence: 0.83},
				},
			},
		},
	}
}
