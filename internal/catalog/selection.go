package catalog

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Selection 是某一路由主题的索引选择结果。
// 当两个在线索引同时匹配主题时，Primary 与 Rival 均有值，构成双索引冲突，
// 两者都会作为冲突来源保留在路由记录中。
type Selection struct {
	Topic       string   `json:"topic"`
	Primary     Index    `json:"primary"`
	Rival       *Index   `json:"rival,omitempty"`
	Conflicted  bool     `json:"conflicted"`
	ExcludedIDs []string `json:"excludedIDs,omitempty"`
	Reason      string   `json:"reason"`
}

// Select 按主题与可选版本选择索引；已下线的索引直接排除并记录其 ID。
// 未指定版本时，同主题存在多个在线索引即判定为双索引冲突，
// 取版本较高者为主选，另一个作为对端来源保留。
func Select(indexes []Index, topic, version string) Selection {
	online, excluded := partitionByStatus(indexes, topic)
	result := Selection{Topic: topic, ExcludedIDs: excluded}
	if len(online) == 0 {
		result.Reason = "no online index for topic"
		return result
	}

	if version != "" {
		for _, idx := range online {
			if idx.Version == version {
				result.Primary = idx
				result.Reason = "explicit version match"
				return result
			}
		}
		result.Reason = "no online index matches requested version"
		return result
	}

	sortByVersionDesc(online)
	result.Primary = online[0]
	if len(online) >= 2 {
		rival := online[1]
		result.Rival = &rival
		result.Conflicted = true
		result.Reason = "two online indexes match; higher version selected, rival kept as conflict source"
	} else {
		result.Reason = "single online index"
	}
	return result
}

func partitionByStatus(indexes []Index, topic string) (online []Index, excluded []string) {
	for _, idx := range indexes {
		if idx.Topic != topic {
			continue
		}
		if idx.Status == StatusOffline {
			excluded = append(excluded, idx.ID)
			continue
		}
		online = append(online, idx)
	}
	slices.Sort(excluded)
	return online, excluded
}

// sortByVersionDesc 按点分数字版本号降序排序；无法解析的片段按 0 处理，
// 解析不出数字时回退为字符串比较，保证排序确定。
func sortByVersionDesc(indexes []Index) {
	slices.SortFunc(indexes, func(a, b Index) int {
		if compared := compareVersions(a.Version, b.Version); compared != 0 {
			return -compared
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		na, nb := segment(pa, i), segment(pb, i)
		if na != nb {
			return cmp.Compare(na, nb)
		}
	}
	return 0
}

func segment(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
	if err != nil {
		return 0
	}
	return n
}
