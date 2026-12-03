// Package handover implements the cross-session handover lifecycle:
// packaging the goal/context/memory/checkpoint/permission snapshot,
// allowlist-gated restore, local-mock version re-confirmation and the
// read-only lock of the sealed source session. It uses only the Go standard
// library and persists every collection as JSON files.
package handover

import (
	"fmt"
	"time"

	"handover/internal/domain"
	"handover/internal/mockenv"
)

// evaluateDecision computes the per-item restore verdict for one packaged
// record. Grants are the receiver capabilities issued by the local mock
// permission center; callers cannot widen them through request payloads.
func evaluateDecision(kind, id, title string, policy domain.RestorePolicy, grants []string, credential bool, at time.Time) domain.RestoreDecision {
	d := domain.RestoreDecision{
		ItemKind:      kind,
		ItemID:        id,
		Title:         title,
		RequiredScope: policy.RequiredScope,
		Sensitivity:   policy.Sensitivity,
		DecidedAt:     at,
	}

	// Credential material never crosses a session boundary, even inside an
	// otherwise allowed permission snapshot.
	if credential {
		d.Allowed = false
		d.Rule = domain.RuleCredential
		d.Reason = "权限条目包含凭据材料，恢复时仅保留元数据，凭据值被隔离。"
		return d
	}

	switch policy.Mode {
	case "deny":
		d.Allowed = false
		d.Rule = domain.RuleExplicitDeny
		if policy.Reason != "" {
			d.Reason = policy.Reason
		} else {
			d.Reason = "该数据被显式标记为不可跨会话恢复（allowlist 排除）。"
		}
		return d
	case "scope":
		if mockenv.HasGrant(grants, policy.RequiredScope) {
			d.Allowed = true
			d.Rule = domain.RuleExplicitAllow
			d.Reason = fmt.Sprintf("接收方持有授权范围 %s，允许恢复。", policy.RequiredScope)
			return d
		}
		d.Allowed = false
		d.Rule = domain.RuleMissingScope
		d.Reason = fmt.Sprintf("接收方缺少授权范围 %s，该数据只能留在旧会话交接包中。", policy.RequiredScope)
		return d
	case "allow", "":
		d.Allowed = true
		if policy.Mode == "allow" {
			d.Rule = domain.RuleExplicitAllow
			d.Reason = "策略显式允许跨会话恢复。"
		} else {
			d.Rule = domain.RuleDefaultAllow
			d.Reason = "未设置限制策略，按默认允许恢复。"
		}
		return d
	default:
		d.Allowed = false
		d.Rule = domain.RuleExplicitDeny
		d.Reason = fmt.Sprintf("未知恢复策略模式 %q，按拒绝处理。", policy.Mode)
		return d
	}
}

// evaluatePermissionEntry applies snapshot-specific handling: permission
// entries are restored as non-authoritative manifest records when the
// receiver may read/restore the snapshot itself.
func evaluatePermissionEntry(entry domain.PermissionEntry, grants []string, at time.Time) domain.RestoreDecision {
	if entry.ContainsCredential {
		return evaluateDecision("permission", entry.ID, entry.Action+" "+entry.Resource, entry.Policy, grants, true, at)
	}
	policy := domain.RestorePolicy{
		Mode:          "scope",
		RequiredScope: "permission.snapshot.restore",
		Sensitivity:   entry.Policy.Sensitivity,
	}
	d := evaluateDecision("permission", entry.ID, entry.Action+" "+entry.Resource, policy, grants, false, at)
	if d.Allowed {
		d.Rule = domain.RuleSnapshotAllow
		d.Reason = "权限快照条目以只读清单（manifest）形式恢复，不会向新会话授予真实权限。"
	}
	return d
}

// decisionIndex indexes decisions by kind+id for restore materialization.
func decisionIndex(decisions []domain.RestoreDecision) map[string]domain.RestoreDecision {
	idx := make(map[string]domain.RestoreDecision, len(decisions))
	for _, d := range decisions {
		idx[d.ItemKind+":"+d.ItemID] = d
	}
	return idx
}
