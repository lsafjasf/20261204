package conv_test

import (
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

func TestBuildDiffDetectsChanges(t *testing.T) {
	before := "line one\nline two\nline three"
	after := "line one\nline changed\nline three\nline four"
	d := conv.BuildDiff(before, after, 100, 80)

	if d.Stats.EqualLines != 2 {
		t.Errorf("equal lines = %d, want 2", d.Stats.EqualLines)
	}
	if d.Stats.DeletedLines != 1 {
		t.Errorf("deleted lines = %d, want 1", d.Stats.DeletedLines)
	}
	if d.Stats.InsertedLines != 2 {
		t.Errorf("inserted lines = %d, want 2 (replacement + appended)", d.Stats.InsertedLines)
	}
	if d.Stats.BeforeLines != 3 || d.Stats.AfterLines != 4 {
		t.Errorf("line counts = %d/%d, want 3/4", d.Stats.BeforeLines, d.Stats.AfterLines)
	}
	if d.Stats.ReductionPercent == 0 {
		t.Error("reduction percent should be computed from token counts")
	}
	if !strings.Contains(d.Unified, "-line two") || !strings.Contains(d.Unified, "+line changed") {
		t.Errorf("unified diff missing change markers:\n%s", d.Unified)
	}

	var sawDelete, sawInsert, sawEqual bool
	for _, op := range d.Ops {
		switch op.Type {
		case conv.OpDelete:
			sawDelete = true
			if op.BeforeNo == 0 {
				t.Error("delete op must carry before line number")
			}
		case conv.OpInsert:
			sawInsert = true
			if op.AfterNo == 0 {
				t.Error("insert op must carry after line number")
			}
		case conv.OpEqual:
			sawEqual = true
		}
	}
	if !sawDelete || !sawInsert || !sawEqual {
		t.Fatalf("ops must cover all types: delete=%v insert=%v equal=%v", sawDelete, sawInsert, sawEqual)
	}
}

func TestBuildDiffIdentical(t *testing.T) {
	text := "same line\nanother line"
	d := conv.BuildDiff(text, text, 50, 50)
	if d.Stats.DeletedLines != 0 || d.Stats.InsertedLines != 0 || d.Stats.EqualLines != 2 {
		t.Fatalf("identical texts should be all equal: %+v", d.Stats)
	}
	if d.Stats.ReductionPercent != 0 {
		t.Fatalf("identical token counts => reduction 0, got %v", d.Stats.ReductionPercent)
	}
}
