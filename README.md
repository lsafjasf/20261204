# 多语言提示词上线质量评审服务

Go 1.24 纯标准库实现，为多语言提示词上线前提供固定测试集质量评审、术语冲突检测、
拒答差异分析和版本化配置清单管理。

## 能力

- 固定测试集按语言、地区、任务类型汇总通过率、术语冲突数和拒答差异率。
- 测试覆盖率由本服务（Go 标准库 `net/http`）直接接管，无外部依赖。
- 术语表、候选配置、评审报告、版本清单全部以 JSON 文件持久化。
- 缺少固定样本的语言标记为不可启用，且不会写入任何版本清单。
- 只有评审通过后才能生成带 SHA-256 校验和的版本化配置清单。
- 回退按单个语言生效，清单内其他语言保持不变。
- 评审页为静态页面，全部数据通过 HTTP 接口读取。
- 固定样本的基线/候选输出与拒答差异由本地确定性 mock 生成，不调用外部模型。

## 运行

```bash
go run ./cmd/review-server -addr :8080 -data ./data
```

首次启动会在数据目录写入种子数据：`samples.json`（固定测试集，`ko-KR` 故意无样本）、
`glossary.json`（术语与禁用词）、`candidate.json`（候选提示词配置）。

## 接口

- `GET  /api/samples` 固定测试集
- `GET  /api/glossary` 术语表与禁用词
- `GET  /api/candidate` 当前候选配置
- `POST /api/reviews` 运行评审（body 可传 `{}`，或自定义 `candidate`、`thresholds`）
- `GET  /api/reviews`、`GET  /api/reviews/{id}` 评审历史与详情
- `POST /api/reviews/{id}/manifest` 评审通过后生成版本化清单
- `GET  /api/manifests`、`GET  /api/manifests/{id}` 清单列表与详情（`current` 为最新）
- `POST /api/manifests/{id}/rollback`，body `{"locale":"zh-CN"}` 单语言回退
- `GET  /` 评审页

## 评审门禁

默认阈值（`internal/review/seed.go`）：

- 通过率 `minPassRate = 0.75`
- 拒答差异率上限 `maxRefusalDiffPct = 0.35`
- 术语冲突数上限 `maxTermConflicts = 3`

任一已覆盖语言或分组不达标，整批评审不通过且无法生成清单；无样本语言只拦截自身启用，
不影响其他语言评审。

## 测试

```bash
go test ./...
```

覆盖 mock 确定性、术语冲突扫描、拒答差异分类、覆盖率聚合、缺样本门禁、审批判定、
清单生成与单语言回退，以及完整 HTTP 链路。
