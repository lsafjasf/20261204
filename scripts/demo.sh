#!/usr/bin/env bash
# kbtestgen 端到端演示：
# 构建/测试 -> 首批全量生成 -> 服务与审核页核对 -> 人工批准入回归集 ->
# 隔离拦截 -> 新增资料导入 -> 只补相关测试 -> 重复再生成隔离 -> JSON 留存核对。
set -euo pipefail
cd "$(dirname "$0")/.."

GO="${GO:-go}"
ADDR="127.0.0.1:18091"
BASE="http://${ADDR}"
DATA="data"
BIN="bin/kbtestgen"
SERVER_LOG="/tmp/kbtestgen-demo-server.log"

log() { printf '\n\033[1;36m== %s ==\033[0m\n' "$*"; }

log "构建（$($GO version)）并运行测试"
mkdir -p bin
"$GO" build -o "$BIN" .
"$GO" test -count=1 ./...

log "重置演示数据目录 $DATA（JSON 留存全部重新生成）"
rm -rf "$DATA"

log "1) 全量生成首批基线批次（本地 mock：16 条种子）"
B1_JSON="$("$BIN" generate --data "$DATA" --name "2026-12 首批基线批次" --json)"
B1_ID="$(printf '%s' "$B1_JSON" | jq -r '.id')"
printf 'B1_ID=%s\n' "$B1_ID"
printf '%s\n' "$B1_JSON" | jq '{id, name, counts}'

log "2) 启动 Go 标准库 HTTP 服务 $ADDR"
"$BIN" serve --addr "$ADDR" --data "$DATA" --mock mock >"$SERVER_LOG" 2>&1 &
SRV_PID=$!
cleanup() { kill "$SRV_PID" 2>/dev/null || true; }
trap cleanup EXIT
for _ in $(seq 1 60); do
  if curl -sf "$BASE/api/health" >/dev/null 2>&1; then break; fi
  sleep 0.1
done
curl -s "$BASE/api/health" | jq '{status, go_version, stdlib_only}'

log "3) 核对按批次审核页与批次 API"
curl -s "$BASE/batches/$B1_ID" -o /tmp/kbtestgen-b1.html
grep -q "批次审核" /tmp/kbtestgen-b1.html && echo "审核页 GET /batches/$B1_ID 渲染 OK"
grep -q "期望证据" /tmp/kbtestgen-b1.html && echo "审核页包含期望证据与来源区块 OK"
curl -s "$BASE/api/batches/$B1_ID" | jq -e '.counts.total == 16 and .counts.quarantined == 2' >/dev/null \
  && echo "批次 API 计数 OK（16 条，隔离 2）"

log "4) 人工审核：批准全部 8 条待审应答题 + 2 条权限拒答题"
mapfile -t ANS_IDS < <(curl -s "$BASE/api/batches/$B1_ID" \
  | jq -r '.samples[] | select(.kind=="answerable" and .status=="pending") | .id')
for sid in "${ANS_IDS[@]}"; do
  curl -s -X POST "$BASE/api/batches/$B1_ID/review" -H 'Content-Type: application/json' \
    -d "{\"sample_id\":\"$sid\",\"decision\":\"approve\",\"reviewer\":\"demo-人工审核\"}" \
    | jq -r '"  批准 \(.id) -> \(.status)"'
done
for sid in S-011 S-012; do
  curl -s -X POST "$BASE/api/batches/$B1_ID/review" -H 'Content-Type: application/json' \
    -d "{\"sample_id\":\"$sid\",\"decision\":\"approve\",\"reviewer\":\"demo-人工审核\",\"note\":\"权限拒答证据充分\"}" \
    | jq -r '"  批准 \(.id) (\(.refuse_reason // .kind)) -> \(.status)"'
done
echo "当前回归集样本数: $(curl -s "$BASE/api/regression" | jq '.samples | length')"

log "5) 隔离样本尝试审核必须被拒绝（HTTP 409）"
QID="$(curl -s "$BASE/api/batches/$B1_ID" | jq -r '.samples[] | select(.status=="quarantined") | .id' | head -1)"
curl -s -o /tmp/kbtestgen-qresp.json -w "  审核隔离样本 $QID -> HTTP %{http_code}\n" \
  -X POST "$BASE/api/batches/$B1_ID/review" -H 'Content-Type: application/json' \
  -d "{\"sample_id\":\"$QID\",\"decision\":\"approve\"}"
jq -r '"  服务返回: \(.error)"' /tmp/kbtestgen-qresp.json

log "6) 新增资料导入：mock/incoming/onboarding-v2.json（DOC-ONB-002 @2.0.0 internal + 2 条关联种子）"
"$BIN" import-material mock/incoming/onboarding-v2.json --data "$DATA"

log "7) 新增资料后只补相关测试：generate --material DOC-ONB-002"
B2_JSON="$("$BIN" generate --data "$DATA" --material DOC-ONB-002 --name "新增接入指南2.0 相关测试" --json)"
B2_ID="$(printf '%s' "$B2_JSON" | jq -r '.id')"
printf '%s\n' "$B2_JSON" | jq '{id, counts, samples: [.samples[] | {id, kind, question}]}'

log "8) 人工批准增量批次全部待审样本"
curl -s -X POST "$BASE/api/batches/$B2_ID/approve-all" -H 'Content-Type: application/json' \
  -d '{"reviewer":"demo-人工审核"}' \
  | jq '{approved, batch_id: .batch.id}'

log "9) 同一资料再次生成：重复样本必须隔离"
B3_JSON="$("$BIN" generate --data "$DATA" --material DOC-ONB-002 --name "增量重复回归检查" --json)"
printf '%s\n' "$B3_JSON" | jq '{id, counts}'
printf '%s\n' "$B3_JSON" | jq -r '.samples[] | "  \(.id) [\(.status)] \(.quarantine.reasons | join(","))  \(.question)"'

log "10) JSON/JSONL 留存文件核对"
find "$DATA" -type f | sort
echo "--- regression/regression.json 摘要（期望证据与来源随样本留存）---"
jq '{updated_at, count: (.samples | length), seeds: [.samples[].source.seed_id], evidence_types: [.samples[].evidence.type]}' \
  "$DATA/regression/regression.json"
echo "--- quarantine/quarantine.jsonl 条数: $(wc -l < "$DATA/quarantine/quarantine.jsonl") ---"
echo "--- history/events.jsonl 条数: $(wc -l < "$DATA/history/events.jsonl") ---"

log "演示流程全部完成"
echo "审核页与服务可重新启动浏览："
echo "  make serve   # 或: $BIN serve --addr $ADDR --data $DATA --mock mock"
echo "  首批审核页:  $BASE/batches/$B1_ID"
echo "  增量审核页:  $BASE/batches/$B2_ID"
echo "  隔离区:      $BASE/quarantine"
echo "  回归集:      $BASE/regression"
echo "  留存目录:    $DATA/"
