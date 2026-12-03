package memoryscope

import "context"

// Store 抽象记忆、授权与使用记录的持久化。
// 三类数据分别落到独立的 JSON 文件，授权与使用记录必须可追溯。
type Store interface {
	LoadMemories(ctx context.Context) ([]Memory, error)
	SaveMemories(ctx context.Context, memories []Memory) error
	LoadGrants(ctx context.Context) ([]Grant, error)
	SaveGrants(ctx context.Context, grants []Grant) error
	LoadUsage(ctx context.Context) ([]UsageRecord, error)
	SaveUsage(ctx context.Context, records []UsageRecord) error
}

const (
	memoriesFile = "memories.json"
	grantsFile   = "grants.json"
	usageFile    = "usage_records.json"
)
