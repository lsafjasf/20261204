package knowledge

import "strings"

// FragmentMatcher 由本地 mock 决定一次查询命中版本内的哪些片段。
type FragmentMatcher interface {
	Match(query string, version *Version) []*Fragment
}

// TagMatcher 是本地 mock 匹配器：查询文本（小写）包含片段标签或标题关键词即命中。
type TagMatcher struct{}

func (TagMatcher) Match(query string, version *Version) []*Fragment {
	q := strings.ToLower(query)
	var hits []*Fragment
	for _, f := range version.Fragments {
		matched := strings.Contains(q, strings.ToLower(f.Title))
		for _, tag := range f.Tags {
			if strings.Contains(q, strings.ToLower(tag)) {
				matched = true
				break
			}
		}
		if matched {
			hits = append(hits, f)
		}
	}
	return hits
}
