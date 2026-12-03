package retrieval

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/mock"
	"xling/internal/termlock"
)

func newTestEngine(t *testing.T) (*Engine, glossary.Versioned, *termlock.Store) {
	t.Helper()
	g := glossary.Build(glossary.Seed())
	locks, err := termlock.Load(filepath.Join(t.TempDir(), "locks.json"))
	if err != nil {
		t.Fatalf("load locks: %v", err)
	}
	return New(mock.Corpus(), g, locks), g, locks
}

func TestSearchKeepsThreeLanguageConcernsSeparate(t *testing.T) {
	engine, g, _ := newTestEngine(t)
	resp := engine.Search("how does container scheduling work", "", nil,
		time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))

	if resp.QuestionLanguage != langdetect.English {
		t.Fatalf("question language = %q, want en", resp.QuestionLanguage)
	}
	if resp.GlossaryVersion != g.Version {
		t.Fatalf("glossary version = %q, want %q", resp.GlossaryVersion, g.Version)
	}

	ids := resultIDs(resp.Results)
	if !contains(ids, "doc-zh-01") || !contains(ids, "doc-ja-01") {
		t.Fatalf("cross-language recall missing zh/ja docs: %v", ids)
	}

	for _, result := range resp.Results {
		if result.Document.Content == "" {
			t.Fatalf("result lost original content: %+v", result.Document)
		}
		for _, match := range result.Matches {
			if match.Language != result.Document.Language {
				t.Fatalf("match language %q differs from document language %q",
					match.Language, result.Document.Language)
			}
		}
	}
}

func TestSearchReportsConflictsAndLowConfidenceSeparately(t *testing.T) {
	engine, _, _ := newTestEngine(t)
	resp := engine.Search("container throughput quantumflib", "", nil, time.Now())

	hasContainerConflict := false
	for _, conflict := range resp.Conflicts {
		if conflict.Term == "container" && conflict.Target == langdetect.Chinese {
			hasContainerConflict = true
		}
	}
	if !hasContainerConflict {
		t.Fatalf("container conflict not surfaced: %+v", resp.Conflicts)
	}

	foundLow := false
	for _, item := range resp.LowConfidence {
		if item.Token == "quantumflib" {
			foundLow = true
		}
	}
	if !foundLow {
		t.Fatalf("unknown term missing from low confidence list: %+v", resp.LowConfidence)
	}

	for _, result := range resp.Results {
		for _, match := range result.Matches {
			if len(match.Term) >= 5 && match.Term[:5] == "mock:" {
				t.Fatalf("mock fallback must never recall documents: %+v", match)
			}
		}
	}
}

func TestLockChangesRerunRecall(t *testing.T) {
	engine, g, locks := newTestEngine(t)

	first := engine.Search("container backup strategy", langdetect.English,
		[]langdetect.Code{langdetect.Chinese}, time.Now())

	if _, err := locks.Upsert("container", langdetect.English, langdetect.Chinese,
		"集装箱", g.Version, time.Now()); err != nil {
		t.Fatalf("upsert lock: %v", err)
	}

	second, ok := engine.Rerun(first.QueryID, time.Now())
	if !ok {
		t.Fatalf("rerun of %s failed", first.QueryID)
	}
	if second.RerunOf != first.QueryID || second.QueryID == first.QueryID {
		t.Fatalf("rerun bookkeeping wrong: first=%s second=%+v", first.QueryID, second)
	}

	rewrite := second.Rewrite.ByTarget[langdetect.Chinese]
	if rewrite == "" || !containsWord(rewrite, "集装箱") {
		t.Fatalf("locked term missing from rerun rewrite: %q", rewrite)
	}

	var lockedSegments int
	for _, segment := range second.Rewrite.Segments {
		if segment.Kind == mock.KindLocked {
			lockedSegments++
		}
	}
	if lockedSegments == 0 {
		t.Fatal("rerun did not apply lock to any segment")
	}

	active := second.ActiveLocks
	if len(active) != 1 || active[0].GlossaryVersion != g.Version || active[0].Stale {
		t.Fatalf("rerun response carries wrong lock view: %+v", active)
	}
}

func TestChineseQueryRecallsEnglishDocs(t *testing.T) {
	engine, _, _ := newTestEngine(t)
	resp := engine.Search("数据库如何备份", langdetect.Chinese,
		[]langdetect.Code{langdetect.English}, time.Now())

	ids := resultIDs(resp.Results)
	if !contains(ids, "doc-en-03") {
		t.Fatalf("expected English backup doc, got %v", ids)
	}
}

func resultIDs(results []Result) []string {
	ids := make([]string, 0, len(results))
	for _, result := range results {
		ids = append(ids, result.Document.ID)
	}
	return ids
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func containsWord(text, word string) bool {
	for _, token := range strings.Fields(text) {
		if token == word {
			return true
		}
	}
	return false
}
