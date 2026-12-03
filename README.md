# promptdeploy — 提示词部署清单系统

用 **Go 1.24 标准库**（无任何第三方依赖）实现的提示词部署清单工具。一份清单同时记录
**模板、模型、工具、Schema、评测阈值和负责人**；发布与回滚引用同一个清单内容版本
（由清单内容哈希生成的 `manifestId` 标识），任何不一致都会阻止发布。

## 设计要点

- **单一清单版本**：`manifestId = sha256(apiVersion + kind + metadata + spec)`，
  发布与回滚的同一清单内容必然得到同一 ID，回执与历史都按该 ID 关联。
- **标准库校验**：`encoding/json` 解析、`crypto/sha256` 做模板/工具/Schema 哈希比对、
  `net/http` + `html/template` 提供部署页，全部为 Go 标准库。
- **依赖匹配走 JSON**：允许的模板、模型、工具、Schema 版本/哈希以及指标阈值边界，
  统一维护在 `configs/registry.json`；历史配置保存在 `deploy-store/history.json`。
- **不一致即阻止发布**：结构错误、注册表缺项、哈希不符、工具权限越界、模型参数越界、
  阈值超出注册表边界，以及本地 mock 回放未达标，任一成立即 `blocked`，退出码 `3`。
- **本地 mock 回放**：发布前用 `testdata/*.json` 的录制数据模拟评测，不调用任何真实
  模型/工具；模拟报告完整写入发布回执 `deploy-store/receipts/*.json` 并长期保留。
- **回滚安全**：回滚复用同一套校验与模拟闸门，且要求该清单 ID 曾有成功部署记录，
  只能回到已知良好版本。

## 目录结构

```
cmd/promptdeploy/          CLI 入口（validate / publish / rollback / history / serve）
internal/manifest/         清单类型、JSON 读写、聚合式校验、内容 ID
internal/store/            history.json 历史与 receipts 回执的 JSON 存储
internal/replay/           本地 mock 磁带回放与阈值判定
internal/deploy/           发布/回滚编排、闸门、回执生成
internal/web/              net/http 只读部署页
configs/registry.json      依赖与阈值注册表
configs/manifests/         部署清单（含一个故意不一致的反例）
assets/                    模板、Schema、工具描述文件（哈希登记到注册表）
testdata/                  mock 回放磁带（通过/失败各一份）
deploy-store/              运行后生成：history.json + receipts/（已 gitignore）
```

## 快速开始

```bash
go build -o bin/promptdeploy ./cmd/promptdeploy

# 1. 校验清单（结构 + 注册表依赖 + 文件哈希 + 阈值边界）
./bin/promptdeploy validate --manifest configs/manifests/support-reply-v2.1.0.json

# 2. 发布：先回放本地 mock，全部达标才放行，并保存发布回执
./bin/promptdeploy publish  --manifest configs/manifests/support-reply-v2.1.0.json \
                            --tape testdata/mock-tape.json --operator alice

# 3. 回滚：同一清单版本，且必须曾成功发布过
./bin/promptdeploy rollback --manifest configs/manifests/support-reply-v2.1.0.json \
                            --tape testdata/mock-tape.json --operator carol

# 4. 查看历史（可按 --manifest-id 过滤）
./bin/promptdeploy history

# 5. 只读部署页：清单列表、差异项、历史、回执 JSON
./bin/promptdeploy serve --addr :8080
```

## 退出码

- `0`：成功（校验通过 / 发布或回滚放行）
- `1`：运行错误（文件缺失、JSON 解析失败等）
- `2`：命令行参数错误
- `3`：部署被闸门阻止（清单不一致或 mock 评测未达标），回执仍会落盘

## 校验规则（摘要）

- `apiVersion`/`kind` 固定；名称、版本、负责人必填。
- 模板/Schema：必须存在于注册表、哈希与注册表一致、且磁盘文件实际哈希与清单一致。
- 模型：provider/name/version 必须在注册表内，参数不能超过模型声明的上限。
- 工具：版本与哈希必须匹配注册表，`scopes` 必须在允许范围内，禁止重复条目。
- 阈值：每个指标必须在注册表登记，`min`/`max` 二选一且落在注册表边界内。
- mock 磁带的目标模板、模型、必需工具与清单不符，或指标越界，均判定模拟失败。
