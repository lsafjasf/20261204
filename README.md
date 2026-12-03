# PromptGate

Prompt template pre-publish gate. Backend uses only the Go 1.24 standard library.

## Checks before publish

- Missing variables: every `{{var}}` / branch condition must have a declaration.
- Type matching: example inputs and defaults must match `string`, `number`, `bool` or `enum`.
- Stale examples: examples that still reference renamed or undeclared variables are blocked.
- Branch usage scope: every variable is listed with the branch IDs/conditions where it is used.
- No runtime null fallback: a missing or renamed input is a blocking validation error, never an empty value.

## Rename migration

Renaming a variable rewrites the template, declarations and example payload keys, then emits:

- a caller migration checklist (examples, template locations, external callers);
- a mapping (`old -> new`);
- a snapshot of old inputs;
- a versioned JSON file at `data/templates/<id>/migrations/<version>.json`.

The publish page can read back every release, its checks and the recorded branch usage from
`data/templates/<id>/releases/<version>.json`.

## Local mocks

The page has local mock buttons for `missing_variable`, `stale_example` and `type_mismatch`.
They clone the draft, inject a failure and return analysis without mutating stored data.

## Run

```bash
go run .
# open http://localhost:8080
```

Environment: `ADDR` (default `:8080`), `DATA_DIR` (default `data`).

## Template syntax

```
{{name}}
{{#if score > 10}}...{{else if kind == "x"}}...{{else}}...{{/if}}
```

## API

- `GET /api/templates`, `GET /api/templates/{id}`
- `PUT /api/templates/{id}` save draft
- `POST /api/templates/{id}/validate` validate current or posted draft
- `POST /api/templates/{id}/publish` validate, snapshot and persist a release
- `GET /api/templates/{id}/releases`, `GET /api/templates/{id}/releases/{version}` read back
- `POST /api/templates/{id}/rename` hard rename + migration JSON
- `GET /api/templates/{id}/migrations` read persisted mappings
- `POST /api/templates/{id}/mock` local simulation

## Test

```bash
go test ./...
```
