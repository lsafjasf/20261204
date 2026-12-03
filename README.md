# Embedding 模型迁移对照与召回门禁（Go 1.24 标准库）

一个纯 Go 标准库实现的 Embedding 模型迁移控制台：比较两代本地 mock 模型的
**维度、归一化方式与相似度分布**，在**重建索引前**做同一查询集上的
**召回对照（Recall@K）**，门禁通过后才提升新版本索引；新旧向量索引在注册表中
**物理隔离、禁止跨版本混查**，所有版本索引保留可回查，文档与向量版本的映射由
`data/mapping.json` 持久化，迁移页面由 Go HTTP 接口直接托管。

## 需求映射

| 任务要求 | 实现位置 |
| --- | --- |
| 比较维度、归一化方式、相似度分布 | `internal/migrate/compare.go`、`internal/embedding/mock.go`、`internal/vec/vec.go` |
| 重建索引前先做召回对照 | `internal/recall/recall.go` + `Service.RunRecall`；`Rebuild` 强制校验门禁 |
| Go 1.24 标准库编排 | `go.mod` 声明 `go 1.24`；仅用 `net/http`（方法路由）、`encoding/json`、`log/slog`、`sync`、`context`、`math/rand/v2`、`embed` 等 |
| 新旧相似度分布由本地 mock 模拟 | 确定性关键词/语义簇 mock（固定种子，64 查询 × 192 文档 = 12288 个分数样本，24 桶直方图/分位数/正负分离度） |
| 新旧向量索引不可混查 | `internal/index/registry.go`（`Registry.Get(version)` 单版本取用，无跨版检索入口）；API 强制 `version` 参数 |
| 迁移页由接口处理 | `internal/api/server.go` 路由 + `internal/api/page.html`（`go:embed` 单页控制台，数据全部来自 `/api/*`） |
| 保留向量版本索引 | `Registry` 同时持有 `v1`（retained）与 `v2`（active/candidate），支持显式查询与 `activate` 回滚 |
| 文档与向量版本映射 JSON 持久化 | `internal/store/mapping.go`（`data/mapping.json`，互斥锁 + 临时文件 rename 原子写入，启动按映射重建索引） |

## 快速开始

```bash
# 需要 Go 1.24+（已在 go1.24.6 与 go1.27 下验证）
go run ./cmd/migration-server                 # 默认监听 :8080，数据目录 ./data

# 端口/数据目录可改（本机 8080 被占用时示例）
go run ./cmd/migration-server -addr 127.0.0.1:38088 -data ./data
# 或环境变量
EMB_MIGRATION_ADDR=127.0.0.1:38088 EMB_MIGRATION_DATA=./data go run ./cmd/migration-server
```

打开浏览器访问 `http://127.0.0.1:8080/`（或所选地址）即可看到迁移控制台。
页面按 5 步引导：规格/分布对照 → 召回对照 → 门禁重建 → 版本与 JSON 映射 → 单版本检索。

也可以先跑测试：

```bash
gofmt -l .
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

## 确定性 mock 与实测对照

语料为 8 个主题 × 4 个子主题 × 2 个语义簇 × 3 篇文档 = **192 篇文档**，
每个语义簇对应 1 条带 3 个相关文档标注的查询，共 **64 条查询**。
mock 编码器按文本命中的主题/子主题/语义簇质心加确定性噪声生成向量：

- 旧模型 `mock-embed-v1`（版本 `v1`）：**256 维**、归一化 `none`、内积 `dot`、噪声较大；
- 新模型 `mock-embed-v2`（版本 `v2`）：**768 维**、L2 归一化、余弦 `cosine`、噪声较小。

固定种子下召回对照稳定复现（macro Recall，相关集大小 3）：

| K | 旧 v1 Recall | 新 v2 Recall | Delta |
| --- | --- | --- | --- |
| 1 | 0.208 | 0.333 | +0.125 |
| 3 | 0.458 | 1.000 | +0.542 |
| 5（门禁主 K） | 0.578 | 1.000 | +0.422 |
| 10 | 0.714 | 1.000 | +0.287 |

门禁规则：`new Recall@5 + tolerance >= old Recall@5`；不通过时
`POST /api/migration/rebuild` 返回 `409 gate_failed` 并携带完整报告，拒绝提升版本。

## HTTP 接口

所有接口返回 JSON；错误体统一为 `{"error":{"code":"...","message":"..."}}`。

| 方法与路径 | 作用 |
| --- | --- |
| `GET /` | 托管迁移控制台单页（内嵌 `page.html`，由接口提供） |
| `GET /api/health` | 健康检查、Go 版本、映射路径、已注册版本 |
| `GET /api/models` | 两代模型规格与当前版本索引元数据 |
| `GET /api/corpus` | 确定性语料（主题/文档/标注查询） |
| `GET /api/versions` | 注册表中全部版本索引（维度/归一化/度量/状态/文档数） |
| `GET /api/migration/state` | 迁移状态、active 版本、最近召回摘要、时间戳 |
| `GET /api/mapping` | 返回 `mapping.json` 的完整内容 |
| `POST /api/migration/compare` | 维度/归一化/度量差异 + 新旧相似度分布统计与直方图；同时构建 v2 候选索引 |
| `POST /api/migration/recall` | 在 v1/v2 独立索引上跑 Recall@1/3/5/10 与逐查询明细，返回门禁判定并持久化摘要 |
| `GET /api/migration/recall/latest` | 取进程内最近一次完整召回报告（未运行返回 404） |
| `POST /api/migration/rebuild` | 校验门禁后提升 v2 为 active、v1 置 retained，更新 JSON 映射 |
| `POST /api/versions/activate` | `{"version":"v1"}` 切换 active（回滚），两版索引均保留 |
| `POST /api/search` | `{"version":"v1|v2","query":"...","k":5}` 单版本检索；缺版本 400、未知版本 404 |
| `GET /api/search?version=v2&q=...&k=5` | 同上的 GET 形式 |

典型流程：

```bash
curl -s -X POST localhost:8080/api/migration/compare | jq .
curl -s -X POST localhost:8080/api/migration/recall  | jq '.gate,.per_k'
curl -s -X POST localhost:8080/api/migration/rebuild  | jq '{promoted_version,active_version,retained_versions}'
curl -s -X POST localhost:8080/api/search -H 'Content-Type: application/json' \
  -d '{"version":"v2","query":"HNSW 邻接表剪枝","k":5}' | jq '.hits'
```

## 持久化文件 `data/mapping.json`

```json
{
  "schema_version": 1,
  "active_version": "v2",
  "updated_at": "2026-12-04T...Z",
  "versions": [ { "version_id": "v1", "model_id": "mock-embed-v1", "dim": 256,
                  "normalization": "none", "metric": "dot", "status": "retained",
                  "doc_count": 192 } ],
  "documents": {
    "doc-001": { "id": "doc-001", "title": "...", "topic_id": "...", "group_id": "...",
      "versions": {
        "v1": { "version_id": "v1", "model_id": "mock-embed-v1", "dim": 256, "indexed_at": "..." },
        "v2": { "version_id": "v2", "model_id": "mock-embed-v2", "dim": 768, "indexed_at": "..." }
      } }
  },
  "migration": { "compare_at": "...", "recall_at": "...", "rebuilt_at": "...",
                 "gate_passed": true, "last_recall": { "primary_k": 5, "old_recall": 0.5781, "new_recall": 1 } }
}
```

- 写入使用「同目录临时文件 + `os.Rename`」原子替换，并由 `sync.Mutex` 串行化；
- 启动时读取映射：v1 始终重建；若映射中存在 v2（已对照/重建或切换过），用确定性 mock
  重建 v2 索引，并按 `active_version` 恢复 `active/retained` 状态；
- 向量本身不落盘：mock 由固定种子与语料生成，重建结果与首次完全一致；需要长期留存的
  「文档↔向量版本」关系以 JSON 映射为准。

## 目录结构

```
cmd/migration-server/main.go   # 入口：flags、slog、信号优雅关闭、HTTP 服务
internal/corpus                # 确定性语料：主题/子主题/语义簇/文档/标注查询与术语定位
internal/embedding             # mock 双模型 Profile、确定性向量生成、并发批量编码
internal/vec                   # 点积/余弦/L2 归一化/分位数/直方图
internal/index                 # VersionIndex（单版本 top-k）与 Registry（按版本隔离）
internal/recall                # Recall@K/HitRate/逐查询明细/门禁判定
internal/store                 # mapping.json 持久化（原子写、快照）
internal/migrate               # 编排服务：对照、召回、门禁重建、激活、单版本检索
internal/api                   # HTTP 路由、DTO、中间件、go:embed 迁移页 page.html
data/mapping.json              # 运行后生成的文档-版本映射（本仓库已附一份完成迁移的样例状态）
```

## 设计要点

- **不混查是类型与流程约束**：`Registry` 只有 `Get(versionID)`，`VersionIndex.Search`
  只在本索引向量内计算；API 层缺少/未知版本直接拒绝，测试覆盖 v1/v2 结果互不串扰。
- **门禁先于重建**：`Rebuild` 在内存中没有报告时会先执行召回；门禁失败返回 409 且不改动
  active 与映射。页面按钮顺序与该服务端约束一致。
- **分数口径各自独立**：旧版 `none + dot`、新版 `l2 + cosine`，分布统计只在同一模型内
  解读；对照报告显式提示两版分数不可直接横向比较。
- **并发与确定性**：批量编码用带缓冲信号量的 worker 池（保序、可取消），每个文本的向量
  由「模型种子 + 文本 FNV 哈希」的 `math/rand/v2` PCG 生成，并发执行结果逐字节一致。
- **无第三方依赖**：`go.mod` 仅 `module` 与 `go 1.24`，离线即可构建测试。

## 验证记录

- `go1.24.6` 与本机 `go1.27.4` 下 `go build ./...`、`go vet ./...`、`gofmt -l` 均通过；
- `go test -race -count=1 ./...` 全部通过（含向量运算、语料、mock 确定性、索引隔离、
  召回门禁、JSON 往返、服务全流程与 HTTP 接口/409 分支）；
- 已用真实 HTTP 走通 `compare → recall → rebuild → search(v1/v2) → activate 回滚 →
  重启恢复双版本索引`，并校验 `data/mapping.json` 落盘与重启后的状态一致性。
