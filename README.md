# 20261204

来源权威排序工具，仅依赖 Go 1.24 标准库实现。

## 功能

- 来源配置权威等级、适用范围（主题/语言/地区，支持 `*` 通配与 `global` 地区）与更新时间
- 排序按 `claim_key` 分组，保留全部冲突来源，而不是只取最高分
- 规则或来源等级变化后，只重算受影响的 `claim_key` 分组
- 管理员覆盖记录理由与有效期，写入 `artifacts/overrides.json`
- 结果输出冲突结果页（`artifacts/conflicts/<组ID>.json`），并显示权威规则版本
- 旧排序与权威样例由本地 mock 产出（`artifacts/mock/`）

## 用法

```sh
go build -o bin/ranker ./cmd/ranker

./bin/ranker mock        # 生成种子数据与本地 mock(旧排序、权威样例)
./bin/ranker rank        # 全量排序,输出 artifacts/current-ranking.json 与冲突页
./bin/ranker set-level -source go-blog -level 5   # 改来源等级并重算受影响结果
./bin/ranker bump-rule -notes "调整时效权重"       # 升级规则版本并重算全部
./bin/ranker override -claim-key release-status -claim "Go 1.24 已发布" \
  -reason "以官方博客公告为准" -admin alice -valid-days 14
./bin/ranker version     # 显示当前权威规则版本
```

## 打分公式

`有效得分 = 权威基数(25) × 权威等级 × 适用范围 × (0.7×时效 + 0.3×相关度)`

- 适用范围 = 命中维度数 / 3；主题不匹配时归零并排除
- 时效按半衰期 180 天指数衰减；时效低于 0.25 标记 `stale`
