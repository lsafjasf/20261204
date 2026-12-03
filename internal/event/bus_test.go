package event

import (
	"context"
	"testing"
	"time"
)

func TestPublishDeliversToSubscriptions(t *testing.T) {
	bus := NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sub := bus.Subscribe(ctx)
	bus.Publish(Event{Name: "hello"})

	select {
	case ev := <-sub.Events():
		if ev.Name != "hello" {
			t.Fatalf("收到错误事件: %s", ev.Name)
		}
	case <-time.After(time.Second):
		t.Fatal("未收到事件")
	}
}

func TestCloseStopsDeliveryAndClosesChannel(t *testing.T) {
	bus := NewBus()
	sub := bus.Subscribe(context.Background())

	bus.Close()
	bus.Close() // 重复关闭必须幂等

	if _, ok := <-sub.Events(); ok {
		t.Fatal("订阅通道应在总线关闭后关闭")
	}

	// 关闭后发布不应 panic，也不应投递。
	bus.Publish(Event{Name: "ignored"})
}

func TestSubscriptionContextCanceled(t *testing.T) {
	bus := NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	sub := bus.Subscribe(ctx)

	cancel()
	if sub.Context().Err() == nil {
		t.Fatal("订阅上下文应随父上下文取消")
	}
}
