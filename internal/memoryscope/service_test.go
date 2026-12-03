package memoryscope

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newTestService(t *testing.T, now time.Time) (*Service, *FileStore) {
	t.Helper()
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	return NewService(store, WithClock(FixedClock{T: now})), store
}

func baseCandidate(scope Scope, ttl time.Duration) Candidate {
	return Candidate{
		ID:        "c1",
		ProjectID: "proj-a",
		Scope:     scope,
		Key:       "k",
		Value:     "v",
		TTLMillis: ttl.Milliseconds(),
		Source:    "test",
	}
}

// 写入前必须拦截非法作用域、错误候选、超期与 TTL 越界。
func TestWriteValidation(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	t.Run("invalid scope", func(t *testing.T) {
		c := baseCandidate(Scope("global"), time.Minute)
		if _, err := svc.WriteMemory(ctx, c); !errors.Is(err, ErrInvalidScope) {
			t.Fatalf("want ErrInvalidScope, got %v", err)
		}
	})

	t.Run("erroneous candidate", func(t *testing.T) {
		c := baseCandidate(ScopeTaskFact, time.Hour)
		c.Erroneous = true
		c.Issue = "内容错误"
		if _, err := svc.WriteMemory(ctx, c); !errors.Is(err, ErrErroneousCandidate) {
			t.Fatalf("want ErrErroneousCandidate, got %v", err)
		}
	})

	t.Run("already expired", func(t *testing.T) {
		c := baseCandidate(ScopeTempContext, time.Minute)
		c.ExpiresAt = now.Add(-time.Second)
		if _, err := svc.WriteMemory(ctx, c); !errors.Is(err, ErrCandidateExpired) {
			t.Fatalf("want ErrCandidateExpired, got %v", err)
		}
	})

	t.Run("ttl exceeds scope max", func(t *testing.T) {
		c := baseCandidate(ScopeTempContext, time.Hour) // 上限 30 分钟
		if _, err := svc.WriteMemory(ctx, c); !errors.Is(err, ErrTTLExceeded) {
			t.Fatalf("want ErrTTLExceeded, got %v", err)
		}
	})

	t.Run("missing field", func(t *testing.T) {
		c := baseCandidate(ScopePreference, time.Hour)
		c.Value = ""
		if _, err := svc.WriteMemory(ctx, c); !errors.Is(err, ErrMissingField) {
			t.Fatalf("want ErrMissingField, got %v", err)
		}
	})

	t.Run("valid write", func(t *testing.T) {
		c := baseCandidate(ScopeTempContext, 10*time.Minute)
		mem, err := svc.WriteMemory(ctx, c)
		if err != nil {
			t.Fatalf("WriteMemory: %v", err)
		}
		if !mem.ExpiresAt.Equal(now.Add(10 * time.Minute)) {
			t.Fatalf("unexpected expiry %s", mem.ExpiresAt)
		}
	})
}

// 三种作用域各自独立，TTL 上限按作用域分别判定。
func TestScopeIsolation(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	mk := func(id string, scope Scope, ttl time.Duration) Candidate {
		c := baseCandidate(scope, ttl)
		c.ID = id
		return c
	}
	if _, err := svc.WriteMemory(ctx, mk("m-pref", ScopePreference, 90*24*time.Hour)); err != nil {
		t.Fatalf("preference max ttl: %v", err)
	}
	if _, err := svc.WriteMemory(ctx, mk("m-fact", ScopeTaskFact, 30*24*time.Hour)); err != nil {
		t.Fatalf("task_fact max ttl: %v", err)
	}
	if _, err := svc.WriteMemory(ctx, mk("m-temp", ScopeTempContext, 30*time.Minute)); err != nil {
		t.Fatalf("temp_context max ttl: %v", err)
	}

	got, err := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a", Scopes: []Scope{ScopeTempContext}})
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	if len(got) != 1 || got[0].ID != "m-temp" {
		t.Fatalf("scope filter returned %+v", got)
	}
}

// 过期记忆不得继续被召回或影响回答。
func TestExpiredMemoryExcluded(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := &mutableClock{t: now}
	svc := NewService(store, WithClock(clock))
	ctx := context.Background()

	if _, err := svc.WriteMemory(ctx, baseCandidate(ScopeTempContext, 10*time.Minute)); err != nil {
		t.Fatalf("WriteMemory: %v", err)
	}

	got, err := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a"})
	if err != nil || len(got) != 1 {
		t.Fatalf("before expiry recall = %v, %v", got, err)
	}

	clock.t = now.Add(11 * time.Minute)
	got, err = svc.Recall(ctx, RecallQuery{CallerProject: "proj-a"})
	if err != nil {
		t.Fatalf("Recall after expiry: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expired memory must be excluded, got %+v", got)
	}

	answer, err := svc.BuildAnswer(ctx, RecallQuery{CallerProject: "proj-a"}, "测试问题")
	if err != nil {
		t.Fatalf("BuildAnswer: %v", err)
	}
	if len(answer.UsedMemoryIDs) != 0 {
		t.Fatalf("expired memory must not influence answer, got %v", answer.UsedMemoryIDs)
	}
	records, _ := svc.UsageHistory(ctx)
	if len(records) != 0 {
		t.Fatalf("expired memory must not produce usage records, got %d", len(records))
	}

	snapshot, err := svc.ReadPanel(ctx)
	if err != nil {
		t.Fatalf("ReadPanel: %v", err)
	}
	if snapshot.Counts.Expired != 1 || snapshot.Counts.Active != 0 {
		t.Fatalf("panel counts = %+v", snapshot.Counts)
	}
}

type mutableClock struct{ t time.Time }

func (c *mutableClock) Now() time.Time { return c.t }

// 跨项目召回必须先有显式授权，授权撤销后立即失效。
func TestCrossProjectGrant(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	c := baseCandidate(ScopeTaskFact, time.Hour)
	c.ID = "m-b"
	c.ProjectID = "proj-b"
	if _, err := svc.WriteMemory(ctx, c); err != nil {
		t.Fatalf("WriteMemory: %v", err)
	}

	q := RecallQuery{CallerProject: "proj-a", TargetProject: "proj-b"}
	if _, err := svc.Recall(ctx, q); !errors.Is(err, ErrGrantRequired) {
		t.Fatalf("want ErrGrantRequired, got %v", err)
	}

	grant, err := svc.GrantAccess(ctx, "proj-b", "proj-a", "跨项目排障", time.Hour)
	if err != nil {
		t.Fatalf("GrantAccess: %v", err)
	}
	got, err := svc.Recall(ctx, q)
	if err != nil || len(got) != 1 || got[0].ID != "m-b" {
		t.Fatalf("authorized recall = %v, %v", got, err)
	}

	_, err = svc.BuildAnswer(ctx, q, "跨项目问题")
	if err != nil {
		t.Fatalf("BuildAnswer: %v", err)
	}
	records, _ := svc.UsageHistory(ctx)
	if len(records) != 1 || !records[0].CrossProject || records[0].GrantID != grant.ID {
		t.Fatalf("usage record not tracked with grant: %+v", records)
	}

	if err := svc.RevokeGrant(ctx, grant.ID); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}
	if _, err := svc.Recall(ctx, q); !errors.Is(err, ErrGrantRequired) {
		t.Fatalf("grant revoke must restore ErrGrantRequired, got %v", err)
	}
}

// 撤销错误记忆后，它立即从召回与回答中消失。
func TestRevokeMemory(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	mem, err := svc.WriteMemory(ctx, baseCandidate(ScopePreference, time.Hour))
	if err != nil {
		t.Fatalf("WriteMemory: %v", err)
	}
	if err := svc.RevokeMemory(ctx, mem.ID, "入库后发现信息有误"); err != nil {
		t.Fatalf("RevokeMemory: %v", err)
	}
	got, err := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a"})
	if err != nil || len(got) != 0 {
		t.Fatalf("revoked memory must be excluded: %v, %v", got, err)
	}
	snapshot, _ := svc.ReadPanel(ctx)
	if snapshot.Counts.Revoked != 1 || snapshot.Items[0].Memory.RevokeReason == "" {
		t.Fatalf("panel should show revoked reason, counts=%+v", snapshot.Counts)
	}
}

// 从本地 mock 摄取候选时，过期/错误/非法候选全部被拒绝并给出原因。
func TestIngestFromMock(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	mock := SliceMock{Candidates: []Candidate{
		baseCandidate(ScopePreference, time.Hour),
		func() Candidate {
			c := baseCandidate(ScopeTaskFact, time.Hour)
			c.ID = "bad"
			c.Erroneous = true
			return c
		}(),
		func() Candidate {
			c := baseCandidate(ScopeTempContext, time.Minute)
			c.ID = "stale"
			c.ExpiresAt = now.Add(-time.Hour)
			return c
		}(),
	}}
	report, err := svc.IngestCandidates(ctx, mock)
	if err != nil {
		t.Fatalf("IngestCandidates: %v", err)
	}
	if len(report.Accepted) != 1 || len(report.Rejected) != 2 {
		t.Fatalf("report = %+v", report)
	}

	got, _ := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a"})
	if len(got) != 1 {
		t.Fatalf("only accepted memory should be recallable, got %d", len(got))
	}
}

// 普通（未指定目标项目）召回只返回本项目记忆，外项目记忆被静默过滤。
func TestRecallFiltersForeignProjects(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	ctx := context.Background()

	own := baseCandidate(ScopeTaskFact, time.Hour)
	own.ID = "own"
	if _, err := svc.WriteMemory(ctx, own); err != nil {
		t.Fatal(err)
	}
	foreign := baseCandidate(ScopeTaskFact, time.Hour)
	foreign.ID = "foreign"
	foreign.ProjectID = "proj-other"
	if _, err := svc.WriteMemory(ctx, foreign); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a"})
	if err != nil {
		t.Fatalf("plain recall must not require grant: %v", err)
	}
	if len(got) != 1 || got[0].ID != "own" {
		t.Fatalf("foreign project memory must be filtered, got %+v", got)
	}
}

// 授权过期后同样不能再用于跨项目召回。
func TestExpiredGrant(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	store, _ := NewFileStore(t.TempDir())
	clock := &mutableClock{t: now}
	svc := NewService(store, WithClock(clock))
	ctx := context.Background()

	c := baseCandidate(ScopeTaskFact, 24*time.Hour)
	c.ProjectID = "proj-b"
	c.ID = "mb"
	if _, err := svc.WriteMemory(ctx, c); err != nil {
		t.Fatal(err)
	}
	grant, err := svc.GrantAccess(ctx, "proj-b", "proj-a", "短期授权", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	clock.t = now.Add(2 * time.Hour)
	if grant.ActiveAt(clock.t) {
		t.Fatal("grant should be inactive after expiry")
	}
	if _, err := svc.Recall(ctx, RecallQuery{CallerProject: "proj-a", TargetProject: "proj-b"}); !errors.Is(err, ErrGrantRequired) {
		t.Fatalf("expired grant must block recall, got %v", err)
	}
}
