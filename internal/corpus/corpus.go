// Package corpus defines the deterministic local evaluation corpus used by
// the mock embedding models. It contains topics, sub-topics, small semantic
// groups (each group is the relevant set of one query), documents and
// labeled queries. Everything is generated from fixed constants so that
// recall comparisons are reproducible across runs and restarts.
package corpus

import (
	"fmt"
	"strings"
)

// Topic is a coarse semantic area.
type Topic struct {
	ID       string
	Name     string
	Keywords []string
	Subs     []SubTopic
}

// SubTopic is a finer area inside a topic.
type SubTopic struct {
	ID      string
	Name    string
	Keyword string
	Groups  []Group
}

// Group is a tight semantic cluster: the three documents in a group are
// the relevant set for the group's query.
type Group struct {
	ID    string
	Name  string
	Docs  []Document
	Query Query
}

// Document is an indexed corpus item.
type Document struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	TopicID string `json:"topic_id"`
	SubID   string `json:"sub_id"`
	GroupID string `json:"group_id"`
}

// Query is a labeled evaluation query. Relevant lists the group documents.
type Query struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	TopicID  string   `json:"topic_id"`
	SubID    string   `json:"sub_id"`
	GroupID  string   `json:"group_id"`
	Relevant []string `json:"relevant"`
}

// Corpus is the full deterministic dataset.
type Corpus struct {
	Topics    []Topic
	Documents []Document
	Queries   []Query
}

type subSpec struct {
	id         string
	name       string
	keyword    string
	groupNames []string
}

type topicSpec struct {
	id       string
	name     string
	keywords []string
	subs     []subSpec
}

// topicCatalog is the fixed, disjoint-keyword semantic catalog.
var topicCatalog = []topicSpec{
	{
		id: "topic-vector-db", name: "向量数据库",
		keywords: []string{"向量数据库", "向量索引", "向量检索", "ANN"},
		subs: []subSpec{
			{id: "sub-hnsw", name: "HNSW 图索引", keyword: "HNSW", groupNames: []string{"多层图构建", "邻接表剪枝"}},
			{id: "sub-ivf", name: "IVF 聚类分区", keyword: "IVF", groupNames: []string{"聚类中心训练", "探针数调优"}},
			{id: "sub-pq", name: "乘积量化压缩", keyword: "PQ", groupNames: []string{"码本训练", "压缩比评估"}},
			{id: "sub-filter", name: "元数据过滤检索", keyword: "元数据过滤", groupNames: []string{"过滤下推", "标量条件"}},
		},
	},
	{
		id: "topic-embedding", name: "嵌入模型",
		keywords: []string{"嵌入模型", "文本向量", "向量化", "Embedding"},
		subs: []subSpec{
			{id: "sub-dim", name: "向量维度选择", keyword: "维度", groupNames: []string{"维度权衡", "降维影响"}},
			{id: "sub-norm", name: "归一化策略", keyword: "归一化", groupNames: []string{"L2 归一化", "原始模长"}},
			{id: "sub-batch", name: "批量编码", keyword: "批次编码", groupNames: []string{"批大小", "并发编码"}},
			{id: "sub-token", name: "文本截断", keyword: "Token 截断", groupNames: []string{"超长文本", "截断策略"}},
		},
	},
	{
		id: "topic-recall", name: "召回评估",
		keywords: []string{"召回率", "召回对照", "召回评估", "Recall"},
		subs: []subSpec{
			{id: "sub-recall-k", name: "Recall@K 指标", keyword: "Recall@K", groupNames: []string{"TopK 命中", "Macro 平均"}},
			{id: "sub-ground-truth", name: "相关性标注", keyword: "Ground Truth", groupNames: []string{"标注集构建", "相关文档判定"}},
			{id: "sub-gate", name: "迁移门禁", keyword: "迁移门禁", groupNames: []string{"重建前对照", "阈值判定"}},
			{id: "sub-ab", name: "新旧对照实验", keyword: "A/B 对照", groupNames: []string{"同一查询集", "指标对齐"}},
		},
	},
	{
		id: "topic-similarity", name: "相似度分布",
		keywords: []string{"相似度分布", "相似度", "分布直方图", "相似度校准"},
		subs: []subSpec{
			{id: "sub-cosine", name: "余弦相似度", keyword: "余弦相似", groupNames: []string{"夹角计算", "分数区间"}},
			{id: "sub-dot", name: "内积打分", keyword: "内积", groupNames: []string{"模长影响", "点积分布"}},
			{id: "sub-hist", name: "直方图统计", keyword: "直方图", groupNames: []string{"分桶计数", "分位数"}},
			{id: "sub-sep", name: "正负样本分离", keyword: "正负分离", groupNames: []string{"相关分数", "无关分数"}},
		},
	},
	{
		id: "topic-go", name: "Go 标准库编排",
		keywords: []string{"Go 标准库", "Golang", "goroutine", "标准库编排"},
		subs: []subSpec{
			{id: "sub-http", name: "net/http 路由", keyword: "net/http", groupNames: []string{"方法路由", "中间件"}},
			{id: "sub-json", name: "encoding/json", keyword: "encoding/json", groupNames: []string{"结构体标签", "JSON 编解码"}},
			{id: "sub-concurrency", name: "并发编排", keyword: "context", groupNames: []string{"Worker 池", "优雅关闭"}},
			{id: "sub-rand", name: "确定性随机", keyword: "math/rand", groupNames: []string{"种子复现", "PCG 随机源"}},
		},
	},
	{
		id: "topic-persistence", name: "JSON 持久化",
		keywords: []string{"JSON 持久化", "映射文件", "落盘", "持久化"},
		subs: []subSpec{
			{id: "sub-mapping", name: "文档版本映射", keyword: "文档与版本映射", groupNames: []string{"映射结构", "版本引用"}},
			{id: "sub-atomic", name: "原子替换写入", keyword: "原子写入", groupNames: []string{"临时文件", "rename 替换"}},
			{id: "sub-reload", name: "启动恢复", keyword: "启动加载", groupNames: []string{"映射读取", "索引重建"}},
			{id: "sub-backup", name: "备份与回滚", keyword: "回滚", groupNames: []string{"版本保留", "切回旧版"}},
		},
	},
	{
		id: "topic-api", name: "迁移接口",
		keywords: []string{"迁移页接口", "HTTP 接口", "API 编排", "接口处理"},
		subs: []subSpec{
			{id: "sub-page", name: "迁移控制台页面", keyword: "迁移页", groupNames: []string{"页面数据接口", "流程按钮"}},
			{id: "sub-search-api", name: "单版本检索接口", keyword: "检索接口", groupNames: []string{"版本参数", "禁止混查"}},
			{id: "sub-compare-api", name: "对照接口", keyword: "对照接口", groupNames: []string{"规格对照", "分布返回"}},
			{id: "sub-rebuild-api", name: "重建接口", keyword: "重建索引", groupNames: []string{"门禁校验", "版本提升"}},
		},
	},
	{
		id: "topic-isolation", name: "索引隔离",
		keywords: []string{"索引隔离", "版本索引", "不可混查", "向量版本"},
		subs: []subSpec{
			{id: "sub-registry", name: "版本索引注册表", keyword: "注册表", groupNames: []string{"按版本取用", "元数据"}},
			{id: "sub-query-guard", name: "查询版本约束", keyword: "版本约束", groupNames: []string{"显式版本", "拒绝跨版"}},
			{id: "sub-retain", name: "旧索引保留", keyword: "旧版保留", groupNames: []string{"双索引共存", "随时回查"}},
			{id: "sub-namespace", name: "命名空间", keyword: "命名空间", groupNames: []string{"向量空间独立", "维度隔离"}},
		},
	},
}

// Topics builds the Topic catalog with generated documents and queries.
func Topics() []Topic {
	topics := make([]Topic, 0, len(topicCatalog))
	docSeq := 0
	qSeq := 0
	for _, ts := range topicCatalog {
		t := Topic{ID: ts.id, Name: ts.name, Keywords: append([]string{ts.name}, ts.keywords...)}
		for _, ss := range ts.subs {
			sub := SubTopic{ID: ss.id, Name: ss.name, Keyword: ss.keyword}
			for gi, gname := range ss.groupNames {
				gid := fmt.Sprintf("%s-g%d", ss.id, gi+1)
				g := Group{ID: gid, Name: gname}
				for di := 1; di <= 3; di++ {
					docSeq++
					id := fmt.Sprintf("doc-%03d", docSeq)
					title := fmt.Sprintf("%s｜%s｜%s 案例%d", t.Name, sub.Name, gname, di)
					g.Docs = append(g.Docs, Document{
						ID: id, Title: title, TopicID: t.ID, SubID: sub.ID, GroupID: gid,
					})
				}
				qSeq++
				qid := fmt.Sprintf("q-%03d", qSeq)
				qtext := fmt.Sprintf("在%s场景下，如何实践「%s」（%s）？", t.Name, gname, sub.Keyword)
				relevant := make([]string, 0, 3)
				for _, d := range g.Docs {
					relevant = append(relevant, d.ID)
				}
				g.Query = Query{
					ID: qid, Text: qtext, TopicID: t.ID, SubID: sub.ID,
					GroupID: gid, Relevant: relevant,
				}
				sub.Groups = append(sub.Groups, g)
			}
			t.Subs = append(t.Subs, sub)
		}
		topics = append(topics, t)
	}
	return topics
}

// Build assembles the flat document and query lists from the fixed catalog.
func Build() *Corpus {
	topics := Topics()
	c := &Corpus{Topics: topics}
	for _, t := range topics {
		for _, s := range t.Subs {
			for _, g := range s.Groups {
				c.Documents = append(c.Documents, g.Docs...)
				c.Queries = append(c.Queries, g.Query)
			}
		}
	}
	return c
}

// Locate scans text against the whole semantic catalog (topic names and
// keywords, sub-topic names/keywords and group names) and returns the best
// semantic location. Deepest match wins (group > sub-topic > topic); ties
// are resolved by term length so a specific phrase beats a generic token
// that happens to be a substring.
func Locate(topics []Topic, text string) SubLocator {
	lower := strings.ToLower(text)
	best := termHit{}
	has := false
	consider := func(term string, topicIdx, subIdx, groupIdx, depth int) {
		term = strings.ToLower(strings.TrimSpace(term))
		if term == "" || !strings.Contains(lower, term) {
			return
		}
		hit := termHit{
			topicIndex: topicIdx, subIndex: subIdx, groupIndex: groupIdx,
			depth: depth, length: len([]rune(term)),
		}
		if !has || hit.depth > best.depth ||
			(hit.depth == best.depth && hit.length > best.length) {
			best = hit
			has = true
		}
	}
	for ti, t := range topics {
		for _, kw := range t.Keywords {
			consider(kw, ti, -1, -1, 0)
		}
		for si, s := range t.Subs {
			consider(s.Name, ti, si, -1, 1)
			consider(s.Keyword, ti, si, -1, 1)
			for gi, g := range s.Groups {
				consider(g.Name, ti, si, gi, 2)
			}
		}
	}
	if !has {
		return SubLocator{TopicIndex: -1, SubIndex: -1, GroupIndex: -1}
	}
	return SubLocator{
		TopicIndex: best.topicIndex, SubIndex: best.subIndex,
		GroupIndex: best.groupIndex, Found: true,
	}
}

type termHit struct {
	topicIndex int
	subIndex   int
	groupIndex int
	depth      int
	length     int
}

// SubLocator describes the detected semantic location of a text.
type SubLocator struct {
	TopicIndex int
	SubIndex   int
	GroupIndex int
	Found      bool
}
