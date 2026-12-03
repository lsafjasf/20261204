package revoke

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// 证据链事件类型，覆盖撤销全生命周期。
const (
	EvtWorldSeeded         = "world.seeded"
	EvtRevocationRequested = "revocation.requested"
	EvtReferencesFound     = "references.discovered"
	EvtAttachmentRevoked   = "attachment.revoked"
	EvtAccessDenied        = "access.denied"
	EvtAccessAllowed       = "access.allowed"
	EvtCleanupDeferred     = "cleanup.deferred"
	EvtCleanupWaiting      = "cleanup.still_waiting"
	EvtReferenceReauth     = "reference.reauthorized"
	EvtTaskFinished        = "task.finished"
	EvtCleanupCompleted    = "cleanup.completed"
)

// ChainGenesis 是创世事件的前驱哈希（全 0）。
const ChainGenesis = "0000000000000000000000000000000000000000000000000000000000000000"

// Event 是证据链上的一个不可变节点；Hash 由除 Hash 外的字段规范化计算。
type Event struct {
	Seq      int64          `json:"seq"`
	ID       string         `json:"id"`
	At       time.Time      `json:"at"`
	Type     string         `json:"type"`
	Actor    string         `json:"actor"`
	Details  map[string]any `json:"details,omitempty"`
	PrevHash string         `json:"prev_hash"`
	Hash     string         `json:"hash"`
}

// chainHashInput 固定字段顺序，保证哈希输入跨进程稳定。
type chainHashInput struct {
	Seq      int64          `json:"seq"`
	ID       string         `json:"id"`
	At       time.Time      `json:"at"`
	Type     string         `json:"type"`
	Actor    string         `json:"actor"`
	Details  map[string]any `json:"details"`
	PrevHash string         `json:"prev_hash"`
}

// ComputeHash 计算事件内容的 sha256；map 键由 encoding/json 排序，结果确定。
func (e Event) ComputeHash() string {
	raw, err := json.Marshal(chainHashInput{
		Seq:      e.Seq,
		ID:       e.ID,
		At:       e.At,
		Type:     e.Type,
		Actor:    e.Actor,
		Details:  e.Details,
		PrevHash: e.PrevHash,
	})
	if err != nil {
		// 事件字段均为可 JSON 序列化的基础类型，理论不可达。
		panic(fmt.Sprintf("revoke: marshal chain event: %v", err))
	}
	return HashHex(raw)
}

// VerifyChain 重算整条链的哈希与前后链接，返回首个不一致错误。
func VerifyChain(events []Event) error {
	prev := ChainGenesis
	for i := range events {
		e := events[i]
		if e.Seq != int64(i+1) {
			return fmt.Errorf("chain: event %s seq=%d want %d", e.ID, e.Seq, i+1)
		}
		if e.PrevHash != prev {
			return fmt.Errorf("chain: event %s prev_hash 断链", e.ID)
		}
		want := e.ComputeHash()
		if e.Hash != want {
			return fmt.Errorf("chain: event %s 哈希不一致（证据可能被篡改）", e.ID)
		}
		prev = e.Hash
	}
	return nil
}

// ChainHead 返回链尾序号与哈希；空链返回创世哈希。
func ChainHead(events []Event) (int, string) {
	if len(events) == 0 {
		return 0, ChainGenesis
	}
	last := events[len(events)-1]
	return len(events), last.Hash
}

// ErrChainTampered 供测试与 API 判定证据链被破坏。
var ErrChainTampered = errors.New("revoke: evidence chain verification failed")
