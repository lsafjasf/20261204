// Package billing 按两路 mock 返回的实际资源消耗计价，
// 保证一次对冲请求只有胜出方会被计费，重复出账尝试写入审计记录而不是再次扣款。
package billing

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"hedge/internal/schema"
)

// Duration 包装 time.Duration，让 JSON 中以 "100ms" 这样的可读字符串持久化。
type Duration time.Duration

// String 返回 Go 风格的持续时间文本。
func (d Duration) String() string { return time.Duration(d).String() }

// MarshalJSON 把持续时间编码为带单位的字符串。
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// UnmarshalJSON 兼容字符串形式（如 "100ms"）与历史裸纳秒数字。
func (d *Duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		parsed, err := time.ParseDuration(text)
		if err != nil {
			return err
		}
		*d = Duration(parsed)
		return nil
	}
	var nanos int64
	if err := json.Unmarshal(data, &nanos); err != nil {
		return err
	}
	*d = Duration(nanos)
	return nil
}

// ErrAlreadyBilled 表示同一逻辑请求已经存在一笔有效账单。
var ErrAlreadyBilled = errors.New("billing: request already billed, duplicate charge rejected")

// Price 是单个模型每千 token 的单价，分别对输入和输出计价。
type Price struct {
	PerThousandPrompt     float64
	PerThousandCompletion float64
}

// Cost 按实际 token 消耗计算金额。
func (p Price) Cost(usage schema.Usage) float64 {
	return float64(usage.PromptTokens)/1000*p.PerThousandPrompt +
		float64(usage.CompletionTokens)/1000*p.PerThousandCompletion
}

// Branch 是单路（主或备）调用的资源与计费结果。
type Branch struct {
	Role     string       `json:"role"`
	Model    string       `json:"model"`
	Usage    schema.Usage `json:"usage"`
	Cost     float64      `json:"cost"`
	Canceled bool         `json:"canceled"`
	Billed   bool         `json:"billed"`
	Note     string       `json:"note,omitempty"`
}

// DuplicateCharge 记录一次被拦截的重复计费尝试。
type DuplicateCharge struct {
	RequestID      string    `json:"request_id"`
	AttemptedModel string    `json:"attempted_model"`
	Amount         float64   `json:"amount"`
	Blocked        bool      `json:"blocked"`
	Reason         string    `json:"reason"`
	At             time.Time `json:"at"`
}

// Record 是一次对冲请求的完整计费与胜出记录。
type Record struct {
	RequestID        string            `json:"request_id"`
	WinnerModel      string            `json:"winner_model"`
	WinnerBranch     string            `json:"winner_branch"`
	HedgeWinner      bool              `json:"hedge_winner"`
	HedgeDelay       Duration          `json:"hedge_delay"`
	BillableCost     float64           `json:"billable_cost"`
	Branches         []Branch          `json:"branches"`
	DuplicateCharges []DuplicateCharge `json:"duplicate_charges"`
	CreatedAt        time.Time         `json:"created_at"`

	billedModel string
}

// Ledger 是并发安全的计费账本。
type Ledger struct {
	mu      sync.Mutex
	records map[string]*Record
	order   []string
	prices  map[string]Price
}

// NewLedger 创建账本并注册各模型单价。
func NewLedger(prices map[string]Price) *Ledger {
	copied := make(map[string]Price, len(prices))
	for model, price := range prices {
		copied[model] = price
	}
	return &Ledger{records: map[string]*Record{}, prices: copied}
}

// StartRecord 为一次对冲请求登记账本条目。
func (l *Ledger) StartRecord(requestID string, hedgeDelay time.Duration) *Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rec, ok := l.records[requestID]; ok {
		return rec
	}
	rec := &Record{
		RequestID:  requestID,
		HedgeDelay: Duration(hedgeDelay),
		Branches:   []Branch{},
		CreatedAt:  time.Now(),
	}
	l.records[requestID] = rec
	l.order = append(l.order, requestID)
	return rec
}

// AddBranch 追加一路调用的实际消耗，并按单价计算金额，但不立即出账。
func (l *Ledger) AddBranch(requestID, branchRole, model string, usage schema.Usage, canceled bool, note string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[requestID]
	if !ok {
		return
	}
	cost := l.prices[model].Cost(usage)
	rec.Branches = append(rec.Branches, Branch{
		Role:     branchRole,
		Model:    model,
		Usage:    usage,
		Cost:     cost,
		Canceled: canceled,
		Note:     note,
	})
}

// MarkWinner 标记胜出方；只有胜出方允许进入计费。
func (l *Ledger) MarkWinner(requestID, branchRole, model string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[requestID]
	if !ok {
		return
	}
	rec.WinnerModel = model
	rec.WinnerBranch = branchRole
	rec.HedgeWinner = branchRole == "backup"
}

// Price 返回某模型的注册单价，未注册时返回零价。
func (l *Ledger) Price(model string) Price {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.prices[model]
}

// Charge 尝试对某一路出账。首个成功出账者生效；
// 任何针对同一请求的后续出账都被拦截并记入 DuplicateCharges。
func (l *Ledger) Charge(requestID, model string, amount float64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.records[requestID]
	if !ok {
		return errors.New("billing: unknown request")
	}
	if rec.billedModel != "" {
		rec.DuplicateCharges = append(rec.DuplicateCharges, DuplicateCharge{
			RequestID:      requestID,
			AttemptedModel: model,
			Amount:         amount,
			Blocked:        true,
			Reason:         "loser or repeated generation must not be billed again",
			At:             time.Now(),
		})
		return ErrAlreadyBilled
	}
	rec.billedModel = model
	rec.BillableCost = amount
	for i := range rec.Branches {
		if rec.Branches[i].Model == model {
			rec.Branches[i].Billed = true
		}
	}
	return nil
}

// Snapshot 返回按创建顺序排列的记录副本。
func (l *Ledger) Snapshot() []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Record, 0, len(l.order))
	for _, id := range l.order {
		out = append(out, *l.records[id])
	}
	return out
}
