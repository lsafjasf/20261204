package recall

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Candidate 是一路索引返回的本地 mock 召回候选。
type Candidate struct {
	IndexID     string    `json:"indexID"`
	DocID       string    `json:"docID"`
	Title       string    `json:"title"`
	Confidence  float64   `json:"confidence"`
	RetrievedAt time.Time `json:"retrievedAt"`
}

// Doc 是本地 mock 知识库中的文档。
type Doc struct {
	DocID     string
	Title     string
	IndexID   string
	Keywords  []string
	BaseScore float64
}

// MockStore 是纯本地召回数据源，不访问任何外部服务。
type MockStore struct {
	docs map[string][]Doc
}

func NewMockStore(docs []Doc) *MockStore {
	store := &MockStore{docs: map[string][]Doc{}}
	for _, doc := range docs {
		store.docs[doc.IndexID] = append(store.docs[doc.IndexID], doc)
	}
	return store
}

// Query 对单路索引执行本地关键词召回，命中关键词越多置信度越高。
func (m *MockStore) Query(_ context.Context, indexID, question string) ([]Candidate, error) {
	now := time.Now().UTC()
	normalized := strings.ToLower(question)
	var candidates []Candidate
	for _, doc := range m.docs[indexID] {
		hits := 0
		for _, keyword := range doc.Keywords {
			if strings.Contains(normalized, strings.ToLower(keyword)) {
				hits++
			}
		}
		if hits == 0 {
			continue
		}
		confidence := doc.BaseScore + float64(hits)*0.05
		if confidence > 0.99 {
			confidence = 0.99
		}
		candidates = append(candidates, Candidate{
			IndexID:     indexID,
			DocID:       doc.DocID,
			Title:       doc.Title,
			Confidence:  confidence,
			RetrievedAt: now,
		})
	}
	return candidates, nil
}

// Parallel 对多路索引并行召回，任一路失败不影响其余索引。
func Parallel(ctx context.Context, store *MockStore, indexIDs []string, question string) map[string][]Candidate {
	var wg sync.WaitGroup
	var mu sync.Mutex
	results := make(map[string][]Candidate, len(indexIDs))

	for _, indexID := range indexIDs {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			candidates, err := store.Query(ctx, id, question)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				results[id] = nil
				return
			}
			results[id] = candidates
		}(indexID)
	}
	wg.Wait()
	return results
}
