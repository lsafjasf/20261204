#!/usr/bin/env bash
# 端到端冒烟：构建服务，验证路由、切换回执、JSON 落盘、副作用冲突 409、表单 303。
# 依赖：Go 1.24+、curl、python3（仅用于表单编码）。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PORT="${SMOKE_PORT:-18099}"
BASE="http://127.0.0.1:${PORT}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/ar-smoke-XXXXXX")"
BIN="${WORK}/agentrouter"

cleanup() {
  if [[ -n "${PID:-}" ]]; then kill "${PID}" 2>/dev/null || true; wait "${PID}" 2>/dev/null || true; fi
}
trap cleanup EXIT

cd "${ROOT}"
echo ">> 构建"
go build -o "${BIN}" ./cmd/server

echo ">> 启动服务 data=${WORK}/data"
"${BIN}" -addr "127.0.0.1:${PORT}" -data "${WORK}/data" >"${WORK}/server.log" 2>&1 &
PID=$!

for _ in $(seq 1 50); do
  curl -sf "${BASE}/healthz" >/dev/null 2>&1 && break
  sleep 0.2
done

echo ">> 健康检查 / mock 样本 / 路由"
curl -sf "${BASE}/healthz" | grep -q '"status": "ok"'
curl -sf "${BASE}/api/agents" | grep -q '"source": "local-mock"'
curl -sf -X POST "${BASE}/api/route" -H 'Content-Type: application/json' \
  -d '{"id":"smoke-route","type":"invoice_processing"}' | grep -q '"selected_agent_id": "agent-beta"'

echo ">> 发起切换（Delta -> 自动路由 Beta，含副作用键）"
cat > "${WORK}/req.json" <<'JSON'
{
  "task": {"id": "TASK-SMOKE-001", "type": "invoice_processing"},
  "from_agent_id": "agent-delta",
  "switch_reason": {"code": "health_degraded", "detail": "冒烟：健康度下降切换"},
  "handoff_context": {"task_id": "TASK-SMOKE-001", "task_type": "invoice_processing", "phase": "validate",
    "checkpoint": {"validated": 3, "total": 5}},
  "unfinished_actions": [
    {"id": "ACT-1", "title": "开具发票 SMOKE-001", "kind": "side_effect",
     "side_effect_key": "billing:invoice:SMOKE-001", "status": "in_progress", "progress": 0.6}
  ]
}
JSON
RESP="$(curl -sf -X POST "${BASE}/api/switches" -H 'Content-Type: application/json' --data @"${WORK}/req.json")"
RID="$(printf '%s' "${RESP}" | sed -n 's/.*"id": "\(SW-[^"]*\)".*/\1/p' | head -1)"
[[ -n "${RID}" ]] || { echo "未取到记录 ID"; cat "${WORK}/server.log"; exit 1; }
echo "   记录 ID=${RID}"

echo ">> 回执校验 + 记录页 + JSON 文件"
curl -sf "${BASE}/api/switches/${RID}/verify" | grep -q '"valid": true'
curl -sf "${BASE}/switches/${RID}" | grep -q '回执校验通过'
grep -q 'health_degraded' "${WORK}/data/switch_records.json"
grep -q 'billing:invoice:SMOKE-001' "${WORK}/data/switch_records.json"

echo ">> 副作用互斥：第三方持有同一键时切换必须 409"
curl -sf -o /dev/null -X POST "${BASE}/api/leases/claim" -H 'Content-Type: application/json' \
  -d '{"side_effect_key":"smoke-conflict","agent_id":"agent-gamma","ttl_seconds":3600}'
CODE="$(curl -s -o /dev/null -w '%{http_code}' -X POST "${BASE}/api/switches" \
  -H 'Content-Type: application/json' \
  -d '{"task":{"id":"C","type":"invoice_processing"},"from_agent_id":"agent-delta",
       "switch_reason":{"code":"manual"},"handoff_context":{"task_id":"C","task_type":"invoice_processing"},
       "unfinished_actions":[{"id":"A","title":"冲突","side_effect_key":"smoke-conflict","status":"pending"}]}')"
[[ "${CODE}" == "409" ]] || { echo "期望 409，实际 ${CODE}"; exit 1; }

echo ">> 表单提交 303 落到回执记录页"
python3 - "${WORK}/req.json" > "${WORK}/form.txt" <<'PY'
import json, sys, urllib.parse
req = json.load(open(sys.argv[1]))
req["task"]["id"] = "TASK-SMOKE-FORM"
req["unfinished_actions"][0]["side_effect_key"] = "billing:invoice:SMOKE-FORM"
print(urllib.parse.urlencode({"request_json": json.dumps(req, ensure_ascii=False)}))
PY
LOC="$(curl -s -o /dev/null -w '%{redirect_url}' -X POST "${BASE}/switches" \
  -H 'Content-Type: application/x-www-form-urlencoded' --data @"${WORK}/form.txt")"
echo "   跳转 -> ${LOC}"
echo "${LOC}" | grep -q "/switches/SW-"

echo "SMOKE OK"
