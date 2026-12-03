package checkpoint

import "time"

// Step 描述智能体执行过的一个历史步骤。
type Step struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Tool     string `json:"tool"`
	ReadOnly bool   `json:"read_only"`
	Input    string `json:"input"`
}

// ToolResult 是步骤对应的工具调用结果。
type ToolResult struct {
	StepID  string `json:"step_id"`
	Output  string `json:"output"`
	IsError bool   `json:"is_error"`
}

// Todo 是待办事项。
type Todo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

// Evidence 是下一步执行所需保留的证据。
type Evidence struct {
	StepID string `json:"step_id"`
	Source string `json:"source"`
	Detail string `json:"detail"`
}

// Checkpoint 是压缩前的原始检查点。
type Checkpoint struct {
	ID            string       `json:"id"`
	SchemaVersion int          `json:"schema_version"`
	CreatedAt     time.Time    `json:"created_at"`
	Steps         []Step       `json:"steps"`
	ToolResults   []ToolResult `json:"tool_results"`
	Todos         []Todo       `json:"todos"`
}

// Summary 记录检查点的压缩摘要。
type Summary struct {
	CheckpointID  string    `json:"checkpoint_id"`
	StepCount     int       `json:"step_count"`
	ResultCount   int       `json:"result_count"`
	TodoCount     int       `json:"todo_count"`
	ReadOnlyCount int       `json:"read_only_count"`
	EvidenceCount int       `json:"evidence_count"`
	Notes         string    `json:"notes"`
	GeneratedAt   time.Time `json:"generated_at"`
}

// compressedBundle 是被压缩的历史数据载荷。
type compressedBundle struct {
	Steps       []Step       `json:"steps"`
	ToolResults []ToolResult `json:"tool_results"`
	Todos       []Todo       `json:"todos"`
}

// CompressedCheckpoint 是压缩后的检查点，证据与摘要独立保留。
type CompressedCheckpoint struct {
	ID            string     `json:"id"`
	SchemaVersion int        `json:"schema_version"`
	CreatedAt     time.Time  `json:"created_at"`
	CompressedAt  time.Time  `json:"compressed_at"`
	Payload       []byte     `json:"payload"`
	Evidence      []Evidence `json:"evidence"`
	Summary       Summary    `json:"summary"`
}
