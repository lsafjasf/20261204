package textdiff

import (
	"testing"

	"docparse/internal/model"
)

func TestCompareWithoutPrimaryOutputMarksCompatibilityOnly(t *testing.T) {
	differences, summary := Compare("", "recovered one\nrecovered two\n")
	if len(differences) != 2 {
		t.Fatalf("differences = %d, want 2", len(differences))
	}
	if summary.CompatibilityOnly != 2 || summary.Total != 2 {
		t.Fatalf("summary = %+v", summary)
	}
	for _, item := range differences {
		if item.Kind != model.DifferenceCompatibilityOnly {
			t.Fatalf("kind = %q", item.Kind)
		}
	}
}

func TestComparePairsChanges(t *testing.T) {
	differences, summary := Compare("alpha\nbeta\n", "alpha\ngamma\ndelta\n")
	if summary.Changed != 1 || summary.Added != 1 || summary.Total != 2 {
		t.Fatalf("summary = %+v", summary)
	}
	if differences[0].Kind != model.DifferenceChanged || differences[0].PrimaryText != "beta" {
		t.Fatalf("first difference = %+v", differences[0])
	}
	if differences[1].Kind != model.DifferenceAdded || differences[1].CompatibilityText != "delta" {
		t.Fatalf("second difference = %+v", differences[1])
	}
}
