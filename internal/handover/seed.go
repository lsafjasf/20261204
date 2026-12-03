package handover

import (
	"time"

	"handover/internal/domain"
)

// SeedDemoIfEmpty populates the deterministic local-mock scenario used by the
// console and the end-to-end smoke script: one source session whose sealed
// package is awaiting receiver re-confirmation, with a mix of allowed and
// quarantined records and model/tool version drift.
func (s *Service) SeedDemoIfEmpty() error {
	s.store.RLock()
	empty := len(s.sessions) == 0
	s.store.RUnlock()
	if !empty {
		return nil
	}

	sourceActor := domain.Principal{Role: domain.RoleSource, ID: "sess-demo-source"}
	operatorActor := domain.Principal{Role: domain.RoleOperator, ID: "ops-demo"}

	session, err := s.CreateSession(sourceActor, "UID 4-0060 · 跨会话交接包演示会话")
	if err != nil {
		return err
	}
	originalID := session.ID
	// Re-point the stored session to the stable demo id.
	s.store.Lock()
	for i := range s.sessions {
		if s.sessions[i].ID == originalID {
			s.sessions[i].ID = "sess-demo-0001"
			break
		}
	}
	if err := s.persistLocked(); err != nil {
		s.store.Unlock()
		return err
	}
	s.store.Unlock()
	sessionID := "sess-demo-0001"

	goals := []domain.Goal{
		{
			ID: "goal-demo-1", Title: "实现跨会话交接包服务", Status: "in_progress", Priority: "high",
			Description: "打包目标、上下文、记忆、检查点、权限快照五要素；新会话仅恢复允许数据。",
			KeyResults:  []string{"go.mod 声明 go 1.24 且仅用标准库", "go test ./... 全部通过", "交接页可 curl 与浏览器操作"},
			Policy:      domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"},
		},
		{
			ID: "goal-demo-2", Title: "版本差异提示接入本地 mock", Status: "completed", Priority: "high",
			Description: "模型与工具版本坐标来自 internal/mockenv，差异驱动接收方重新确认。",
			KeyResults:  []string{"mock 覆盖 changed/added/removed/unchanged", "未确认差异时 restore 返回 409"},
			Policy:      domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"},
		},
		{
			ID: "goal-demo-3", Title: "交接页落入保留诊断的数据结果", Status: "in_progress", Priority: "medium",
			Description: "交接页视图模型与诊断写入 artifacts/handover-page.json，并导出静态 HTML 快照。",
			KeyResults:  []string{"artifacts/handover-page.json 含诊断与逐条目裁决", "artifacts/handover-page.html 可直接打开"},
			Policy:      domain.RestorePolicy{Mode: "allow", Sensitivity: "public"},
		},
	}
	for _, g := range goals {
		if _, err := s.AddGoal(sourceActor, sessionID, g); err != nil {
			return err
		}
	}

	contexts := []domain.ContextItem{
		{ID: "ctx-demo-repo", Key: "workspace", Summary: "工作区 /home/hj/userfeedback/uid4-0060，基线 fa97e11，分支 detached。", Source: "artifacts/workspace.json",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "context.restore", Sensitivity: "internal"}},
		{ID: "ctx-demo-harness", Key: "harness", Summary: "Codex CLI 0.167.2，FEEDBACK_JOB_UID=4-0060，执行侧 B，Ubuntu 26.04。", Source: "环境变量",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "context.restore", Sensitivity: "internal"}},
		{ID: "ctx-demo-runbook", Key: "runbook", Summary: "运行：go run ./cmd/handover -data ./data -artifacts ./artifacts -addr :18090；验证：go test ./... 与 scripts/smoke.sh。", Source: "README.md",
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "public"}},
		{ID: "ctx-demo-debug", Key: "diagnostics", Summary: "诊断信息保留在 artifacts/result.json、artifacts/trace.jsonl 与 data/audit.json。", Source: "harness",
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"}},
		{ID: "ctx-demo-private", Key: "private-workspace-note", Summary: "用户私人备注：本地另有若干离线工具目录与个人脚本路径，不进入新会话。", Source: "user-note",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "context.private.restore", Sensitivity: "private", Reason: "私人上下文需要单独授权，接收方 mock 未持有该范围。"}},
	}
	for _, c := range contexts {
		if _, err := s.AddContext(sourceActor, sessionID, c); err != nil {
			return err
		}
	}

	mems := []domain.Memory{
		{ID: "mem-demo-language", Scope: domain.MemoryPreference, Key: "language", Value: "用户偏好中文回复，代码标识符用英文。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "memory.preference.read", Sensitivity: "public"}},
		{ID: "mem-demo-layout", Scope: domain.MemoryTaskFact, Key: "module-layout", Value: "Go 1.24 标准库；cmd/handover 入口；internal/domain|store|mockenv|handover|web 分层。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "memory.task_fact.read", Sensitivity: "internal"}},
		{ID: "mem-demo-verify", Scope: domain.MemoryTaskFact, Key: "verification", Value: "交付前必须跑 /home/hj/go124/go/bin/go test ./... 与 scripts/smoke.sh。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "memory.task_fact.read", Sensitivity: "internal"}},
		{ID: "mem-demo-commit", Scope: domain.MemoryPreference, Key: "commit-policy", Value: "代码提交与推送由反馈平台收尾完成（Feedback result for UID 4-0060），agent 不自行 commit。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "memory.preference.read", Sensitivity: "internal"}},
		{ID: "mem-demo-token-ref", Scope: domain.MemoryTaskFact, Key: "deploy-token-ref", Value: "mock 部署令牌仅以引用形式存在：env:MOCK_DEPLOY_TOKEN（真值不在交接包内）。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "memory.secret.read", Sensitivity: "secret", Reason: "密钥类记忆需要 memory.secret.read，接收方默认未授权。"}},
		{ID: "mem-demo-private-cache", Scope: domain.MemoryTempContext, Key: "private-clipboard-cache", Value: "用户私人剪贴板/临时缓存片段，显式排除跨会话恢复。",
			Policy: domain.RestorePolicy{Mode: "deny", Sensitivity: "secret", Reason: "临时私人缓存被显式标记为不可恢复。"}},
	}
	for _, m := range mems {
		if _, err := s.AddMemory(sourceActor, sessionID, m); err != nil {
			return err
		}
	}

	cps := []domain.Checkpoint{
		{ID: "cp-demo-1", Seq: 1, Title: "基线与先例探查完成", Summary: "阅读 README/artifacts 与同类分支 4-0046（接管）、4-0059（升级编排）的结构与约定。", Artifacts: []string{"artifacts/workspace.json"},
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "checkpoint.restore", Sensitivity: "internal"}},
		{ID: "cp-demo-2", Seq: 2, Title: "领域模型与 JSON 存储骨架", Summary: "go.mod 声明 go 1.24；FileStore 原子写；domain 定义会话/五要素/包/确认/恢复/审计。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "checkpoint.restore", Sensitivity: "internal"}},
		{ID: "cp-demo-3", Seq: 3, Title: "打包、授权闸门与版本再确认", Summary: "Policy 引擎按接收方 mock 授权逐条目裁决；mockenv 产出模型/工具差异；confirm/restore 状态机与漂移检测。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "checkpoint.restore", Sensitivity: "internal"}},
		{ID: "cp-demo-4", Seq: 4, Title: "交接页与诊断结果导出", Summary: "服务端渲染交接页 + 原生 JS 操作；导出 artifacts/handover-page.json 与 handover-page.html。",
			Policy: domain.RestorePolicy{Mode: "scope", RequiredScope: "checkpoint.restore", Sensitivity: "public"}},
	}
	for _, cp := range cps {
		if _, err := s.AddCheckpoint(sourceActor, sessionID, cp); err != nil {
			return err
		}
	}

	expiry := s.now().Add(24 * time.Hour)
	perms := []domain.PermissionEntry{
		{ID: "perm-demo-1", Principal: "session:sess-demo-0001", Action: "fs.read", Resource: "/home/hj/userfeedback/uid4-0060/**", Scope: "fs.read.workspace", Effect: "allow", ExpiresAt: &expiry,
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"}},
		{ID: "perm-demo-2", Principal: "session:sess-demo-0001", Action: "fs.write", Resource: "/home/hj/userfeedback/uid4-0060/**", Scope: "fs.write.workspace", Effect: "allow", ExpiresAt: &expiry,
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"}},
		{ID: "perm-demo-3", Principal: "session:sess-demo-0001", Action: "net.local", Resource: "127.0.0.1:*", Scope: "net.local", Effect: "allow", ExpiresAt: &expiry,
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"}},
		{ID: "perm-demo-4", Principal: "session:sess-demo-0001", Action: "memory.read", Resource: "memory://task/*", Scope: "memory.task_fact.read", Effect: "allow", ExpiresAt: &expiry,
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "internal"}},
		{ID: "perm-demo-5", Principal: "session:sess-demo-0001", Action: "secret.read", Resource: "secret://mock/deploy-token", Scope: "memory.secret.read", Effect: "allow", ContainsCredential: true, CredentialRef: "mock-secret-value-DO-NOT-USE", ExpiresAt: &expiry,
			Policy: domain.RestorePolicy{Mode: "allow", Sensitivity: "secret"}},
	}
	for _, p := range perms {
		if _, err := s.AddPermission(sourceActor, sessionID, p); err != nil {
			return err
		}
	}

	pkg, err := s.CreatePackage(sourceActor, sessionID, CreatePackageRequest{
		Title: "4-0060 跨会话交接包（目标·上下文·记忆·检查点·权限快照）",
		Note:  "演示包：旧会话已封存只读；接收方需核对本地 mock 版本差异并显式重新确认。",
	})
	if err != nil {
		return err
	}
	if _, _, err := s.SealPackage(operatorActor, pkg.ID); err != nil {
		return err
	}
	return nil
}
