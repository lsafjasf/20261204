package knowledge

import "time"

// ReplacementDecider 根据本地替换关系判断 next 是否替换了 current。
// 由本地 mock 实现，不依赖任何外部服务。
type ReplacementDecider interface {
	Replaces(chain *Catalog, current, next *Version, at time.Time) bool
}

// Catalog 是内存版本目录（本地 mock 数据源）。
type Catalog struct {
	versions []*Version
	decider  ReplacementDecider
}

// NewCatalog 用版本集合与替换判定器构造目录。
func NewCatalog(versions []*Version, decider ReplacementDecider) *Catalog {
	copied := make([]*Version, len(versions))
	copy(copied, versions)
	return &Catalog{versions: copied, decider: decider}
}

// Versions 返回目录中的全部版本。
func (c *Catalog) Versions() []*Version {
	out := make([]*Version, len(c.versions))
	copy(out, c.versions)
	return out
}

// Add 追加新版本（模拟新版本到达）。
func (c *Catalog) Add(v *Version) {
	c.versions = append(c.versions, v)
}

// ByID 按版本 ID 查找。
func (c *Catalog) ByID(id string) *Version {
	for _, v := range c.versions {
		if v.ID == id {
			return v
		}
	}
	return nil
}

// EffectiveVersions 返回文档在 at 时点处于生效区间内的全部版本，
// 生效判断仅基于标准库 time.Time。
func (c *Catalog) EffectiveVersions(documentID string, at time.Time) []*Version {
	var out []*Version
	for _, v := range c.versions {
		if v.DocumentID == documentID && v.EffectiveAt(at) {
			out = append(out, v)
		}
	}
	return out
}

// Documents 返回全部文档 ID。
func (c *Catalog) Documents() []string {
	seen := map[string]struct{}{}
	var out []string
	for _, v := range c.versions {
		if _, ok := seen[v.DocumentID]; !ok {
			seen[v.DocumentID] = struct{}{}
			out = append(out, v.DocumentID)
		}
	}
	return out
}

// MockReplacementDecider 是替换判断的本地 mock：
// 仅当 next 在 at 时点生效，且 next.Replaces 直接或传递指向 current 时判定为替换。
type MockReplacementDecider struct{}

func (MockReplacementDecider) Replaces(chain *Catalog, current, next *Version, at time.Time) bool {
	if !next.EffectiveAt(at) || current == nil {
		return false
	}
	cursor := next
	visited := map[string]struct{}{}
	for cursor.Replaces != "" {
		if cursor.Replaces == current.ID {
			return true
		}
		if _, ok := visited[cursor.ID]; ok {
			return false // 替换链出现环，防御性退出
		}
		visited[cursor.ID] = struct{}{}
		prev := chain.ByID(cursor.Replaces)
		if prev == nil {
			return false
		}
		cursor = prev
	}
	return false
}

// InReplacementChain 判断 targetID 是否处于 version 的替换链上
// （即 version 直接或传递替换了 targetID），不考虑时点，供答案过期判定使用。
func InReplacementChain(chain *Catalog, version *Version, targetID string) bool {
	cursor := version
	visited := map[string]struct{}{}
	for cursor != nil && cursor.Replaces != "" {
		if cursor.Replaces == targetID {
			return true
		}
		if _, ok := visited[cursor.ID]; ok {
			return false
		}
		visited[cursor.ID] = struct{}{}
		cursor = chain.ByID(cursor.Replaces)
	}
	return false
}

// inReplacementChain 是包内小写别名，便于 retriever 调用。
func inReplacementChain(chain *Catalog, version *Version, targetID string) bool {
	return InReplacementChain(chain, version, targetID)
}
