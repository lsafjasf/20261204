# 上下文预算闸门（Context Budget Gate）

当模型上下文超过窗口时，在**发出请求之前**按「锁定内容 / 当前目标 / 历史摘要」
三个层级做确定性分级压缩，并用同一个纯函数估算器重新估算 Token；不可删除的
硬约束只查询仓库内本地 mock 响应并逐字保留。若硬约束地板仍超过输入预算，
立即停止请求、输出按 Token 排序的超限来源，并把 `compression_snapshot` 与
`overlimit_source` 原子写回输入 JSON，同时生成中文 HTML 预算页。

实现**仅依赖 Go 1.24 标准库**：`encoding/json`、`text/template`、`embed`、
`crypto/sha256`、`encoding/hex`、`strings`、`strconv`、`unicode/utf8`、
`bufio`、`sort`、`os`、`path/filepath`、`flag`、`bytes`、`math`。
`go.mod` 声明 `go 1.24` 且没有任何 `require` 块，离线即可
`go build ./...` 与 `go test ./...`。

## 行为约定（对应任务硬约束）

- 硬约束（`locked[].hard=true`）在任何路径下都不被切片、改写、缩写或删除；
  快照逐条保存压缩前后 SHA-256 与 80 rune 预览，测试断言前后指纹一致。
- 每个硬约束先登记本地 mock 回执（`mock/constraint_responses.json`），
  决策固定为 `retain_verbatim`、来源 `local-mock`；压缩器不调用任何外部模型。
- 硬闸门在锁定层处理完成后计算 `hard floor = Σ 硬约束 Token + 请求开销`；
  若 `floor > 输入预算 = 上下文窗口 − 输出预留 − 安全余量`，返回
  `HARD_CONSTRAINT_FLOOR_EXCEEDED`，退出码 **2**，目标与历史标记为
  `deferred_by_hard_gate`，不产生 dispatch。
- 三级压缩全部耗尽仍超限则返回 `BUDGET_EXHAUSTED_AFTER_COMPRESSION`（退出码 2）。
- 成功路径退出码 **0**，预算通过后由本地 mock 生成一条 completion 登记到报告。
- 任何停止都不做静默截断；写回使用「临时文件 + rename」原子替换并保留其他字段；
  写回失败以退出码 1 暴露。

## Token 估算（确定性纯函数）

`internal/token.Estimate` 按 rune 扫描：空白跳过；连续的 ASCII 字母/数字段
计 1 个 Token；其余每个 rune（汉字、假名、韩文、中英文标点等）各计 1 Token。
同一文本任意次运行结果一致，压缩每一步后都重新计数。

## 分级压缩规则（`internal/compress`）

- 锁定层中的可压缩格式说明：相关性子句抽取，预算上限 **260 runes**。
- 当前目标陈述：移除固定冗余填充词（请你尽可能、麻烦你、需要你、尽量、
  需要注意的是、在这个过程中、以便于我们、进行、谢谢），并折叠重复标点；
  目标补充说明：子句抽取，上限 **220 runes**。
- 历史每一轮：按 `0.55 × rune 数` 得到预算（截断取整）做子句抽取；
  最近 2 轮对话原样保留（`kept_recent_verbatim`）。
- 子句切分保留分隔符（`。！？；，、：`、换行以及 ASCII `, . : ;`）；
  以目标文本中的 ASCII 关键词集合做相关性打分，按「分数升序 → 子句更长优先 →
  原始下标降序」排序，从最不相关的子句开始丢弃直到 rune 总量落入预算；
  第 0 条（通常是标题/编号前缀）始终保留；最后按原始顺序拼接。

## 目录结构

```
cmd/budget/main.go              CLI 入口（-input / -mock / -report-dir）
internal/model                  请求/响应领域类型与 InputAllowance
internal/token                  确定性 Token 估算器
internal/compress               子句切分、相关性抽取、目标收紧、预算比例
internal/mockresp               本地 mock 注册表（硬约束回执 + 完成响应）
internal/atomicfile             临时文件 + rename 原子写
internal/planner                三层账本、压缩编排、硬闸门、超限归因、报告 DTO
internal/report                 budget-report.json 与 go:embed 预算页渲染
internal/app                    用例装配、JSON 写回、中文 stdout 摘要
mock/constraint_responses.json  本地 mock 数据（7 条硬约束回执 + 成功 completion）
testdata/*.input.json           两个演示场景的原始请求
scripts/demo.sh                 端到端演示（成功 0 / 硬超限 2）
Makefile                        build / test / vet / fmt / demo / clean
artifacts/demo/                 演示产物：写回 JSON、stdout、两份报告与 HTML
```

## 构建、测试与演示

```bash
make test          # go test ./...
make vet           # go vet ./...
make build         # go build ./...
bash scripts/demo.sh
# 或：make demo
```

直接运行 CLI：

```bash
go run ./cmd/budget \
  -input testdata/context-fit.input.json \
  -mock mock/constraint_responses.json \
  -report-dir /tmp/fit-report
echo $?            # 成功场景为 0；硬超限场景为 2
```

`scripts/demo.sh` 不使用 `set -e`（硬超限场景预期退出码 2），会分别运行两个
场景、显式打印退出码，并把写回后的 JSON、`*-stdout.txt`、
`fit-report/` 与 `hard-report/` 产物保留在 `artifacts/demo/`。

## 演示结果

- `ctx-fit-002`（窗口 2560，输入预算 2176）：压缩前 2880 → 重估 1817，
  节省 1063，剩余 359，退出码 0，生成 `MOCK-COMP-FIT-002`。
- `ctx-hard-overflow-001`（窗口 2048，输入预算 1408）：4 条硬约束地板
  1660（含开销 32），缺口 252，在锁定层停止，退出码 2；来源按 Token 降序为
  HARD-01(505) / HARD-02(404) / HARD-03(361) / HARD-04(358)，
  `largest_source=HARD-01`，红色停止面板与 JSON 写回均包含完整归因。

`artifacts/demo/` 下的 8 个产物（两份写回 JSON、两份 stdout、两份
budget-report.json、两份 budget.html）由本实现确定性生成，与任务参考产物
逐字节一致；HTML 为内联样式的自包含页面，离线可直接打开。
