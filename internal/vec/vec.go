// Package vec provides deterministic vector math used by the mock
// embedding models and the versioned vector indexes. It depends only on
// the Go standard library.
package vec

import (
	"errors"
	"math"
	"sort"
)

// Metric identifies the score function used by a vector index.
type Metric string

const (
	// MetricCosine scores vectors by cosine similarity.
	MetricCosine Metric = "cosine"
	// MetricDot scores vectors by inner product.
	MetricDot Metric = "dot"
)

// ErrDimensionMismatch is returned when two vectors have different lengths.
var ErrDimensionMismatch = errors.New("vector dimension mismatch")

// Dot returns the inner product of a and b.
func Dot(a, b []float64) (float64, error) {
	if len(a) != len(b) {
		return 0, ErrDimensionMismatch
	}
	var sum float64
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum, nil
}

// Norm returns the L2 norm of v.
func Norm(v []float64) float64 {
	var sum float64
	for _, x := range v {
		sum += x * x
	}
	return math.Sqrt(sum)
}

// L2Normalize returns a new slice with unit L2 norm. A zero vector is
// returned unchanged (all zeros) instead of producing NaN.
func L2Normalize(v []float64) []float64 {
	out := make([]float64, len(v))
	n := Norm(v)
	if n == 0 {
		return out
	}
	for i, x := range v {
		out[i] = x / n
	}
	return out
}

// Cosine returns the cosine similarity of a and b in [-1, 1].
func Cosine(a, b []float64) (float64, error) {
	if len(a) != len(b) {
		return 0, ErrDimensionMismatch
	}
	dot, err := Dot(a, b)
	if err != nil {
		return 0, err
	}
	na := Norm(a)
	nb := Norm(b)
	if na == 0 || nb == 0 {
		return 0, nil
	}
	return dot / (na * nb), nil
}

// Similarity scores a query/document pair using the given metric.
func Similarity(metric Metric, query, document []float64) (float64, error) {
	switch metric {
	case MetricDot:
		return Dot(query, document)
	case MetricCosine, "":
		return Cosine(query, document)
	default:
		return 0, errors.New("unknown similarity metric: " + string(metric))
	}
}

// Mean returns the arithmetic mean of xs.
func Mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// Std returns the population standard deviation.
func Std(xs []float64, mean float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		d := x - mean
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(xs)))
}

// Quantile returns the q-quantile (q in [0,1]) of xs using linear
// interpolation between order statistics, matching numpy's default.
// The input slice is not modified.
func Quantile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	if q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := q * float64(len(sorted)-1)
	lo := math.Floor(pos)
	frac := pos - lo
	i := int(lo)
	if i+1 >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[i]*(1-frac) + sorted[i+1]*frac
}

// Bin is one histogram bucket.
type Bin struct {
	Left  float64 `json:"left"`
	Right float64 `json:"right"`
	Count int     `json:"count"`
}

// Histogram buckets values into n equal-width bins over [min, max].
func Histogram(values []float64, n int) []Bin {
	if n <= 0 {
		n = 20
	}
	if len(values) == 0 {
		return nil
	}
	min := values[0]
	max := values[0]
	for _, v := range values[1:] {
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	bins := make([]Bin, n)
	width := (max - min) / float64(n)
	for i := range bins {
		bins[i].Left = min + width*float64(i)
		bins[i].Right = min + width*float64(i+1)
	}
	if width == 0 {
		bins[0].Count = len(values)
		return bins
	}
	for _, v := range values {
		idx := int((v - min) / width)
		if idx >= n {
			idx = n - 1
		}
		if idx < 0 {
			idx = 0
		}
		bins[idx].Count++
	}
	return bins
}
