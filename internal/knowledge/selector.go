package knowledge

import "time"

// SelectVersion 选出文档在查询时点 at 应使用的版本：
//  1. 用生效期/失效期过滤出 at 时点生效的候选；
//  2. 通过本地 mock 替换关系消解候选间的新旧关系，沿替换链走到链头；
//  3. 若剩余多个互不构成替换关系的候选，返回 ErrVersionConflict；无候选返回 ErrNoVersion。
func SelectVersion(c *Catalog, documentID string, at time.Time) (*Version, error) {
	candidates := c.EffectiveVersions(documentID, at)
	if len(candidates) == 0 {
		return nil, ErrNoVersion
	}

	// 找出被其他生效版本替换掉的候选。
	superseded := map[string]bool{}
	for _, current := range candidates {
		for _, next := range candidates {
			if current.ID == next.ID {
				continue
			}
			if c.decider.Replaces(c, current, next, at) {
				superseded[current.ID] = true
			}
		}
	}

	var heads []*Version
	for _, v := range candidates {
		if !superseded[v.ID] {
			heads = append(heads, v)
		}
	}
	if len(heads) == 0 {
		return nil, ErrVersionConflict
	}
	if len(heads) > 1 {
		return nil, ErrVersionConflict
	}
	return heads[0], nil
}

// SelectAcrossDocuments 对目录内每个文档执行版本选择，跳过该时点无生效版本的文档。
func SelectAcrossDocuments(c *Catalog, at time.Time) map[string]*Version {
	out := make(map[string]*Version)
	for _, docID := range c.Documents() {
		if v, err := SelectVersion(c, docID, at); err == nil {
			out[docID] = v
		}
	}
	return out
}
