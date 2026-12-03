package vec

import (
	"math"
	"testing"
)

func TestDotAndCosine(t *testing.T) {
	a := []float64{1, 2, 3}
	b := []float64{4, 5, 6}
	if got, err := Dot(a, b); err != nil || math.Abs(got-32) > 1e-12 {
		t.Fatalf("Dot = %v, err=%v; want 32", got, err)
	}

	identical, err := Cosine(a, a)
	if err != nil || math.Abs(identical-1) > 1e-12 {
		t.Fatalf("cosine self = %v err=%v; want 1", identical, err)
	}
	ortho, err := Cosine([]float64{1, 0}, []float64{0, 1})
	if err != nil || math.Abs(ortho) > 1e-12 {
		t.Fatalf("cosine orthogonal = %v err=%v; want 0", ortho, err)
	}
	if _, err := Dot([]float64{1}, []float64{1, 2}); err != ErrDimensionMismatch {
		t.Fatalf("expected ErrDimensionMismatch, got %v", err)
	}
}

func TestL2Normalize(t *testing.T) {
	v := L2Normalize([]float64{3, 4})
	if math.Abs(Norm(v)-1) > 1e-12 {
		t.Fatalf("normalized norm = %v; want 1", Norm(v))
	}
	zero := L2Normalize([]float64{0, 0, 0})
	for _, x := range zero {
		if x != 0 {
			t.Fatalf("zero vector normalized should stay zero, got %v", zero)
		}
	}
}

func TestQuantileAndHistogram(t *testing.T) {
	xs := []float64{1, 2, 3, 4}
	if got := Quantile(xs, 0.5); math.Abs(got-2.5) > 1e-12 {
		t.Fatalf("median = %v; want 2.5", got)
	}
	if got := Quantile(xs, 0); got != 1 {
		t.Fatalf("q0 = %v; want 1", got)
	}
	bins := Histogram([]float64{0, 0.1, 0.9, 1}, 4)
	total := 0
	for _, b := range bins {
		total += b.Count
	}
	if total != 4 || len(bins) != 4 {
		t.Fatalf("histogram bins=%d total=%d; want 4 bins/4 counts", len(bins), total)
	}
	if Mean(xs) != 2.5 {
		t.Fatalf("mean = %v; want 2.5", Mean(xs))
	}
	if math.Abs(Std(xs, Mean(xs))-math.Sqrt(1.25)) > 1e-12 {
		t.Fatalf("std mismatch: %v", Std(xs, Mean(xs)))
	}
}
