package revoke

import (
	"sort"
	"time"
)

// 演示世界的固定标识：覆盖两个会话、两条回答、两个任务（一个运行中、一个已完成）。
const (
	DemoAttachmentID   = "ATT-0057-SPEC"
	DemoAttachmentName = "AI产品需求规格-v3.pdf"

	DemoSessionKB   = "SES-0057-KB"
	DemoSessionOps  = "SES-0057-OPS"
	DemoAnswerA1    = "ANS-0057-A1"
	DemoAnswerA2    = "ANS-0057-A2"
	DemoTaskRunning = "TASK-0057-RUN"
	DemoTaskDone    = "TASK-0057-DONE"

	DemoRefAnswer1  = "REF-0057-A1"
	DemoRefAnswer2  = "REF-0057-A2"
	DemoRefSession  = "REF-0057-SES"
	DemoRefTaskRun  = "REF-0057-TASK-RUN"
	DemoRefTaskDone = "REF-0057-TASK-DONE"

	// DemoContentSecret 是 mock 附件正文中的标记串，用于断言审计/证据 JSON 不含内容。
	DemoContentSecret = "ATTACHMENT-CONTENT-SECRET-0057"
)

// DemoContent 是演示附件的 mock 字节内容（非真实 PDF，仅模拟可读取的附件正文）。
const DemoContent = "" +
	"MOCK-BLOB: local mock attachment for attachrevoke uid4-0057\n" +
	"附件名称：AI产品需求规格-v3.pdf（模拟内容）\n" +
	"机密正文标记：" + DemoContentSecret + "\n" +
	"第 3 章 附件引用撤销：撤销须沿回答、会话、任务查找全部引用；\n" +
	"撤销后阻止新访问，保留最小审计标识；运行中任务延迟清理；恢复须重新授权并记录原因。\n"

// DemoWorld 汇总播种的全部实体与引用，供场景脚本断言。
type DemoWorld struct {
	Attachment *Attachment
	Sessions   map[string]*Session
	Answers    map[string]*Answer
	Tasks      map[string]*Task
	References []*Reference
}

// edgeKey 生成“层 + 来源 + 附件”的边索引键。
func edgeKey(layer Layer, sourceID, attachmentID string) string {
	return string(layer) + "|" + sourceID + "|" + attachmentID
}

// SeedDemoWorld 幂等播种标准演示世界并把 mock 内容写入块存储。
func (s *Service) SeedDemoWorld() (*DemoWorld, error) {
	s.mu.Lock()
	if s.demoSeeded {
		world := s.buildDemoWorldLocked()
		s.mu.Unlock()
		return world, nil
	}
	now := s.now()
	created := now.Add(-2 * time.Hour)

	att := &Attachment{
		ID: DemoAttachmentID, Name: DemoAttachmentName, Kind: "pdf",
		Size: len(DemoContent), State: AttachAvailable, CreatedAt: created,
	}
	uri, err := s.blobs.Put(att.ID, []byte(DemoContent))
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	att.BlobURI = uri
	s.attachments[att.ID] = att
	s.attachmentOrder = append(s.attachmentOrder, att.ID)

	sessions := map[string]*Session{
		DemoSessionKB: {
			ID: DemoSessionKB, Title: "智能客服知识库问答", UserID: "user-chenmo",
			AttachmentIDs: []string{DemoAttachmentID}, CreatedAt: created,
		},
		DemoSessionOps: {
			ID: DemoSessionOps, Title: "运营周报跨会话总结", UserID: "user-lin",
			CreatedAt: created.Add(30 * time.Minute),
		},
	}
	for id, ses := range sessions {
		s.sessions[id] = ses
	}

	answers := map[string]*Answer{
		DemoAnswerA1: {
			ID: DemoAnswerA1, SessionID: DemoSessionKB, Author: "ai-assistant",
			Snippet:       "根据附件《AI产品需求规格-v3.pdf》第 3 章，附件撤销需覆盖回答、会话与任务三类引用……",
			AttachmentIDs: []string{DemoAttachmentID}, CreatedAt: created.Add(5 * time.Minute),
		},
		DemoAnswerA2: {
			ID: DemoAnswerA2, SessionID: DemoSessionOps, Author: "ai-assistant",
			Snippet:       "跨会话周报中再次引用同一份需求规格，用于核对撤销流程的验收口径……",
			AttachmentIDs: []string{DemoAttachmentID}, CreatedAt: created.Add(45 * time.Minute),
		},
	}
	for id, ans := range answers {
		s.answers[id] = ans
	}

	tasks := map[string]*Task{
		DemoTaskRunning: {
			ID: DemoTaskRunning, Title: "竞品分析报告生成", AgentID: "report-agent",
			Status: TaskRunning, AttachmentIDs: []string{DemoAttachmentID},
			CreatedAt: created.Add(10 * time.Minute), UpdatedAt: now,
		},
		DemoTaskDone: {
			ID: DemoTaskDone, Title: "历史需求摘要", AgentID: "summary-agent",
			Status: TaskSucceeded, AttachmentIDs: []string{DemoAttachmentID},
			CreatedAt: created.Add(20 * time.Minute), UpdatedAt: created.Add(40 * time.Minute),
		},
	}
	for id, task := range tasks {
		s.tasks[id] = task
	}

	refs := []*Reference{
		s.newRefLocked(DemoRefAnswer1, DemoAttachmentID, LayerAnswer, DemoAnswerA1,
			DemoSessionKB, "", "AI 回答正文引用块：引用需求规格第 3 章撤销要求"),
		s.newRefLocked(DemoRefAnswer2, DemoAttachmentID, LayerAnswer, DemoAnswerA2,
			DemoSessionOps, "", "跨会话回答：周报总结引用同一附件核对验收口径"),
		s.newRefLocked(DemoRefSession, DemoAttachmentID, LayerSession, DemoSessionKB,
			DemoSessionKB, "", "会话开场由用户上传的需求规格附件"),
		s.newRefLocked(DemoRefTaskRun, DemoAttachmentID, LayerTask, DemoTaskRunning,
			"", DemoTaskRunning, "运行中任务“竞品分析报告生成”的输入附件"),
		s.newRefLocked(DemoRefTaskDone, DemoAttachmentID, LayerTask, DemoTaskDone,
			"", DemoTaskDone, "已完成任务“历史需求摘要”的输入附件"),
	}
	for _, ref := range refs {
		s.refs[ref.ID] = ref
		s.refOrder = append(s.refOrder, ref.ID)
		s.edgeIndex[edgeKey(ref.Layer, ref.SourceID, ref.AttachmentID)] = ref.ID
	}

	s.demoSeeded = true
	world := s.buildDemoWorldLocked()
	s.mu.Unlock()

	if _, err := s.appendChainEvent(EvtWorldSeeded, "system.seed", map[string]any{
		"attachment_id": DemoAttachmentID,
		"sessions":      len(sessions),
		"answers":       len(answers),
		"tasks":         len(tasks),
		"references":    len(refs),
	}); err != nil {
		return nil, err
	}
	return world, nil
}

// newRefLocked 构造一条引用边（调用方持锁）。
func (s *Service) newRefLocked(id, attID string, layer Layer, sourceID, sessionID, taskID, context string) *Reference {
	ts := s.now()
	return &Reference{
		ID: id, AttachmentID: attID, Layer: layer, SourceID: sourceID,
		SessionID: sessionID, TaskID: taskID, Context: context,
		State: RefActive, CreatedAt: ts, UpdatedAt: ts,
	}
}

func (s *Service) buildDemoWorldLocked() *DemoWorld {
	refs := make([]*Reference, 0, len(s.refOrder))
	for _, id := range s.refOrder {
		if r, ok := s.refs[id]; ok && r.AttachmentID == DemoAttachmentID {
			cp := *r
			refs = append(refs, &cp)
		}
	}
	return &DemoWorld{
		Attachment: s.attachments[DemoAttachmentID],
		Sessions:   s.sessions,
		Answers:    s.answers,
		Tasks:      s.tasks,
		References: refs,
	}
}

// FindReferences 沿回答、会话、任务三层扫描，返回某附件的全部引用（状态为最新）。
func (s *Service) FindReferences(attachmentID string) []*Reference {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findReferencesLocked(attachmentID)
}

// findReferencesLocked 是三层查找的核心：先扫回答（含所属会话），
// 再扫会话挂载，最后扫任务，确保不遗漏任何一层引用。
func (s *Service) findReferencesLocked(attachmentID string) []*Reference {
	found := make([]*Reference, 0)
	appendRef := func(layer Layer, sourceID string) {
		refID, ok := s.edgeIndex[edgeKey(layer, sourceID, attachmentID)]
		if !ok {
			return
		}
		if r, ok := s.refs[refID]; ok {
			cp := *r
			found = append(found, &cp)
		}
	}

	// 第一层：回答。遍历所有回答（跨全部会话），回答挂载了该附件即命中。
	answerIDs := sortedMapKeys(s.answers)
	for _, ansID := range answerIDs {
		ans := s.answers[ansID]
		if containsString(ans.AttachmentIDs, attachmentID) {
			appendRef(LayerAnswer, ans.ID)
		}
	}
	// 第二层：会话本身挂载的附件。
	for _, sesID := range sortedMapKeys(s.sessions) {
		ses := s.sessions[sesID]
		if containsString(ses.AttachmentIDs, attachmentID) {
			appendRef(LayerSession, ses.ID)
		}
	}
	// 第三层：任务输入/产物引用。
	for _, taskID := range sortedMapKeys(s.tasks) {
		task := s.tasks[taskID]
		if containsString(task.AttachmentIDs, attachmentID) {
			appendRef(LayerTask, task.ID)
		}
	}
	return found
}

// ReferenceView 是引用连同来源上下文的只读视图，供引用页渲染。
type ReferenceView struct {
	*Reference
	SourceTitle  string `json:"source_title"`
	SourceStatus string `json:"source_status,omitempty"`
	SessionTitle string `json:"session_title,omitempty"`
	TaskTitle    string `json:"task_title,omitempty"`
}

// ReferenceViews 返回某附件全部引用的上下文视图，按层（回答→会话→任务）排序。
func (s *Service) ReferenceViews(attachmentID string) []ReferenceView {
	s.mu.Lock()
	defer s.mu.Unlock()
	refs := s.findReferencesLocked(attachmentID)
	views := make([]ReferenceView, 0, len(refs))
	for _, r := range refs {
		v := ReferenceView{Reference: r}
		switch r.Layer {
		case LayerAnswer:
			if ans, ok := s.answers[r.SourceID]; ok {
				if ses, ok := s.sessions[ans.SessionID]; ok {
					v.SessionTitle = ses.Title
				}
			}
		case LayerSession:
			if ses, ok := s.sessions[r.SourceID]; ok {
				v.SourceTitle = ses.Title
			}
		case LayerTask:
			if task, ok := s.tasks[r.SourceID]; ok {
				v.SourceTitle = task.Title
				v.SourceStatus = string(task.Status)
				v.TaskTitle = task.Title
			}
		}
		views = append(views, v)
	}
	sort.SliceStable(views, func(i, j int) bool {
		if layerRank(views[i].Layer) != layerRank(views[j].Layer) {
			return layerRank(views[i].Layer) < layerRank(views[j].Layer)
		}
		return views[i].ID < views[j].ID
	})
	return views
}

func layerRank(l Layer) int {
	switch l {
	case LayerAnswer:
		return 0
	case LayerSession:
		return 1
	case LayerTask:
		return 2
	default:
		return 9
	}
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Task 返回任务拷贝（Web 层与场景使用）。
func (s *Service) Task(id string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *t
	return &cp, nil
}
