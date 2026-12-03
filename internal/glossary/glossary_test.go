package glossary

import (
	"testing"

	"xling/internal/langdetect"
)

func TestBuildIsDeterministic(t *testing.T) {
	entries := Seed()
	first := Build(entries)
	shuffled := append([]Entry(nil), entries...)
	shuffled[0], shuffled[len(shuffled)-1] = shuffled[len(shuffled)-1], shuffled[0]
	second := Build(shuffled)

	if first.Version != second.Version {
		t.Fatalf("version changed with entry order: %q vs %q", first.Version, second.Version)
	}
	if len(first.Version) == 0 || first.Version[:5] != "glv1-" {
		t.Fatalf("unexpected version format: %q", first.Version)
	}
}

func TestConflictsDetected(t *testing.T) {
	g := Build(Seed())
	conflicts := g.Conflicts()

	found := false
	for _, conflict := range conflicts {
		if conflict.Term == "container" &&
			conflict.Source == langdetect.English &&
			conflict.Target == langdetect.Chinese &&
			len(conflict.Candidates) >= 2 {
			found = true
			if conflict.Candidates[0].Confidence < conflict.Candidates[1].Confidence {
				t.Fatalf("conflict candidates not sorted by confidence: %+v", conflict.Candidates)
			}
		}
	}
	if !found {
		t.Fatalf("expected container en->zh conflict in %+v", conflicts)
	}
}

func TestFind(t *testing.T) {
	g := Build(Seed())
	entry := g.Find("容器", langdetect.Chinese)
	if entry != nil {
		t.Fatalf("unexpected entry for source term: %+v", entry)
	}
	entry = g.Find("数据库", langdetect.Chinese)
	if entry == nil {
		t.Fatal("expected to find 数据库 entry")
	}
}
