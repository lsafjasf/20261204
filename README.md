# 20261204

Repository initialized for 20261204.

## Parallel tool execution engine (Go 1.24, stdlib only)

- `internal/engine` — DAG scheduler: independent tasks run in parallel
  under a concurrency limit; dependents start only after their
  dependencies succeed; duplicate tool+args calls execute once
  (singleflight-style); user cancel propagates to all subtasks and each
  subtask can also be canceled independently; partial failure and
  cancel states are persisted as JSON files (`state/`).
- `internal/mock` — local mock supplying the dependency action plan and
  tool responses (one tool is configured to fail, demonstrating partial
  failure: siblings still merge, dependents are skipped).
- `cmd/engine` — demo runner plus verifiable subtask status pages
  (`/`, `/tasks/{id}`, JSON under `/api/`, cancel endpoints).

Run:

```sh
go test ./...
go run ./cmd/engine -serve                 # status pages on :8080
go run ./cmd/engine -cancel-task orders_a # independent subtask cancel
go run ./cmd/engine -cancel-all-after 150ms # user cancel propagation
```
