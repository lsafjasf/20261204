package strategy

import (
	"sync"
	"time"
)

// sessionGuard 把互斥锁封装在独立类型中，
// 避免 Session 因自带 Lock/Unlock 方法被 go vet 判定为锁类型而禁止值拷贝。
type sessionGuard struct {
	sync.RWMutex
}

// Level 标识检索升级链路上的一个级别。
type Level int

const (
	LevelBasicRecall Level = iota
	LevelExpandedRecall
	LevelRerank
	LevelDeepRerank
)

// String 返回级别的中文名称。
func (l Level) String() string {
	switch l {
	case LevelBasicRecall:
		return "基础召回"
	case LevelExpandedRecall:
		return "扩大召回"
	case LevelRerank:
		return "重排"
	case LevelDeepRerank:
		return "深度重排"
	default:
		return "未知级别"
	}
}

// Status 是一次检索会话的整体状态。
type Status string

const (
	StatusRunning   Status = "running"
	StatusPaused    Status = "paused"
	StatusSucceeded Status = "succeeded"
	StatusBudgetCap Status = "budget_capped"
	StatusCanceled  Status = "canceled"
	StatusFailed    Status = "failed"
)

// Evidence 是在某一级别新获得的一条证据。
type Evidence struct {
	DocID        string  `json:"docId"`
	Title        string  `json:"title"`
	Category     string  `json:"category"`
	Score        float64 `json:"score"`
	MatchedTerms int     `json:"matchedTerms,omitempty"`
	TitleHit     bool    `json:"titleHit,omitempty"`
	Content      string  `json:"content"`
}

// Decision 记录一次级别执行的完整决策信息，会被持久化到 JSON。
type Decision struct {
	Level          int        `json:"level"`
	LevelName      string     `json:"levelName"`
	Action         string     `json:"action"`
	Confidence     float64    `json:"confidence"`
	ConfidenceGate float64    `json:"confidenceGate"`
	Cost           int        `json:"cost"`
	BudgetBefore   int        `json:"budgetBefore"`
	BudgetAfter    int        `json:"budgetAfter"`
	Reason         string     `json:"reason"`
	NewEvidence    []Evidence `json:"newEvidence"`
	At             time.Time  `json:"at"`
}

// Clarification 是预算耗尽后向用户提出的本地 mock 澄清问题。
type Clarification struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Reason   string   `json:"reason"`
	Mock     bool     `json:"mock"`
}

// Session 是一次可暂停、可持久化的检索升级会话。
type Session struct {
	mu             *sessionGuard   `json:"-"`
	ID             string          `json:"id"`
	Query          string          `json:"query"`
	Status         Status          `json:"status"`
	BudgetTotal    int             `json:"budgetTotal"`
	BudgetUsed     int             `json:"budgetUsed"`
	BudgetLeft     int             `json:"budgetLeft"`
	Confidence     float64         `json:"confidence"`
	ConfidenceGate float64         `json:"confidenceGate"`
	CurrentLevel   int             `json:"currentLevel"`
	Decisions      []Decision      `json:"decisions"`
	SeenDocs       map[string]bool `json:"seenDocs"`
	Clarification  *Clarification  `json:"clarification,omitempty"`
	Error          string          `json:"error,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

// MutexLock 以写模式锁定会话，引擎执行级别期间持有。
// 方法名刻意避开 Lock/Unlock，防止 go vet 把 Session 识别为锁类型而禁止值拷贝。
func (s *Session) MutexLock() { s.ensureMu().Lock() }

// MutexUnlock 释放写锁。
func (s *Session) MutexUnlock() { s.mu.Unlock() }

// MutexRLock 以读模式锁定会话。
func (s *Session) MutexRLock() { s.ensureMu().RLock() }

// MutexRUnlock 释放读锁。
func (s *Session) MutexRUnlock() { s.mu.RUnlock() }

func (s *Session) ensureMu() *sessionGuard {
	if s.mu == nil {
		s.mu = &sessionGuard{}
	}
	return s.mu
}

// Snapshot 返回会话的副本，避免外部并发读写内部切片与映射；内部自行加读锁。
func (s *Session) Snapshot() Session {
	s.ensureMu().RLock()
	defer s.mu.RUnlock()
	return s.SnapshotLocked()
}

// snapshotLocked 在调用方已持有锁（读或写）时复制会话。
func (s *Session) SnapshotLocked() Session {
	cp := *s
	cp.mu = nil
	cp.Decisions = append([]Decision(nil), s.Decisions...)
	cp.SeenDocs = make(map[string]bool, len(s.SeenDocs))
	for k, v := range s.SeenDocs {
		cp.SeenDocs[k] = v
	}
	return cp
}
