// Package mockenv is the local, deterministic source of model/tool version
// coordinates and receiver capability grants. The handover service never
// queries the network: every version-difference prompt is derived from this
// mock catalog.
package mockenv

import (
	"time"

	"handover/internal/domain"
)

// MockSource identifies the local mock in diagnostics and UI copy.
const MockSource = "local-mock/version-catalog-v1"

// DefaultCapturedAt is a fixed deterministic timestamp for seeded profiles so
// demo output is stable across runs. Runtime checks use time.Now separately.
var DefaultCapturedAt = time.Date(2026, 12, 3, 20, 40, 0, 0, time.UTC)

// SourceProfile is the environment recorded by the old/source session at
// handover time.
func SourceProfile() domain.EnvironmentRef {
	return domain.EnvironmentRef{
		ProfileID: "source-recorded",
		Label:     "旧会话环境（交接时记录）",
		Model: domain.VersionCoordinate{
			Name: "relay-coder-model", Kind: "model", Version: "1.8.0",
			Channel: "stable", Note: "反馈网关本地中继模型（mock 坐标）",
		},
		Tools: []domain.VersionCoordinate{
			{Name: "codex-cli", Kind: "tool", Version: "0.167.2", Note: "Codex CLI  harness"},
			{Name: "apply-patch", Kind: "tool", Version: "1.0.0"},
			{Name: "shell-exec", Kind: "tool", Version: "1.4.0"},
			{Name: "web-search", Kind: "tool", Version: "1.1.0"},
			{Name: "legacy-http-client", Kind: "tool", Version: "2.0.0", Note: "旧版 HTTP 工具，新环境已移除"},
		},
		CapturedAt: DefaultCapturedAt,
		Source:     MockSource,
	}
}

// ReceiverProfile is the environment observed by the new/receiver session.
// It deliberately differs from the source baseline so the re-confirmation
// gate is exercised by the demo.
func ReceiverProfile() domain.EnvironmentRef {
	return domain.EnvironmentRef{
		ProfileID: "receiver-current",
		Label:     "新会话环境（本地 mock 当前值）",
		Model: domain.VersionCoordinate{
			Name: "relay-coder-model", Kind: "model", Version: "1.9.2",
			Channel: "stable", Note: "模型小版本升级，行为提示需重新确认",
		},
		Tools: []domain.VersionCoordinate{
			{Name: "codex-cli", Kind: "tool", Version: "0.168.3", Note: "harness 升级到 0.168.x"},
			{Name: "apply-patch", Kind: "tool", Version: "1.0.0"},
			{Name: "shell-exec", Kind: "tool", Version: "1.4.0"},
			{Name: "web-search", Kind: "tool", Version: "1.2.0"},
			{Name: "playwright-shot", Kind: "tool", Version: "1.0.0", Note: "新环境新增的截图工具"},
		},
		CapturedAt: DefaultCapturedAt.Add(2 * time.Hour),
		Source:     MockSource,
	}
}

// ReceiverGrants are the capability scopes the new session holds according to
// the local mock permission center. Data restore is limited to items whose
// required scope is in this set.
func ReceiverGrants() []string {
	return []string{
		"goal.read", "goal.restore",
		"context.read", "context.restore",
		"memory.preference.read", "memory.task_fact.read",
		"checkpoint.read", "checkpoint.restore",
		"permission.snapshot.read", "permission.snapshot.restore",
		"audit.read",
	}
}

// HasGrant reports whether grants contain scope (exact match).
func HasGrant(grants []string, scope string) bool {
	if scope == "" {
		return true
	}
	for _, g := range grants {
		if g == scope || g == "*" {
			return true
		}
	}
	return false
}
