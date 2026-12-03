#!/usr/bin/env bash
# 端到端演示：摄入 -> 人工确认 -> 引用更新（只重开受影响主张）-> 回放 -> 渲染
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WS="$(mktemp -d /tmp/factcheck-demo.XXXXXX)"
echo "工作区: $WS"

go -C "$ROOT" build -o "$WS/factcheck" ./cmd/factcheck

"$WS/factcheck" ingest \
  -workspace "$WS" \
  -answer "$ROOT/testdata/example/answer.md" \
  -citations "$ROOT/testdata/example/citations.v1.json" \
  -rules "$ROOT/testdata/example/rules.json"

echo
echo "== 人工确认 C2 为“反驳”（之后模型重跑不能覆盖） =="
"$WS/factcheck" confirm -workspace "$WS" -claim C2 -verdict refuted

echo
echo "== 引用更新到 v2：只重开指纹变化的主张，C2 锁定并标 stale =="
"$WS/factcheck" update-citations \
  -workspace "$WS" \
  -citations "$ROOT/testdata/example/citations.v2.json"

echo
"$WS/factcheck" rejudge -workspace "$WS"
"$WS/factcheck" replay -workspace "$WS"
"$WS/factcheck" render -workspace "$WS" -o "$WS/review.html"

echo
echo "完成。打开核查页: file://$WS/review.html"
