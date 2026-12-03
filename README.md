# 长期记忆导出 / 迁移 / 重新导入服务（Go 1.24 标准库）

面向长期记忆的完整生命周期服务：导出可移植记忆包、把旧会话 v1 快照迁移到
v2 新结构、重新导入导出包、冲突字段进入待审裁决、按版本在 JSON 文件留档、
支持一键回滚。全程只使用 **Go 1.24 标准库**（`net/http`、`encoding/json`、
`crypto/sha256`、`embed` 等），`go.mod` 声明 `go 1.24` 且无任何第三方依赖。

## 需求落点

| 需求 | 实现 |
| --- | --- |
| 导出 / 迁移 / 重新导入，保留作用域、有效期、来源引用 | `internal/memory` 的 `Export` / `RunMigration` / `ImportPackage`；映射保留 `scope{type,id}`、`valid_from`、`valid_until`（原始偏移文本保留，比较按瞬时）、`sources[{kind,ref,url,label,snapshot}]` |
| 限定 Go 1.24 标准库 | `go.mod` 仅 `module memorymigrate` + `go 1.24`，无 `require`；`go list -deps` 无非标准库模块 |
| 旧会话记忆样例接入本地 mock | `LegacyMock` 读取本地冻结快照 `legacy-snapshots/snap_legacy_seed_20261204.json`（3 会话 / 8 条 v1 样例），内置副本经 `go:embed` 随程序分发，无网络调用 |
| 迁移到新结构时旧会话仍用原快照 | 迁移只读冻结快照且永不改写；运行记录写 `snapshot_file`，每条来源带 `snapshot`  ID；旧会话浏览接口直接读原快照 |
| 冲突字段进入待审 | 逐字段比对 `scope/content/valid_from/valid_until`，差异生成 `Conflict(status=pending)`，页面逐项裁决（采用迁移值 / 保留现值 / 自定义 JSON） |
| 删除后导入包不能恢复已清除内容 | `state.json` 的 `tombstones` 在导入与迁移两条路径都优先拦截；被删 ID 即使存在于旧包也写入 `skipped_deleted` |
| 迁移页由接口完成 | `web/migrate.html` 是纯静态嵌入页面，所有数据与操作都走 `/api/...` JSON 接口；记忆库页 `/` 同理 |
| 支持迁移回滚 | 每次运行前写 `archive/rollback/v2/<run>.json` 全量状态快照；`POST /api/migrations/{id}/rollback` 原样恢复并标记 `rolled_back` |
| 冲突字段与回滚快照按版本 JSON 留档 | `archive/conflicts/v2/<run>.json`（`"version":"v2"`，裁决后重写）、`archive/rollback/v2/<run>.json`、`archive/runs/<run>.json` |

## 目录结构

```
go.mod                         module memorymigrate，go 1.24，零依赖
cmd/memoryctl/main.go          CLI：serve / demo / migrate / export / import / rollback
internal/memory/
  model.go                     全部 JSON 契约类型（Memory/State/ExportPackage/Run/Conflict/...）
  ids.go                       ID 生成、RFC3339 时间归一/瞬时比较、canonical JSON 与 sha256 校验和
  seed.go                      go:embed 内置旧快照种子并确保数据目录存在冻结副本
  legacy.go                    本地 mock 源 + v1→v2 字段映射（作用域/有效期/来源保留）
  store.go                     JSON 文件存储：互斥锁、临时文件+原子 rename、归档枚举
  service.go                   导出、导入（墓碑拦截）、删除、查询、归档列表
  migrate.go                   预览、执行迁移、冲突裁决、回滚
  pilot.go                     演示用“试点期”冲突种子
  demo.go                      端到端脚本化场景（与 artifacts/memory 参考剧情一致）
  http.go                      net/http 路由（Go 1.22+ 方法模式）与 JSON 处理器
  web/web.go                   go:embed 页面资源
  web/index.html               记忆库页（列表/筛选/导出/导入/删除/墓碑）
  web/migrate.html             迁移控制台页（旧快照/预览/运行/冲突审核/回滚/归档）
  testdata/legacy_snapshot.json 内置本地 mock 旧会话样例
  *_test.go                    17 个测试（含 HTTP 端到端与 artifacts 黄金树兼容）
```

## 快速开始

```bash
# 用本机 Go 1.24.4 验证（PATH 中若已是 Go 1.24+ 可直接用 go）
/home/hj/go124/go/bin/go test ./...
/home/hj/go124/go/bin/go build -o /tmp/memoryctl ./cmd/memoryctl

# 一键脚本化完整场景（全新目录，跑完打印中文报告；-addr "" 不启动服务）
go run ./cmd/memoryctl demo -data /tmp/mem-demo -addr ""

# 启动接口与页面（默认数据目录就是仓库内 artifacts/memory，
# 已带本地 mock 快照与参考迁移归档；默认监听 127.0.0.1:18080）
go run ./cmd/memoryctl serve
# 记忆库   http://127.0.0.1:18080/
# 迁移台   http://127.0.0.1:18080/migrate
```

CLI 子命令：`serve`、`demo`（`-reset` 可清空受管产物重跑）、`migrate`、
`export -file out.json`、`import -file pkg.json`、`rollback -run mig_xxx`。

## HTTP 接口（迁移页全部经由这些接口）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/` | 记忆库页面（嵌入静态 HTML） |
| GET | `/migrate` | 迁移控制台页面（嵌入静态 HTML） |
| GET | `/api/health` | 健康与计数 |
| GET | `/api/legacy/sessions` | 本地 mock 旧会话列表（含每条样例数） |
| GET | `/api/legacy/sessions/{id}/memories` | 直接读取冻结原快照中的会话记录 |
| POST | `/api/migrations/preview` | 只读迁移预览（计数 + 逐条动作/差异字段） |
| POST | `/api/migrations` | 执行 v1→v2 迁移，返回运行记录 |
| GET | `/api/migrations` | 运行记录列表 |
| GET | `/api/migrations/{id}` | 单次运行（含冲突队列） |
| POST | `/api/migrations/{id}/conflicts/{cid}/resolve` | 裁决冲突：`{decision: candidate|current|custom, value, note}` |
| POST | `/api/migrations/{id}/rollback` | 按 v2 回滚快照恢复迁移前状态 |
| GET | `/api/archive-files` | 枚举 state/快照/导出/运行/冲突/回滚/导入 JSON |
| GET | `/api/memories` | 记忆列表（`?scope_type=&scope_id=` 过滤） |
| GET | `/api/memories/{id}` | 单条记忆 |
| DELETE | `/api/memories/{id}` | 删除并写墓碑（body 可选 `{reason,source}`） |
| GET | `/api/memories/export` | 生成并落盘导出包，响应体即包本体（带 `X-Archive-File`） |
| POST | `/api/memories/import` | 导入包：原始 JSON body 或 multipart 字段 `file` |
| GET | `/api/tombstones` | 清除墓碑列表 |

```bash
curl -s localhost:18080/api/migrations/preview -X POST
curl -s localhost:18080/api/migrations -X POST
curl -s localhost:18080/api/memories/export -o pkg.json
curl -s -X POST localhost:18080/api/memories/import -H 'Content-Type: application/json' --data @pkg.json
curl -s -X POST localhost:18080/api/migrations/mig_xxxxxxxxxx/rollback
```

## 数据与归档布局

```
<dataDir>/
  state.json                                  # {memories:[v2...], tombstones:[...], updated_at}
  legacy-snapshots/snap_legacy_seed_20261204.json   # 冻结的本地 mock 旧会话快照（只读输入）
  exports/exp_<10hex>.json                    # lt-memory-export 包（含 sha256 checksum）
  archive/runs/mig_<10hex>.json               # lt-migration-run 全量运行记录（含冲突）
  archive/conflicts/v2/mig_<10hex>.json      # lt-conflict-archive，version=v2，裁决后重写
  archive/rollback/v2/mig_<10hex>.json       # lt-rollback-snapshot，version=v2，迁移前全量 state
  archive/imports/v2/imp_<10hex>.json        # 导入报告审计留痕
```

导出包保留 `scope`、`valid_from`/`valid_until` 与 `sources`（含 `ref/url/label/snapshot`）；
校验和为去除 `checksum` 字段后规范化 JSON 的 sha256，导入时自检（对其他实现的
旧校验和方案不阻断结构合法的包，报告中以 `checksum_ok` 标注）。

## 脚本化场景（`memoryctl demo`）

演示按仓库 `artifacts/memory` 中参考归档的同一剧情执行，计数与参考产物一致：

1. 接入本地 mock：3 个旧会话、8 条 v1 样例，冻结原快照；
2. 写入试点期新结构数据：`LEG-002` 作用域冲突、`LEG-003` 内容/有效期冲突，`LEG-008` 已清除；
3. 预览：总数 8、可新增 5、冲突记忆 2、冲突字段 3、跳过已删除 1；
4. 首次迁移 `mig_*`：新增 5、冲突字段 3、跳过 `LEG-008`，落三类 JSON 归档；
5. 逐项裁决：`LEG-002` 保留现值（session 作用域）、`LEG-003` 内容采用旧快照原文、
   `LEG-003` 有效期自定义为 `2028-01-01T00:00:00Z`；
6. 导出 7 条记忆（含尚未删除的 `LEG-004`）与 1 条墓碑；
7. 删除 `mem_legacy_leg_004` 并写墓碑；
8. 第二次迁移：冲突字段 2、跳过已删除 2（`LEG-004/008`），随后回滚该运行，
   恢复 6 条记忆与 2 条墓碑；
9. 重新导入步骤 6 的旧包：`mem_legacy_leg_004` 被墓碑拦截，其余 6 条无变化。

仓库自带的 `artifacts/memory/` 是该场景在任务环境中的参考产物（含
`mig_e388ee15cc94`、`mig_945ecf94e4eb`、`exp_dcd0b30bc46e` 等），
测试 `TestGoldenArtifactTreeIsReadable` / `TestGoldenExportPackageImportRespectsTombstone`
会在该目录存在时直接校验其契约；`serve` 默认即以它为数据目录。

## 测试与校验

```bash
/home/hj/go124/go/bin/go test ./...          # 17 个测试全绿
/home/hj/go124/go/bin/go test -race ./...    # 竞态检测
/home/hj/go124/go/bin/go vet ./...
gofmt -l cmd internal                       # 无输出
go list -deps ./... | grep -v memorymigrate # 仅标准库
```

测试覆盖：v1→v2 字段映射（作用域/有效期偏移/来源引用）、校验和与篡改检测、
导出→导入往返、墓碑阻断导入与迁移、预览/执行计数、三类冲突裁决与归档重写、
回滚恢复（含插入型运行恢复空状态）、回滚后裁决/重复回滚被拒、HTTP 全流程
（页面、mock 接口、迁移、裁决、回滚、导出、JSON/multipart 导入、404/400/409）、
黄金产物树兼容，以及 `go.mod` 的 `go 1.24` 与零依赖约束。
