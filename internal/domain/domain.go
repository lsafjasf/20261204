package domain

// Source describes where a context block came from.
type Source struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// Block is a context unit read from the local extraction mock.
type Block struct {
	ID        string `json:"id"`
	Source    Source `json:"source"`
	Priority  int    `json:"priority"`
	Version   int    `json:"version"`
	Content   string `json:"content"`
	Sensitive bool   `json:"sensitive"`
}

// ExtractionFile mirrors testdata/mock_extractions.json.
type ExtractionFile struct {
	CallID string  `json:"call_id"`
	Blocks []Block `json:"blocks"`
}

// CompressionAction mirrors one entry in testdata/mock_compressions.json.
type CompressionAction struct {
	BlockID    string `json:"block_id"`
	Action     string `json:"action"` // "compress" or "replace"
	NewContent string `json:"new_content"`
	Reason     string `json:"reason"`
}

// CompressionFile mirrors testdata/mock_compressions.json.
type CompressionFile struct {
	Actions []CompressionAction `json:"actions"`
}

// BlockRecord is the per-call audit record attached to a snapshot.
// SourceLabel never contains a raw reference for sensitive sources.
type BlockRecord struct {
	Sequence    int    `json:"sequence"`
	BlockID     string `json:"block_id"`
	SourceKind  string `json:"source_kind"`
	SourceLabel string `json:"source_label"`
	Sensitive   bool   `json:"sensitive"`
	Priority    int    `json:"priority"`
	Tokens      int    `json:"tokens"`
	Version     int    `json:"version"`
	ContentHash string `json:"content_hash"`
}

// Snapshot is an immutable, content-hashed archive of block records.
type Snapshot struct {
	ID          string        `json:"id"`
	Index       int           `json:"index"`
	CreatedAt   string        `json:"created_at"`
	PrevID      string        `json:"prev_id"`
	Reason      string        `json:"reason"`
	Records     []BlockRecord `json:"records"`
	TotalTokens int           `json:"total_tokens"`
}

// FieldChange captures one field-level difference for traceability.
type FieldChange struct {
	Field  string      `json:"field"`
	Before interface{} `json:"before"`
	After  interface{} `json:"after"`
}

// BlockChange is the item-by-item diff entry for one block.
type BlockChange struct {
	BlockID string        `json:"block_id"`
	Status  string        `json:"status"` // unchanged | changed | added | removed
	Changes []FieldChange `json:"changes,omitempty"`
}

// SnapshotDiff records every per-block difference between two snapshots.
type SnapshotDiff struct {
	FromSnapshot string        `json:"from_snapshot"`
	ToSnapshot   string        `json:"to_snapshot"`
	Changes      []BlockChange `json:"changes"`
}

// OrderedBlock is one entry of the final send order.
type OrderedBlock struct {
	Order       int    `json:"order"`
	BlockID     string `json:"block_id"`
	SourceLabel string `json:"source_label"`
	Priority    int    `json:"priority"`
	Tokens      int    `json:"tokens"`
	Version     int    `json:"version"`
}

// SendOrderPage is provided by the call result so consumers never
// reconstruct the ordering themselves.
type SendOrderPage struct {
	SnapshotID  string         `json:"snapshot_id"`
	Ordered     []OrderedBlock `json:"ordered_blocks"`
	TotalTokens int            `json:"total_tokens"`
}

// CallResult is the archived result of one model call.
type CallResult struct {
	CallID     string        `json:"call_id"`
	CreatedAt  string        `json:"created_at"`
	SnapshotID string        `json:"snapshot_id"`
	SendOrder  SendOrderPage `json:"send_order_page"`
}

// MaskedSource registers a desensitized source label.
type MaskedSource struct {
	BlockID     string `json:"block_id"`
	SourceKind  string `json:"source_kind"`
	MaskedLabel string `json:"masked_label"`
	RefHash     string `json:"ref_hash"`
}
