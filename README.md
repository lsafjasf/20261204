# 多来源证据矩阵（evmat）

纯 Go 1.24 标准库实现的多来源证据矩阵：证据按 **支持 / 反对 / 未知 / 过期**
四组展示，同一结论的不同版本并列保留；矩阵单元由标准库
（`encoding/json`、`crypto/sha256`、`net/http`、`html/template`）计算与渲染，
不依赖任何第三方包。新增支持/反对证据由本地 mock 源生成，无网络调用。

## 功能

- 四组分组：支持、反对、未知，以及按 `expires_at` 实时归入的过期组。
- 版本并列：新增证据可通过 `-supersedes` 接续旧版本，旧版本不被覆盖。
- 单元增量更新：新增或标记资料后，只重建受影响的（结论 × 分组）单元，
  其余单元的哈希保持不变。
- 用户可标记可信度（`high/medium/low`）和适用范围，并可锁定关键证据；
  锁定证据禁止修改或被新版本接替。
- 留档到 JSON：`evidence.json`（全部版本）、`audit.json`（可信度、适用范围、
  锁定及新增留痕）、`matrix.json`（矩阵页回读快照）。
- 矩阵页可回读：`GET /matrix` 渲染页面，`GET /api/matrix` 返回同样的 JSON。

## 目录

- `internal/evidence`：领域类型、JSON 存储、矩阵分组与单元哈希。
- `internal/mocksource`：本地 mock 证据来源（支持/反对/未知夹具）。
- `internal/service`：编排录入、标记、锁定与增量刷新。
- `internal/web`：标准库 HTTP 处理器与内嵌页面模板。
- `cmd/evmat`：命令行入口。

## 命令行

```bash
go run ./cmd/evmat -data data ingest -conclusion '方案A可行' -stance support
go run ./cmd/evmat -data data ingest -conclusion '方案A可行' -stance against
go run ./cmd/evmat -data data add -conclusion '方案A可行' -stance unknown \
  -source manual://note -title '待核实线索' -scope '试点区域' -expires-in 24h
go run ./cmd/evmat -data data confidence <id> high
go run ./cmd/evmat -data data scope <id> '仅限内部环境'
go run ./cmd/evmat -data data lock <id>
go run ./cmd/evmat -data data unlock <id>
go run ./cmd/evmat -data data matrix
go run ./cmd/evmat -data data audit
go run ./cmd/evmat -data data serve -addr :8080
```

## HTTP 接口

- `GET  /matrix` 矩阵页面（四组分列，版本并列，锁定高亮）。
- `GET  /api/matrix` 矩阵 JSON 回读。
- `GET  /api/evidence`、`GET /api/audit` 证据与审计留档。
- `POST /api/ingest` 表单 `conclusion`、`stance`，从本地 mock 新增证据。
- `POST /api/evidence` 手动新增（表单或 JSON）。
- `POST /api/evidence/{id}/confidence` 表单 `confidence`。
- `POST /api/evidence/{id}/scope` 表单 `scope`。
- `POST /api/evidence/{id}/lock` 表单 `locked=true|false`。

## 测试

```bash
go test ./...
```
