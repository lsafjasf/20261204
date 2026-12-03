# 质量与成本路由模拟器（qcrouter）

基于历史样例回放，比较不同模型路由策略的**通过率、延迟和费用**，并支持阈值调整预览、
影子运行与策略生命周期管理。**仅使用 Go 1.24 标准库**（`net/http`、`html/template`、
`encoding/json` 等），无任何第三方依赖。

## 功能

- **历史样例回放**：对同一组样例回放质量（quality）、成本（cost）、延迟（latency）三类策略，
  输出通过率、平均/P95 延迟、总/平均费用与模型用量分布。
- **本地 mock 接入**：模型通过率与定价来自本地 mock，提供两种接入方式：
  - 进程内确定性 mock（默认，结果可复现）；
  - 本地 HTTP mock（`-mock http`，可用 `-mock-serve` 在独立端口同时暴露 mock 服务）。
- **阈值调整与影响预览**：管理员修改阈值后先预览受影响请求（含将无合格模型的请求与触发维度），
  预览不写入任何策略。
- **影子运行强制保护**：新策略只能以 `shadow` 状态创建；影子运行只计算并落盘结果，
  **不改变生产流量**；晋升（promote）前自动再跑一次影子验证，旧生产策略自动归档。
  生产/归档策略阈值锁定，必须新建策略走影子流程。
- **策略页可维护**：创建影子策略、编辑影子策略阈值（修订号自增）、影子运行、晋升、归档。
- **快照与来源投递**：模拟快照与影子结果分别写入独立 JSON 文件，均携带 `provenance`
  （生成时间、主机、样例来源、mock 来源、策略修订、引擎版本等），支持页面下载。

## 目录结构

```
cmd/qcrouter/        Web 服务入口
cmd/gendata/         确定性历史样例生成器
internal/domain/     领域类型（样例、模型、策略、快照、影子结果、来源）
internal/mock/       本地 mock：进程内 Provider + HTTP 服务端/客户端
internal/sim/        模拟引擎：阈值过滤、三类路由、指标聚合、阈值预览
internal/store/      JSON 持久化（原子写入）：策略/快照/影子结果
internal/service/    编排层：模拟对比、影子运行、晋升保护、来源组装
internal/web/        net/http 路由、处理器、html/template 模板与内嵌静态资源
testdata/samples.json 历史样例（由 gendata 生成，可复现）
data/                运行期产物：strategies.json、snapshots/、shadow/
```

## 快速开始

```bash
# 1. 生成历史样例（确定性输出）
go run ./cmd/gendata -out testdata/samples.json -count 30

# 2. 启动模拟器（默认进程内 mock）
go run ./cmd/qcrouter -addr :8080 -data data -samples testdata/samples.json

# 3. 浏览器访问
#    http://localhost:8080

# 可选：通过本地 HTTP mock 接入通过率与费用
go run ./cmd/qcrouter -mock http -mock-url http://localhost:9090 \
  -mock-serve -mock-addr :9090
```

## 页面与路由

| 页面 | 说明 |
| --- | --- |
| `/` 总览 | 样例规模、mock 来源、生产策略、产出文件 |
| `/strategies` 策略维护 | 新建影子策略、阈值编辑、影子运行、晋升、归档 |
| `/preview` 阈值预览 | 提议阈值 vs 生产基线，预览受影响请求 |
| `/simulate` 模拟对比 | 全策略回放并保存模拟快照 JSON |
| `/snapshots`、`/shadow-results` | 快照/影子结果 JSON 列表与下载 |
| `/models` 模型目录 | mock 的模型通过率与定价 |

## 产出 JSON

- `data/snapshots/snapshot-<id>.json`：模拟快照，含各策略报告、逐条路由决策与 `provenance`。
- `data/shadow/shadow-<id>.json`：影子结果，含影子 vs 生产指标对比、晋升建议与 `provenance`，
  晋升后同一文件更新 `promoted`/`promotedAt`。
- `data/strategies.json`：策略注册表（状态机 `shadow → active → archived`）。

## 测试

```bash
go test ./...
```

覆盖：mock 确定性与 HTTP 往返、三类策略回放与指标聚合、严格阈值无合格模型、阈值预览、
策略状态机与生产锁定、影子运行不改变生产流量、晋升交换生产策略、快照/影子 JSON 落盘。
