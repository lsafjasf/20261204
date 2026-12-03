// Package embedding provides a local deterministic mock of two embedding
// model generations. It simulates the dimension, normalization and score
// distribution differences that a real model migration would produce, with
// no network access and no third-party dependencies.
package embedding

import (
	"context"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/vec"
)

// Normalization describes the vector normalization applied by a model.
type Normalization string

const (
	// NormNone leaves raw vectors untouched.
	NormNone Normalization = "none"
	// NormL2 applies unit L2 normalization to every vector.
	NormL2 Normalization = "l2"
)

// Profile describes one mock embedding model generation.
type Profile struct {
	// VersionID is the vector index version this model feeds (v1/v2).
	VersionID string `json:"version_id"`
	// ModelID is the stable model identifier.
	ModelID string `json:"model_id"`
	// Name is a human-readable model name.
	Name string `json:"name"`
	// Dim is the embedding dimension.
	Dim int `json:"dim"`
	// Normalization is the normalization strategy of the embedding pipe.
	Normalization Normalization `json:"normalization"`
	// Metric is the scoring metric the index uses.
	Metric vec.Metric `json:"metric"`
	// Seed drives the deterministic centroid/noise generation.
	Seed uint64 `json:"-"`
	// NoiseSigma controls per-item perturbation magnitude. Larger values
	// simulate a weaker/older model with less stable clusters.
	NoiseSigma float64 `json:"noise_sigma"`
}

// OldProfile is the current production model: lower dimension, raw vectors
// and inner-product scoring, with noisier clusters.
func OldProfile() Profile {
	return Profile{
		VersionID:     "v1",
		ModelID:       "mock-embed-v1",
		Name:          "MockEmbed V1（旧版模型）",
		Dim:           256,
		Normalization: NormNone,
		Metric:        vec.MetricDot,
		Seed:          1007,
		NoiseSigma:    3.2,
	}
}

// NewProfile is the candidate migration model: higher dimension, L2
// normalized vectors, cosine scoring and tighter semantic clusters.
func NewProfile() Profile {
	return Profile{
		VersionID:     "v2",
		ModelID:       "mock-embed-v2",
		Name:          "MockEmbed V2（新版模型）",
		Dim:           768,
		Normalization: NormL2,
		Metric:        vec.MetricCosine,
		Seed:          2024,
		NoiseSigma:    0.22,
	}
}

// Embedder encodes texts into vectors.
type Embedder interface {
	Profile() Profile
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// MockEmbedder is a deterministic keyword/semantic-cluster driven mock.
// Vectors are derived from the corpus topic/sub-topic/group centroids plus
// seeded per-text noise, so retrieval behavior is realistic and reproducible.
type MockEmbedder struct {
	profile Profile
	topics  []corpus.Topic
	topicC  [][]float64
	subC    [][][]float64
	groupC  [][][][]float64
}

// NewMock builds a mock embedder for the given profile and corpus catalog.
func NewMock(p Profile, topics []corpus.Topic) *MockEmbedder {
	m := &MockEmbedder{profile: p, topics: topics}
	rng := rand.New(rand.NewPCG(p.Seed, 0x9e3779b97f4a7c15))
	d := p.Dim
	m.topicC = make([][]float64, len(topics))
	m.subC = make([][][]float64, len(topics))
	m.groupC = make([][][][]float64, len(topics))
	for ti, t := range topics {
		m.topicC[ti] = unitCentroid(rng, d)
		m.subC[ti] = make([][]float64, len(t.Subs))
		m.groupC[ti] = make([][][]float64, len(t.Subs))
		for si, s := range t.Subs {
			m.subC[ti][si] = unitCentroid(rng, d)
			m.groupC[ti][si] = make([][]float64, len(s.Groups))
			for gi := range s.Groups {
				m.groupC[ti][si][gi] = unitCentroid(rng, d)
			}
		}
	}
	return m
}

func unitCentroid(rng *rand.Rand, dim int) []float64 {
	v := make([]float64, dim)
	scale := 1.0 / math.Sqrt(float64(dim))
	for i := range v {
		v[i] = rng.NormFloat64() * scale
	}
	return v
}

// Profile returns the model profile.
func (m *MockEmbedder) Profile() Profile { return m.profile }

// Embed encodes each text independently. Output order matches input order.
func (m *MockEmbedder) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([][]float64, len(texts))
	for i, text := range texts {
		out[i] = m.embedOne(text)
	}
	return out, nil
}

const (
	weightTopic = 0.35
	weightSub   = 0.55
	weightGroup = 1.15
)

func (m *MockEmbedder) embedOne(text string) []float64 {
	p := m.profile
	d := p.Dim
	loc := corpus.Locate(m.topics, text)
	rng := rand.New(rand.NewPCG(p.Seed^0x517cc1b727220a95, fnvHash(text)))
	noiseScale := p.NoiseSigma / math.Sqrt(float64(d))
	v := make([]float64, d)
	for i := 0; i < d; i++ {
		signal := 0.0
		if loc.TopicIndex >= 0 && loc.TopicIndex < len(m.topicC) {
			signal += weightTopic * m.topicC[loc.TopicIndex][i]
		}
		if loc.SubIndex >= 0 && loc.SubIndex < len(m.subC[loc.TopicIndex]) {
			signal += weightSub * m.subC[loc.TopicIndex][loc.SubIndex][i]
		}
		if loc.GroupIndex >= 0 && loc.GroupIndex < len(m.groupC[loc.TopicIndex][loc.SubIndex]) {
			signal += weightGroup * m.groupC[loc.TopicIndex][loc.SubIndex][loc.GroupIndex][i]
		}
		v[i] = signal + rng.NormFloat64()*noiseScale
	}
	if p.Normalization == NormL2 {
		v = vec.L2Normalize(v)
	}
	return v
}

func fnvHash(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// EmbedParallel encodes texts with a bounded worker pool while preserving
// output order. It demonstrates standard-library goroutine/channel
// orchestration for batch embedding.
func EmbedParallel(ctx context.Context, e Embedder, texts []string, workers int) ([][]float64, error) {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers > len(texts) && len(texts) > 0 {
		workers = len(texts)
	}
	out := make([][]float64, len(texts))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i, text := range texts {
		wg.Add(1)
		go func(idx int, t string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-workerCtx.Done():
				return
			}
			vectors, err := e.Embed(workerCtx, []string{t})
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				mu.Unlock()
				return
			}
			out[idx] = vectors[0]
		}(i, text)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}
