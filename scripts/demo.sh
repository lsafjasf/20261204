#!/usr/bin/env bash
# Reproducible end-to-end demo of the knowledge citation license audit.
# Rebuilds the binary, wipes the generated workspace, then runs the full
# pipeline at the fixed reference instant so the JSON artifacts in data/
# always reflect the designed scenario (2026-12-04).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

ROOT="${ROOT:-data}"
AT="${AUDIT_AT:-2026-12-04T02:00:00Z}"
BIN="${BIN:-bin/license-audit}"

echo "==> build"
go build -o "$BIN" ./cmd/license-audit

echo "==> reset workspace: $ROOT"
rm -rf "$ROOT"

echo "==> seed (registry + local mock fixture)"
"$BIN" seed --root "$ROOT"

echo "==> audit at $AT (license pages via mock HTTP, conflict detection)"
"$BIN" audit --root "$ROOT" --at "$AT"

echo "==> resolve all open conflicts (apply eligible replacements / mark unusable)"
"$BIN" resolve --all --root "$ROOT"

echo "==> export JSON + CSV (export ledger with history snapshots)"
"$BIN" export --root "$ROOT" --format json --at "$AT"
"$BIN" export --root "$ROOT" --format csv --at "$AT"

echo
echo "Demo complete. Key artifacts:"
echo "  $ROOT/registry/knowledge.json   来源许可与引用任务"
echo "  $ROOT/mock/license_mock.json    本地 mock 许可证页与替换建议夹具"
echo "  $ROOT/audit/conflicts.json      冲突台账（状态/处理状态/历史快照）"
echo "  $ROOT/audit/exports.json        导出台账（状态/处理状态/历史快照）"
echo "  $ROOT/exports/                  JSON/CSV 审计导出文件"
echo
echo "Start the web console with: make serve"
