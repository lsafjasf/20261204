#!/usr/bin/env bash
# End-to-end demo for the context budget gate.
#
# Runs both bundled scenarios with the same Go 1.24 standard-library CLI and
# the local mock registry:
#   1. context-fit.json          -> compression fits the budget, exit code 0,
#                                   dispatch via local mock, ready report/page;
#   2. context-hard-overflow.json -> the non-deletable hard-constraint floor
#                                   exceeds the input allowance, exit code 2,
#                                   stopped report/page with over-limit sources.
#
# The script intentionally does NOT use `set -e`: the hard-overflow scenario is
# expected to exit with code 2, and both exit codes are printed explicitly.
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$ROOT"

echo "==> Building contextbudget CLI (Go standard library only)"
mkdir -p bin artifacts/demo/fit-report artifacts/demo/hard-report
go build -o bin/budget ./cmd/budget || { echo "BUILD FAILED"; exit 1; }

MOCK="mock/constraint_responses.json"

echo "==> Scenario 1/2: fit after tiered compression (expect exit 0)"
cp testdata/context-fit.input.json artifacts/demo/context-fit.json
./bin/budget \
  -input artifacts/demo/context-fit.json \
  -mock "$MOCK" \
  -report-dir artifacts/demo/fit-report \
  > artifacts/demo/fit-stdout.txt
FIT_RC=$?
cat artifacts/demo/fit-stdout.txt
echo "fit scenario exit code: $FIT_RC (expected 0)"

echo "==> Scenario 2/2: hard-constraint floor overflow (expect exit 2)"
cp testdata/context-hard-overflow.input.json artifacts/demo/context-hard-overflow.json
./bin/budget \
  -input artifacts/demo/context-hard-overflow.json \
  -mock "$MOCK" \
  -report-dir artifacts/demo/hard-report \
  > artifacts/demo/hard-stdout.txt
HARD_RC=$?
cat artifacts/demo/hard-stdout.txt
echo "hard-overflow scenario exit code: $HARD_RC (expected 2)"

echo "==> Artifacts"
echo "  writeback (fit):  artifacts/demo/context-fit.json"
echo "  report (fit):     artifacts/demo/fit-report/budget-report.json"
echo "  budget page fit:  artifacts/demo/fit-report/budget.html"
echo "  writeback (hard): artifacts/demo/context-hard-overflow.json"
echo "  report (hard):    artifacts/demo/hard-report/budget-report.json"
echo "  budget page hard: artifacts/demo/hard-report/budget.html"

if [ "$FIT_RC" -eq 0 ] && [ "$HARD_RC" -eq 2 ]; then
  echo "DEMO OK: both scenarios behaved as required (0 / 2)."
  exit 0
fi
echo "DEMO FAILED: unexpected exit codes (fit=$FIT_RC, hard=$HARD_RC)."
exit 1
