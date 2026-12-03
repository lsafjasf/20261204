#!/usr/bin/env bash
# End-to-end smoke for the cross-session handover service.
# Starts the server with isolated temp data/artifact dirs and exercises the
# full lifecycle: create session -> add five data kinds -> package -> seal
# (source becomes read-only) -> version gate -> receiver re-confirm ->
# allowlist-gated restore -> diagnostic artifact export.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if [ -x /home/hj/go124/go/bin/go ]; then
  GO=/home/hj/go124/go/bin/go
else
  GO=go
fi
export GOTOOLCHAIN=local

TMP="$(mktemp -d)"
DATA="$TMP/data"
ART="$TMP/artifacts"
LOG="$TMP/server.log"
BIN="$TMP/handover"
cleanup() {
  if [ -n "${SERVER_PID:-}" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')"
BASE="http://127.0.0.1:${PORT}"

echo "== build =="
"$GO" build -o "$BIN" ./cmd/handover

echo "== start server on $BASE (data=$DATA artifacts=$ART) =="
"$BIN" -data "$DATA" -artifacts "$ART" -addr "127.0.0.1:${PORT}" -uid 4-0060 >"$LOG" 2>&1 &
SERVER_PID=$!

for i in $(seq 1 60); do
  if curl -fsS "$BASE/healthz" >/dev/null 2>&1; then break; fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "server exited early; log:" >&2; cat "$LOG" >&2; exit 1
  fi
  sleep 0.5
done
curl -fsS "$BASE/healthz" >/dev/null || { echo "healthz failed"; tail -50 "$LOG"; exit 1; }

pyget() { python3 -c 'import sys,json; d=json.load(sys.stdin); print(eval(sys.argv[1]))' "$1"; }
# post_json PATH BODY [ROLE] [ID] -> prints body then HTTP code on last line
post_json() {
  local path="$1" body="$2" role="${3:-operator}" id="${4:-smoke}"
  curl -sS -w '\n%{http_code}' -X POST "$BASE$path" \
    -H 'Content-Type: application/json' -H "X-Actor-Role: $role" -H "X-Actor-Id: $id" \
    --data "$body"
}
assert_code() { local expected="$1" actual="$2" label="$3"; if [ "$actual" != "$expected" ]; then
  echo "FAIL: $label: expected HTTP $expected, got $actual" >&2; echo "server log:" >&2; tail -30 "$LOG" >&2; exit 1; fi; }

echo "== seeded diagnostic artifacts exist at startup =="
[ -f "$ART/handover-page.json" ] || { echo "missing handover-page.json"; tail -30 "$LOG"; exit 1; }
[ -f "$ART/handover-page.html" ] || { echo "missing handover-page.html"; exit 1; }
grep -q '权限快照' "$ART/handover-page.html" || { echo "snapshot html missing content"; exit 1; }
python3 - "$ART/handover-page.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["kind"]=="handover-page-data-result", d.get("kind")
assert d["diagnostics"]["service"]["name"]=="cross-session-handover"
assert d["page"]["package"]["bundle"]["permissionSnapshot"]["entries"], "permission snapshot empty"
print("startup artifact OK")
PY

echo "== create source session =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/sessions" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: source' -H 'X-Actor-Id: smoke-src' \
  -d '{"title":"冒烟测试会话"}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 201 "$CODE" "create session"
SID="$(printf '%s' "$BODY" | pyget "d['id']")"
echo "source session=$SID"

echo "== add goal/context/memory/checkpoint/permission =="
curl -fsS -X POST "$BASE/api/sessions/$SID/goals" -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: source' -d '{"title":"冒烟目标","description":"验证交接全流程","policy":{"mode":"allow"}}' >/dev/null
curl -fsS -X POST "$BASE/api/sessions/$SID/context" -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: source' -d '{"key":"smoke-ctx","summary":"冒烟上下文","policy":{"mode":"allow"}}' >/dev/null
curl -fsS -X POST "$BASE/api/sessions/$SID/memories" -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: source' -d '{"scope":"task_fact","key":"smoke-mem","value":"冒烟记忆内容","policy":{"mode":"allow"}}' >/dev/null
curl -fsS -X POST "$BASE/api/sessions/$SID/checkpoints" -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: source' -d '{"title":"冒烟检查点","summary":"骨架已完成","policy":{"mode":"allow"}}' >/dev/null
curl -fsS -X POST "$BASE/api/sessions/$SID/permissions" -H 'Content-Type: application/json' \
  -H 'X-Actor-Role: source' -d '{"action":"fs.read","resource":"/tmp/**","scope":"fs.read.tmp","effect":"allow","policy":{"mode":"allow"}}' >/dev/null

echo "== assemble draft package =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/sessions/$SID/packages" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: source' \
  -d '{"title":"冒烟交接包","note":"smoke"}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 201 "$CODE" "create package"
PID="$(printf '%s' "$BODY" | pyget "d['id']")"
echo "package=$PID"

echo "== seal package (source becomes read-only) =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/packages/$PID/seal" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: operator' -d '{}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 200 "$CODE" "seal package"
CHANGED="$(printf '%s' "$BODY" | pyget "d['versionDiff']['changedCount']")"
if [ "$CHANGED" != "5" ]; then echo "FAIL: mock version changes=$CHANGED, want 5" >&2; exit 1; fi

echo "== readonly gate on old session =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/sessions/$SID/goals" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: source' -d '{"title":"迟到的目标"}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 409 "$CODE" "readonly mutation rejected"
printf '%s' "$BODY" | grep -q 'read-only' || { echo "readonly error body wrong: $BODY"; exit 1; }
grep -q 'readonly_blocked' "$DATA/audit.json" || { echo "audit missing readonly_blocked"; exit 1; }

echo "== version gate blocks confirmation without ack =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/packages/$PID/confirm" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: receiver' \
  -d '{"receiverId":"smoke-recv","acknowledge":true}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 409 "$CODE" "confirm without version ack"
GATE_CODE="$(printf '%s' "$BODY" | pyget "d['code']")"
[ "$GATE_CODE" = "version_reconfirm_required" ] || { echo "gate code=$GATE_CODE"; exit 1; }

echo "== receiver re-confirms with version acknowledgement =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/packages/$PID/confirm" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: receiver' \
  -d '{"receiverId":"smoke-recv","acknowledge":true,"acknowledgeVersionChanges":true,"note":"smoke ok"}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 200 "$CODE" "confirm with ack"

echo "== restore only allowed data into new session =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/packages/$PID/restore" \
  -H 'Content-Type: application/json' -H 'X-Actor-Role: receiver' \
  -d '{"receiverId":"smoke-recv"}')"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 200 "$CODE" "restore"
ALLOWED="$(printf '%s' "$BODY" | pyget "d['allowedCount']")"
DENIED="$(printf '%s' "$BODY" | pyget "d['deniedCount']")"
RECV_SID="$(printf '%s' "$BODY" | pyget "d['receiverSessionId']")"
echo "restore allowed=$ALLOWED denied=$DENIED receiver=$RECV_SID"
[ "$ALLOWED" = "5" ] && [ "$DENIED" = "0" ] || { echo "unexpected restore counts"; exit 1; }
grep -q "$RECV_SID" "$DATA/goals.json" || { echo "restored goal not persisted"; exit 1; }
grep -q 'smoke-mem' "$DATA/memories.json" || { echo "restored memory not persisted"; exit 1; }
grep -q '"status": "read_only"' "$DATA/sessions.json" || { echo "source session not read_only in JSON"; exit 1; }

echo "== rendered page reflects restored state =="
curl -fsS "$BASE/handover/$PID" -o "$TMP/restored.html"
grep -q '已恢复到新会话' "$TMP/restored.html" || { echo "page missing restored banner"; exit 1; }

echo "== diagnostic export for smoke package =="
RAW="$(curl -sS -w '\n%{http_code}' -X POST "$BASE/api/diagnostics/export" \
  -H 'Content-Type: application/json' -d "{\"packageId\":\"$PID\"}")"
CODE="${RAW##*$'\n'}"; BODY="${RAW%$'\n'*}"
assert_code 200 "$CODE" "export"
python3 - "$ART/handover-page.json" "$PID" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["page"]["package"]["id"]==sys.argv[2], (d["page"]["package"]["id"], sys.argv[2])
assert d["page"]["restore"]["allowedCount"]==5
assert d["diagnostics"]["jsonFiles"], "diagnostics file manifest empty"
print("export JSON OK")
PY

echo "== seeded demo package page and mock diff =="
DEMO_PID="$(curl -fsS "$BASE/api/packages" | pyget "d['packages'][0]['id']")"
curl -fsS "$BASE/handover/$DEMO_PID" -o "$TMP/demo.html"
grep -q '权限快照' "$TMP/demo.html" || { echo "demo page missing snapshot section"; exit 1; }
DEMO_CHANGED="$(curl -fsS "$BASE/api/packages/$DEMO_PID/version-diff" | pyget "d['changedCount']")"
[ "$DEMO_CHANGED" = "5" ] || { echo "demo diff changed=$DEMO_CHANGED want 5"; exit 1; }

echo "SMOKE OK"
