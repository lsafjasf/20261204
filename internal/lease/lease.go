// Package lease 管理副作用键（side-effect key）的执行者归属。
// 同一 key 在任一时刻只能被一个活跃代理持有；切换时通过原子
// Transfer 交接并递增栅栏令牌（fencing token），旧持有者的迟到
// 写操作可凭令牌被下游拒绝。
package lease

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrConflict 表示副作用键正被另一个活跃代理持有。
	ErrConflict = errors.New("side effect lease conflict")
	// ErrNotOwner 表示调用方不是当前租约持有者。
	ErrNotOwner = errors.New("not the lease owner")
	// ErrNotFound 表示租约不存在。
	ErrNotFound = errors.New("lease not found")
)

// Lease 是一个副作用键的归属租约。
type Lease struct {
	Key          string    `json:"key"`
	OwnerAgentID string    `json:"owner_agent_id"`
	FencingToken int64     `json:"fencing_token"`
	AcquiredAt   time.Time `json:"acquired_at"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	Reason       string    `json:"reason,omitempty"`
}

// Manager 是并发安全的内存租约表。
type Manager struct {
	mu      sync.Mutex
	leases  map[string]Lease
	nextTok int64
	now     func() time.Time
}

// NewManager 创建租约管理器。
func NewManager() *Manager {
	return &Manager{leases: map[string]Lease{}, now: time.Now}
}

// WithClock 注入时钟（测试用）。
func (m *Manager) WithClock(now func() time.Time) *Manager {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
	return m
}

func (m *Manager) clock() time.Time {
	if m.now == nil {
		return time.Now()
	}
	return m.now()
}

// active 判断租约是否仍在有效期内（无过期时间视为永不过期）。
func (l Lease) active(now time.Time) bool {
	return l.ExpiresAt.IsZero() || now.Before(l.ExpiresAt)
}

// Claim 为副作用键申请租约。已有活跃租约属于其他代理时返回 ErrConflict；
// 属于同一代理时幂等续期。
func (m *Manager) Claim(key, owner, reason string, ttl time.Duration) (Lease, error) {
	if key == "" || owner == "" {
		return Lease{}, errors.New("key 与 owner 不能为空")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock()
	if existing, ok := m.leases[key]; ok && existing.active(now) {
		if existing.OwnerAgentID != owner {
			return existing, &ConflictError{Key: key, Owner: existing.OwnerAgentID}
		}
		existing.ExpiresAt = expiry(now, ttl)
		existing.Reason = reason
		m.leases[key] = existing
		return existing, nil
	}
	m.nextTok++
	l := Lease{
		Key:          key,
		OwnerAgentID: owner,
		FencingToken: m.nextTok,
		AcquiredAt:   now,
		ExpiresAt:    expiry(now, ttl),
		Reason:       reason,
	}
	m.leases[key] = l
	return l, nil
}

// Transfer 将副作用键从 from 代理原子交接给 to 代理。
// 若当前活跃租约属于既非 from 也非空的第三方，返回 ConflictError；
// 交接成功后栅栏令牌单调递增。
func (m *Manager) Transfer(key, from, to, reason string, ttl time.Duration) (Lease, error) {
	if key == "" || from == "" || to == "" {
		return Lease{}, errors.New("key/from/to 不能为空")
	}
	if from == to {
		return Lease{}, errors.New("交接双方不能是同一代理")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock()
	if existing, ok := m.leases[key]; ok && existing.active(now) {
		if existing.OwnerAgentID != from {
			return existing, &ConflictError{Key: key, Owner: existing.OwnerAgentID}
		}
	}
	m.nextTok++
	l := Lease{
		Key:          key,
		OwnerAgentID: to,
		FencingToken: m.nextTok,
		AcquiredAt:   now,
		ExpiresAt:    expiry(now, ttl),
		Reason:       reason,
	}
	m.leases[key] = l
	return l, nil
}

// Release 释放租约；仅当前持有者可释放。
func (m *Manager) Release(key, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[key]
	if !ok {
		return ErrNotFound
	}
	if l.OwnerAgentID != owner {
		return ErrNotOwner
	}
	delete(m.leases, key)
	return nil
}

// Get 返回键的当前租约（不检查过期，调用方可用 Active 判断）。
func (m *Manager) Get(key string) (Lease, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[key]
	return l, ok
}

// Active 返回键的活跃租约；过期租约视为不存在。
func (m *Manager) Active(key string) (Lease, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[key]
	if !ok || !l.active(m.clock()) {
		return Lease{}, false
	}
	return l, true
}

// List 返回全部租约快照（含已过期），按 key 排序由调用方展示。
func (m *Manager) List() []Lease {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Lease, 0, len(m.leases))
	for _, l := range m.leases {
		out = append(out, l)
	}
	return out
}

// ReapExpired 清除过期租约，返回被清除的键数量。
func (m *Manager) ReapExpired() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock()
	n := 0
	for k, l := range m.leases {
		if !l.active(now) {
			delete(m.leases, k)
			n++
		}
	}
	return n
}

func expiry(now time.Time, ttl time.Duration) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return now.Add(ttl)
}

// ConflictError 描述副作用键的归属冲突。
type ConflictError struct {
	Key   string
	Owner string
}

func (e *ConflictError) Error() string {
	return ErrConflict.Error() + ": key=" + e.Key + " owner=" + e.Owner
}

// Is 让 errors.Is(err, ErrConflict) 成立。
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }
