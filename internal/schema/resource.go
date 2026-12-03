package schema

import "time"

// ResourceRecord 是 mock 模型为单次调用记录的实际资源消耗。
// 被对冲取消的请求同样会留下记录，用于取消方的成本审计。
type ResourceRecord struct {
	RequestID string    `json:"request_id"`
	Model     string    `json:"model"`
	Usage     Usage     `json:"usage"`
	Canceled  bool      `json:"canceled"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
}

// ResourcePage 是 /resources 返回的分页资源页。
type ResourcePage struct {
	SchemaVersion string           `json:"schema_version"`
	Model         string           `json:"model"`
	Page          int              `json:"page"`
	PageSize      int              `json:"page_size"`
	Total         int              `json:"total"`
	Records       []ResourceRecord `json:"records"`
}
