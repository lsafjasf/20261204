package knowledge

import "errors"

// 领域错误，调用方可用 errors.Is 判定。
var (
	// ErrVersionConflict 同一替换链上存在多个同时生效候选，数据本身有歧义。
	ErrVersionConflict = errors.New("knowledge: 同一文档在该时点存在多个生效版本，替换关系无法消解冲突")
	// ErrNoVersion 该时点没有任何生效版本。
	ErrNoVersion = errors.New("knowledge: 查询时点没有生效版本")
	// ErrMixedVersions 证据合并时混入了不同版本的片段。
	ErrMixedVersions = errors.New("knowledge: 不能把多个版本的片段混进同一证据集")
	// ErrSnapshotMissing 答案引用的 JSON 快照文件不存在。
	ErrSnapshotMissing = errors.New("knowledge: 旧引用快照不存在")
)
