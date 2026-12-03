// Package app 装配本地 mock 版本目录、检索器、快照与审计存储。
package app

import (
	"github.com/example/knowledge-retrieval/internal/knowledge"
	"github.com/example/knowledge-retrieval/internal/mockdata"
)

// Container 聚合运行期依赖。
type Container struct {
	Catalog   *knowledge.Catalog
	Retriever *knowledge.Retriever
	Audits    *knowledge.AuditStore
	Snapshots *knowledge.SnapshotStore
	Answers   *knowledge.AnswerRegistry
}

// Build 在 dir 下构造全部组件，并用本地 mock 数据初始化版本目录。
func Build(dir string, clock knowledge.Clock) (*Container, error) {
	catalog := knowledge.NewCatalog(mockdata.SeedVersions(), knowledge.MockReplacementDecider{})
	snapshots := knowledge.NewSnapshotStore(dir)
	audits, err := knowledge.NewAuditStore(dir)
	if err != nil {
		return nil, err
	}
	answers := knowledge.NewAnswerRegistry()
	retriever := knowledge.NewRetriever(catalog,
		&knowledge.MockEvidenceMerger{},
		knowledge.TagMatcher{},
		clock, snapshots, audits, answers)
	return &Container{
		Catalog:   catalog,
		Retriever: retriever,
		Audits:    audits,
		Snapshots: snapshots,
		Answers:   answers,
	}, nil
}
