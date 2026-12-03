package strategy

import (
	"context"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu       sync.Mutex
	sessions map[string]Session
	saves    int
}

func newMemoryStore() *memoryStore {
	return &memoryStore{sessions: map[string]Session{}}
}

func (m *memoryStore) Save(session Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[session.ID] = session
	m.saves++
	return nil
}

func (m *memoryStore) snapshot(t *testing.T, id string) Session {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[id]
	if !ok {
		t.Fatalf("存储中找不到会话 %s", id)
	}
	return session
}

func (m *memoryStore) saveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saves
}

func newTestSession(budget int) *Session {
	return &Session{
		ID:             "test-session",
		Query:          "性能",
		Status:         StatusRunning,
		BudgetTotal:    budget,
		BudgetLeft:     budget,
		ConfidenceGate: DefaultConfidenceGate,
		Decisions:      []Decision{},
		SeenDocs:       map[string]bool{},
		CreatedAt:      time.Now(),
	}
}

func TestRunEscalatesAndCapsBudget(t *testing.T) {
	fileStore := newMemoryStore()
	engine := NewEngine(fileStore, DefaultLevels, DefaultConfidenceGate)
	session := newTestSession(4)

	if err := engine.Run(context.Background(), session); err != nil {
		t.Fatalf("Run 返回错误: %v", err)
	}
	if session.Status != StatusBudgetCap {
		t.Fatalf("期望预算上限状态，实际 %s", session.Status)
	}
	if session.Clarification == nil || !session.Clarification.Mock {
		t.Fatal("预算耗尽后必须产生本地 mock 澄清问题")
	}
	if session.BudgetLeft < 0 {
		t.Fatalf("剩余预算不能为负: %d", session.BudgetLeft)
	}
	last := session.Decisions[len(session.Decisions)-1]
	if last.Action != "blocked_budget" {
		t.Fatalf("最后一条决策应为 blocked_budget，实际 %s", last.Action)
	}
}

func TestRunStopsWhenConfidenceSatisfied(t *testing.T) {
	fileStore := newMemoryStore()
	engine := NewEngine(fileStore, DefaultLevels, DefaultConfidenceGate)
	session := newTestSession(DefaultBudget)
	session.Query = "容器 OOMKilled 内存排查"

	if err := engine.Run(context.Background(), session); err != nil {
		t.Fatalf("Run 返回错误: %v", err)
	}
	if session.Status != StatusSucceeded {
		t.Fatalf("期望成功状态，实际 %s", session.Status)
	}
	if len(session.Decisions) != 1 {
		t.Fatalf("高置信查询应在 L1 停止，实际执行了 %d 级", len(session.Decisions))
	}
	if session.BudgetUsed != DefaultLevels[0].Cost {
		t.Fatalf("只应扣除 L1 成本，实际已用 %d", session.BudgetUsed)
	}
}

func TestEveryDecisionPersisted(t *testing.T) {
	fileStore := newMemoryStore()
	engine := NewEngine(fileStore, DefaultLevels, DefaultConfidenceGate)
	session := newTestSession(4)

	if err := engine.Run(context.Background(), session); err != nil {
		t.Fatalf("Run 返回错误: %v", err)
	}
	persisted := fileStore.snapshot(t, session.ID)
	if len(persisted.Decisions) != len(session.Decisions) {
		t.Fatalf("落盘决策数 %d 与内存 %d 不一致", len(persisted.Decisions), len(session.Decisions))
	}
	if fileStore.saveCount() < len(session.Decisions) {
		t.Fatal("每一级决策都应触发一次持久化")
	}
}

func TestPauseAndResume(t *testing.T) {
	fileStore := newMemoryStore()
	engine := NewEngine(fileStore, DefaultLevels, DefaultConfidenceGate)
	engine.SetStepDelay(20 * time.Millisecond)
	session := newTestSession(DefaultBudget)

	engine.Pause(session.ID)
	done := make(chan error, 1)
	go func() { done <- engine.Run(context.Background(), session) }()

	select {
	case err := <-done:
		t.Fatalf("暂停状态下 Run 不应结束，返回: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if len(session.Decisions) != 0 {
		t.Fatalf("暂停应在第一级前生效，实际已有 %d 条决策", len(session.Decisions))
	}

	engine.Resume(session.ID)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("恢复后 Run 失败: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("恢复后 Run 未在预期时间内结束")
	}
}

func TestCancelViaContext(t *testing.T) {
	fileStore := newMemoryStore()
	engine := NewEngine(fileStore, DefaultLevels, DefaultConfidenceGate)
	engine.SetStepDelay(50 * time.Millisecond)
	session := newTestSession(DefaultBudget)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- engine.Run(ctx, session) }()
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("取消后 Run 应返回 context 错误")
		}
	case <-time.After(time.Second):
		t.Fatal("取消后 Run 未及时退出")
	}
}

func TestMockClarifierIsLocal(t *testing.T) {
	clarifier := NewClarifier()
	clarification := clarifier.Ask("性能", nil)
	if !clarification.Mock || clarification.Question == "" || len(clarification.Options) == 0 {
		t.Fatalf("mock 澄清内容不完整: %+v", clarification)
	}
}
