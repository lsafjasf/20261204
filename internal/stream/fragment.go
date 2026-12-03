package stream

// Fragment 是流式到达的工具调用参数片段。
type Fragment struct {
	CallID  string `json:"call_id"`
	BatchID string `json:"batch_id"`
	Tool    string `json:"tool"`
	Seq     int    `json:"seq"`
	Total   int    `json:"total"`
	Data    string `json:"data"`
	Final   bool   `json:"final"`
}

// IngestResult 描述一个片段被接收后的处理结果。
type IngestResult int

const (
	ResultDuplicate   IngestResult = iota // 重复片段，已丢弃
	ResultBuffered                        // 按序接收，进入缓冲
	ResultReordered                       // 乱序片段，已写入乱序暂存
	ResultAssembled                       // 拼接完成并通过校验，进入待执行
	ResultSchemaError                     // 拼接完成但 Schema 不匹配
)

func (r IngestResult) String() string {
	switch r {
	case ResultDuplicate:
		return "duplicate"
	case ResultBuffered:
		return "buffered"
	case ResultReordered:
		return "reordered"
	case ResultAssembled:
		return "assembled"
	case ResultSchemaError:
		return "schema_error"
	default:
		return "unknown"
	}
}

// Status 是一次工具调用在系统中的生命周期状态。
type Status string

const (
	StatusAssembling  Status = "assembling"   // 片段拼接中
	StatusPending     Status = "pending"      // 校验通过，待执行
	StatusExecuted    Status = "executed"     // 已执行
	StatusSchemaError Status = "schema_error" // Schema 不匹配，已拒绝
	StatusIsolated    Status = "isolated"     // 半截调用，进入隔离队列
	StatusCancelled   Status = "cancelled"    // 已取消并释放
)

// Record 是一次调用的状态记录，用于状态页按批次展示。
type Record struct {
	CallID     string `json:"call_id"`
	BatchID    string `json:"batch_id"`
	Tool       string `json:"tool"`
	Status     Status `json:"status"`
	Received   int    `json:"received"`
	Total      int    `json:"total"`
	Duplicates int    `json:"duplicates"`
	Reordered  int    `json:"reordered"`
	Detail     string `json:"detail,omitempty"`
}
