#!/usr/bin/env bash
# 端到端演示：构建 -> r1 全量初始化 -> 指纹核对 -> r2 增量重算 -> 再次核对 -> 启动服务。
# 用法: bash scripts/demo.sh            # 使用仓库 ./data 并在 PORT(默认 18080) 启动服务
#       PORT=9090 DATA_DIR=data-demo bash scripts/demo.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if [ -z "${GO:-}" ]; then
  if [ -x /home/hj/go124/go/bin/go ]; then
    GO=/home/hj/go124/go/bin/go
  else
    GO=go
  fi
fi
export GOTOOLCHAIN=local

PORT="${PORT:-18080}"
DATA="${DATA_DIR:-data}"
BIN="/tmp/fieldnormalizer-demo"

echo "==> Go 工具链: $("$GO" version)"
"$GO" build -o "$BIN" .

echo "==> [1/5] 全量初始化（规范 v1 = 2026.12.04-r1），数据目录 $DATA"
"$BIN" init --data-dir "$DATA" --force >/tmp/fn-demo-init.json

echo "==> [2/5] 按产出规范快照核对全部文档指纹"
"$BIN" verify --data-dir "$DATA"

echo "==> [3/5] 切换规范 v2（rw 拆档 + 新增审计候选），只重算受影响文档"
"$BIN" recompute --spec v2 --data-dir "$DATA" >/tmp/fn-demo-rc.json
python3 - <<'PY'
import json
r = json.load(open('/tmp/fn-demo-rc.json'))
print('    recomputed:', r['recomputed'])
print('    skipped   :', r['skipped'])
assert r['recomputed'] == ['DOC-002', 'DOC-005'], r['recomputed']
assert r['skipped'] == ['DOC-001', 'DOC-003', 'DOC-004'], r['skipped']
PY

echo "==> [4/5] 混合规范版本下再次核对（未重算文档仍按 r1 快照校验）"
"$BIN" verify --data-dir "$DATA"

echo "==> [5/5] 启动服务: http://127.0.0.1:${PORT}/  （Ctrl-C 停止）"
echo "    关键页面: /  文档总览 | /docs/DOC-002 冲突并列 | /reports/missing | /reports/conflicts | /history"
exec "$BIN" serve --addr "127.0.0.1:${PORT}" --data-dir "$DATA"
