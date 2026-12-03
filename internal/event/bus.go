package event

import (
	"context"
	"sync"
)

// Event 是任务执行过程中发布的事件。
type Event struct {
	Name string
	Data any
}

// Subscription 是一个事件订阅。订阅者的 ctx 派生自任务上下文，
// 任务取消时 Done 通道关闭，停止信号随之传播。
type Subscription struct {
	ctx    context.Context
	ch     chan Event
	once   sync.Once
	closed bool
	mu     sync.Mutex
}

func newSubscription(parent context.Context, buffer int) *Subscription {
	return &Subscription{
		ctx: parent,
		ch:  make(chan Event, buffer),
	}
}

// Context 返回订阅上下文，任务取消时该上下文被取消。
func (s *Subscription) Context() context.Context { return s.ctx }

// Events 返回事件接收通道。
func (s *Subscription) Events() <-chan Event { return s.ch }

func (s *Subscription) deliver(ev Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.ch <- ev:
		return true
	default:
		return false
	}
}

func (s *Subscription) close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.ch)
	})
}

// Bus 是任务内的事件总线。
type Bus struct {
	mu     sync.RWMutex
	subs   []*Subscription
	closed bool
}

func NewBus() *Bus { return &Bus{} }

// Subscribe 基于 parent（通常是任务上下文）建立订阅。
func (b *Bus) Subscribe(parent context.Context) *Subscription {
	sub := newSubscription(parent, 16)

	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs = append(b.subs, sub)
	return sub
}

// Publish 向所有活跃订阅投递事件；取消后总线关闭，事件不再投递。
func (b *Bus) Publish(ev Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for _, sub := range b.subs {
		sub.deliver(ev)
	}
}

// Close 关闭所有订阅通道，通知订阅者退出。
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, sub := range b.subs {
		sub.close()
	}
}

// SubscriptionCount 返回当前订阅数量，便于观测与测试。
func (b *Bus) SubscriptionCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}
