package lease_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/internal/lease"
)

func TestClaimSameKeyOnlyOneOwner(t *testing.T) {
	m := lease.NewManager()
	l1, err := m.Claim("billing:inv:1", "agent-a", "test", time.Hour)
	if err != nil {
		t.Fatalf("首次 Claim 失败: %v", err)
	}
	if l1.FencingToken != 1 || l1.OwnerAgentID != "agent-a" {
		t.Fatalf("租约内容异常: %+v", l1)
	}
	_, err = m.Claim("billing:inv:1", "agent-b", "test", time.Hour)
	if !errors.Is(err, lease.ErrConflict) {
		t.Fatalf("期望 ErrConflict，实际 %v", err)
	}
	// 同一持有者重复 Claim 幂等。
	if _, err := m.Claim("billing:inv:1", "agent-a", "renew", time.Hour); err != nil {
		t.Fatalf("同持有者续期应成功: %v", err)
	}
}

func TestConcurrentClaimsExactlyOneWinner(t *testing.T) {
	m := lease.NewManager()
	const n = 64
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	wins := 0
	conflicts := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			owner := "agent-" + string(rune('a'+i%26)) + "-" + itoa(i)
			_, err := m.Claim("side:key:shared", owner, "concurrent", time.Hour)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				wins++
			} else if errors.Is(err, lease.ErrConflict) {
				conflicts++
			} else {
				t.Errorf("意外错误: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if wins != 1 {
		t.Fatalf("并发 Claim 应有且仅有 1 个赢家，实际 wins=%d conflicts=%d", wins, conflicts)
	}
}

func TestTransferRotatesFencingAndEnforcesOwner(t *testing.T) {
	m := lease.NewManager()
	if _, err := m.Claim("k1", "agent-a", "init", time.Hour); err != nil {
		t.Fatal(err)
	}
	l, err := m.Transfer("k1", "agent-a", "agent-b", "switch", time.Hour)
	if err != nil {
		t.Fatalf("交接失败: %v", err)
	}
	if l.OwnerAgentID != "agent-b" || l.FencingToken != 2 {
		t.Fatalf("交接后归属/令牌异常: %+v", l)
	}
	// 旧代理不能再把租约交出去（当前 owner 是 b）。
	if _, err := m.Transfer("k1", "agent-a", "agent-c", "bad", time.Hour); !errors.Is(err, lease.ErrConflict) {
		t.Fatalf("第三方/旧主交接应冲突，实际 %v", err)
	}
	if err := m.Release("k1", "agent-a"); !errors.Is(err, lease.ErrNotOwner) {
		t.Fatalf("非持有者释放应返回 ErrNotOwner，实际 %v", err)
	}
	if err := m.Release("k1", "agent-b"); err != nil {
		t.Fatalf("持有者释放失败: %v", err)
	}
	if _, ok := m.Active("k1"); ok {
		t.Fatal("释放后不应再有活跃租约")
	}
}

func TestExpiredLeaseCanBeReclaimed(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	m := lease.NewManager().WithClock(func() time.Time { return now })
	if _, err := m.Claim("k2", "agent-a", "ttl", time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok := m.Active("k2"); ok {
		t.Fatal("过期租约不应处于活跃状态")
	}
	l, err := m.Claim("k2", "agent-b", "new", time.Hour)
	if err != nil {
		t.Fatalf("过期后新代理应可 Claim: %v", err)
	}
	if l.OwnerAgentID != "agent-b" {
		t.Fatalf("新归属应为 b，实际 %s", l.OwnerAgentID)
	}
	if n := m.ReapExpired(); n != 0 {
		t.Fatalf("未过期租约不应被清理，清理数=%d", n)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}
