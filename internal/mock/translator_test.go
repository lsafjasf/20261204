package mock

import (
	"path/filepath"
	"testing"
	"time"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/termlock"
)

func newTestTranslator(t *testing.T) (*Translator, glossary.Versioned, *termlock.Store) {
	t.Helper()
	g := glossary.Build(glossary.Seed())
	locks, err := termlock.Load(filepath.Join(t.TempDir(), "locks.json"))
	if err != nil {
		t.Fatalf("load locks: %v", err)
	}
	return NewTranslator(g, locks), g, locks
}

func TestRewriteUsesGlossaryAndMarksConflicts(t *testing.T) {
	translator, _, _ := newTestTranslator(t)
	rewrite := translator.Rewrite("container latency", langdetect.English,
		[]langdetect.Code{langdetect.Chinese, langdetect.Japanese})

	if got := rewrite.ByTarget[langdetect.Chinese]; got != "容器 延迟" {
		t.Fatalf("zh rewrite = %q, want %q", got, "容器 延迟")
	}

	var conflicted, lowConf int
	for _, segment := range rewrite.Segments {
		if segment.Conflicted {
			conflicted++
		}
		if segment.Kind == KindLowConf {
			lowConf++
		}
	}
	if conflicted != 2 {
		t.Fatalf("expected 2 conflicted segments (container, latency), got %d", conflicted)
	}
	if lowConf != 0 {
		t.Fatalf("expected no low confidence segments, got %d", lowConf)
	}
}

func TestRewriteUnknownTermIsLowConfidence(t *testing.T) {
	translator, _, _ := newTestTranslator(t)
	rewrite := translator.Rewrite("quantum flibber", langdetect.English,
		[]langdetect.Code{langdetect.Chinese})

	if len(rewrite.LowConfidence) != 2 {
		t.Fatalf("expected 2 low confidence items, got %+v", rewrite.LowConfidence)
	}
	for _, item := range rewrite.LowConfidence {
		if item.Confidence >= LowConfidenceThreshold {
			t.Fatalf("low confidence item above threshold: %+v", item)
		}
		if item.MockText[langdetect.Chinese] != "mock:zh:"+item.Token {
			t.Fatalf("unexpected mock text: %+v", item)
		}
	}
}

func TestLockedTermOverridesGlossary(t *testing.T) {
	translator, g, locks := newTestTranslator(t)
	if _, err := locks.Upsert("container", langdetect.English, langdetect.Chinese,
		"集装箱", g.Version, time.Now()); err != nil {
		t.Fatalf("upsert lock: %v", err)
	}

	rewrite := translator.Rewrite("container", langdetect.English,
		[]langdetect.Code{langdetect.Chinese})
	segment := rewrite.Segments[0]
	if segment.Kind != KindLocked {
		t.Fatalf("kind = %q, want locked", segment.Kind)
	}
	if segment.Translations[langdetect.Chinese] != "集装箱" {
		t.Fatalf("locked translation not applied: %+v", segment.Translations)
	}
}

func TestCJKTokenizationUsesDictionary(t *testing.T) {
	translator, _, _ := newTestTranslator(t)
	rewrite := translator.Rewrite("数据库备份", langdetect.Chinese,
		[]langdetect.Code{langdetect.English})

	wantTokens := map[string]bool{"数据库": false, "备份": false}
	for _, segment := range rewrite.Segments {
		if _, ok := wantTokens[segment.Token]; ok {
			wantTokens[segment.Token] = true
		}
	}
	for token, found := range wantTokens {
		if !found {
			t.Fatalf("expected dictionary token %q in %+v", token, rewrite.Segments)
		}
	}
}
