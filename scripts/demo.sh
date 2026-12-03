#!/usr/bin/env bash
# End-to-end smoke: build with Go 1.24, run the full demo pipeline, then
# exercise the HTTP gateway and the result-rendered migration page.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

GO="${GO:-}"
if [ -z "$GO" ]; then
  if [ -x /home/hj/go124/go/bin/go ]; then GO=/home/hj/go124/go/bin/go; else GO=go; fi
fi
echo "==> Using Go: $($GO version)"

echo "==> go vet + tests"
"$GO" vet ./...
"$GO" test -count=1 ./...

echo "==> build"
"$GO" build -o bin/contractgate ./cmd/contractgate

echo "==> run demo (check + success migration + rollback drill)"
./bin/contractgate demo

ADDR="${ADDR:-127.0.0.1:18096}"
echo "==> start HTTP gateway on $ADDR"
./bin/contractgate serve --addr "$ADDR" >/tmp/contractgate-serve.log 2>&1 &
SRV_PID=$!
trap 'kill "$SRV_PID" 2>/dev/null || true' EXIT
sleep 1.5

echo "--- GET /healthz"
curl -fsS "http://$ADDR/healthz"; echo
echo "--- GET /api/contracts"
curl -fsS "http://$ADDR/api/contracts"; echo
echo "--- POST /api/validate (v1 document against v2 -> expect failures)"
curl -fsS -X POST "http://$ADDR/api/validate" \
  -H 'Content-Type: application/json' \
  -d '{"contract":"2.0.0","document":{"ticket_id":"T-1","category":"billing","priority":"urgent","summary":"s","sentiment":"negative"}}' \
  | head -c 900; echo
echo "--- POST /api/cutover then /api/rollback"
curl -fsS -X POST "http://$ADDR/api/cutover"; echo
curl -fsS -X POST "http://$ADDR/api/rollback"; echo
echo "--- GET /migration (rendered page)"
curl -fsS -o /tmp/contractgate-migration.html -w 'page HTTP %{http_code}, %{size_download} bytes\n' \
  "http://$ADDR/migration"
grep -q "兼容性失败字段" /tmp/contractgate-migration.html && echo "page contains failure-fields section OK"

echo "==> smoke complete. Artifacts in $ROOT/report and $ROOT/artifacts"
