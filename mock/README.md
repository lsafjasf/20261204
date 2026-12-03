# 本地 Mock 数据

所有兼容性检测都在本地完成，不调用真实模型或网络。三个 JSON 文件模拟发布前必须盘点的三类旧角色，
每条记录都带 `version`（版本）、`target_contract`（绑定契约）和 `sample`（该角色产出/消费的旧契约文档）。

| 文件 | 角色 | 数量 | 说明 |
|---|---|---|---|
| `prompts.json` | 旧提示词 | 3 | `prm-triage-en@2.1.0`、`prm-triage-zh@1.0.3`、`prm-triage-legacy@0.4.1`；含提示词模板、声明字段与模型样例产出。legacy 样例故意使用 v1 枚举外的 `priority=critical`、`sentiment=angry` |
| `callers.json` | 调用方 | 4 | 三个 v1 调用方（Portal BFF `3.2.0`、iOS `5.1.0`、Zendesk Bridge `1.9.4`）+ 一个已升级 v2 的 Analytics Sync `2.0.0` 基线 |
| `parsers.json` | 解析器 | 3 | Go `1.8.2`、TypeScript `2.3.1`、Python `0.6.0` 解析器及其解析的原始模型输出 |

## Mock 如何产出差异与失败字段

1. `internal/mockdata` 加载上述文件为 `Actor` 列表，`sample` 以 `json.RawMessage` 原样交给校验器。
2. `internal/contract` 用 Go 1.24 标准库 `encoding/json` 解析样例并按 `contracts/triage-v2.json`
   做 schema 走查，聚合每个字段的失败（`unknown_field` / `missing_required` / `enum_value_invalid` /
   `type_mismatch` / `out_of_range`）；同时用 `DisallowUnknownFields` + 自定义枚举 `UnmarshalJSON`
   对 `contract.TriageV2` 做严格解码，保留标准库错误证据。
3. `internal/mapping` 按 `contracts/migration-mapping.json` 把旧样例改写为 v2 文档后复检，
   区分 `map_via_adapter`（映射可解）与 `must_upgrade`（仍有残留失败字段）。
4. 全部结果写入 `report/compat-report.json` 与 `report/migration.html` 的“兼容性失败字段”表。

新增 mock 角色只需在对应 JSON 的 `items` 中追加一条（含 `id/version/target_contract/sample`），
无需改代码；`go test ./...` 中的 `internal/compat` 测试锁定当前盘点结论（10 个对象：1 原生兼容、
7 映射后兼容、2 必须升级）。
