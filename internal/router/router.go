package router

import (
	"iter"
	"slices"
	"strings"
	"time"

	"knowledgegate/internal/catalog"
)

// Hit 描述一次主题命中。
type Hit struct {
	Topic   string `json:"topic"`
	Version string `json:"version,omitempty"`
}

// Record 是一次查询的路由记录，保留每个主题的选择结果与冲突来源。
type Record struct {
	QueryID     string              `json:"queryID"`
	RawQuestion string              `json:"rawQuestion"`
	Hits        []Hit               `json:"hits"`
	Fuzzy       bool                `json:"fuzzy"`
	Parallel    bool                `json:"parallel"`
	Selections  []catalog.Selection `json:"selections"`
	ExcludedIDs []string            `json:"excludedIDs,omitempty"`
	CreatedAt   time.Time           `json:"createdAt"`
}

// Router 依据目录与主题关键词生成路由记录。
type Router struct {
	catalog  *catalog.Catalog
	keywords map[string][]string
}

func New(c *catalog.Catalog, keywords map[string][]string) *Router {
	return &Router{catalog: c, keywords: keywords}
}

// Route 解析问题中的主题与版本，决定单路还是并行多路路由。
// 模糊问题（命中多个主题，或一个主题都没命中）会对全部主题并行查询。
func (r *Router) Route(queryID, question, explicitVersion string) Record {
	now := time.Now().UTC()
	hits := r.match(question)
	topics := topicsOf(hits)
	fuzzy := len(hits) == 0 || len(hits) > 1

	if fuzzy && len(hits) == 0 {
		topics = r.catalog.Topics()
	}

	all := r.catalog.All()
	selections := make([]catalog.Selection, 0, len(topics))
	excluded := map[string]struct{}{}
	for _, topic := range topics {
		version := explicitVersion
		if version == "" {
			if hit, ok := findHit(hits, topic); ok {
				version = hit.Version
			}
		}
		sel := catalog.Select(all, topic, version)
		selections = append(selections, sel)
		for _, id := range sel.ExcludedIDs {
			excluded[id] = struct{}{}
		}
	}

	excludedIDs := make([]string, 0, len(excluded))
	for id := range excluded {
		excludedIDs = append(excludedIDs, id)
	}
	slices.Sort(excludedIDs)

	return Record{
		QueryID:     queryID,
		RawQuestion: question,
		Hits:        hits,
		Fuzzy:       fuzzy,
		Parallel:    fuzzy,
		Selections:  selections,
		ExcludedIDs: excludedIDs,
		CreatedAt:   now,
	}
}

// RoutableIndexes 返回本次路由真正参与召回的在线索引 ID。
func RoutableIndexes(rec Record) []string {
	ids := make([]string, 0, len(rec.Selections))
	for _, sel := range rec.Selections {
		if sel.Primary.ID != "" {
			ids = append(ids, sel.Primary.ID)
		}
		if sel.Rival != nil {
			ids = append(ids, sel.Rival.ID)
		}
	}
	return ids
}

func (r *Router) match(question string) []Hit {
	normalized := strings.ToLower(question)
	var hits []Hit
	for topic, words := range r.keywords {
		matched := false
		for _, word := range words {
			if strings.Contains(normalized, strings.ToLower(word)) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		hits = append(hits, Hit{Topic: topic, Version: parseVersion(question)})
	}
	slices.SortFunc(hits, func(a, b Hit) int { return strings.Compare(a.Topic, b.Topic) })
	return hits
}

// parseVersion 提取形如 v2 或 v2.1 的版本标记，返回纯版本号。
func parseVersion(question string) string {
	for token := range tokens(strings.ToLower(question)) {
		if strings.HasPrefix(token, "v") {
			rest := token[1:]
			if rest != "" && isNumericVersion(rest) {
				return rest
			}
		}
	}
	return ""
}

func tokens(s string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, token := range strings.FieldsFunc(s, func(r rune) bool {
			return r == ' ' || r == ',' || r == '，' || r == '。' || r == '？' || r == '?'
		}) {
			if !yield(token) {
				return
			}
		}
	}
}

func isNumericVersion(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func topicsOf(hits []Hit) []string {
	topics := make([]string, 0, len(hits))
	for _, hit := range hits {
		topics = append(topics, hit.Topic)
	}
	return topics
}

func findHit(hits []Hit, topic string) (Hit, bool) {
	for _, hit := range hits {
		if hit.Topic == topic {
			return hit, true
		}
	}
	return Hit{}, false
}
