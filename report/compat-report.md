# 结构化输出契约发布前兼容性报告

- 生成时间(UTC): 2026-12-03 17:56:41
- 工具链: go1.24.4
- 兼容性执行: Go 1.24 standard library: encoding/json, html/template, net/http, sync, os
- 契约变更: `support-triage@1.0.0` → `support-triage@2.0.0`

## 1. 结论摘要

| 指标 | 数量 |
|---|---|
| 检测对象总数（提示词/调用方/解析器） | 10（3 / 4 / 3） |
| 原生兼容 v2 | 1 |
| 经字段映射适配器可兼容 | 7 |
| 必须升级（仍有失败字段） | 2 |
| 兼容性失败字段（legacy vs v2） | 112 条 / 14 个不同字段 |

## 2. 字段映射报告（v1 → v2）

| # | v1 字段 | v2 字段 | 转换 | 破坏性 | 说明 |
|---|---|---|---|---|---|
| 1 | `ticket_id` | `case_id` | rename | 是 | 字段更名，旧键在 v2 严格解码下为 unknown field |
| 2 | `category` | `issue_category` | rename | 是 | 字段更名；枚举仅新增 security/outage，旧值全部保留 |
| 3 | `priority` | `severity` | rename_enum_map | 是 | 更名且枚举整体替换为 P0-P3 代码 |
| 4 | `summary` | `summary` | identity | 否 |  |
| 5 | `sentiment` | `sentiment` | enum_map | 是 | 枚举值更名 |
| 6 | `confidence` | `confidence_score` | rename | 否 |  |
| 7 | `tags` | `labels` | rename | 否 |  |
| 8 | `assignee` | `owner.display_name` | string_to_owner | 是 | 字符串对象化为 owner；adapter 派生 owner.id=legacy:<name>，调用方需升级提供稳定 ID |
| 9 | `estimated_hours` | `estimate.value` | number_to_estimate | 否 |  |
| 10 | `metadata.language` | `locale` | lift | 是 | 嵌套字段提升为顶层必填项 |
| 11 | `metadata.channel` | `channel` | lift | 否 |  |
| 12 | `created_at` | `created_at` | identity | 否 |  |

## 3. 必填项变更

| 字段坐标 | v1 必填 | v2 必填 | 变更 | 映射目标 |
|---|---|---|---|---|
| `case_id` | 否 | 是 | added_required | — |
| `category` | 是 | 否 | removed_required | `issue_category` |
| `issue_category` | 否 | 是 | added_required | — |
| `locale` | 否 | 是 | added_required | — |
| `owner` | 否 | 是 | added_required | — |
| `priority` | 是 | 否 | removed_required | `severity` |
| `severity` | 否 | 是 | added_required | — |
| `summary` | 是 | 是 | unchanged | `summary` |
| `ticket_id` | 是 | 否 | removed_required | `case_id` |

## 4. 枚举变更

### `severity`

- v1 枚举: `low, medium, high, urgent`
- v2 枚举: `P0, P1, P2, P3, blocker`
- 新增: `P0, P1, P2, P3, blocker`
- 移除: `high, low, medium, urgent`
- 更名映射: `high`→`P1`, `low`→`P3`, `medium`→`P2`, `urgent`→`P0`

### `issue_category`

- v1 枚举: `billing, technical, account, other`
- v2 枚举: `billing, technical, account, other, security, outage`
- 新增: `outage, security`

### `sentiment`

- v1 枚举: `positive, neutral, negative`
- v2 枚举: `satisfied, neutral, frustrated`
- 新增: `frustrated, satisfied`
- 移除: `negative, positive`
- 更名映射: `negative`→`frustrated`, `positive`→`satisfied`

## 5. 各角色兼容性结论

| 类型 | ID | 名称 | 版本 | 目标契约 | 结论 | 原始失败字段数 |
|---|---|---|---|---|---|---|
| 提示词 | `prm-triage-en` | English Support Triage Prompt | 2.1.0 | `support-triage@1.0.0` | **映射后兼容** | 14 |
| 提示词 | `prm-triage-zh` | 中文客服分诊提示词 | 1.0.3 | `support-triage@1.0.0` | **映射后兼容** | 14 |
| 提示词 | `prm-triage-legacy` | Legacy Triage Prompt (2024 few-shot) | 0.4.1 | `support-triage@1.0.0` | **必须升级** | 9 |
| 调用方 | `caller-support-portal` | Support Portal BFF | 3.2.0 | `support-triage@1.0.0` | **映射后兼容** | 13 |
| 调用方 | `caller-mobile-ios` | Mobile iOS Client | 5.1.0 | `support-triage@1.0.0` | **必须升级** | 8 |
| 调用方 | `caller-zendesk-bridge` | Zendesk Bridge | 1.9.4 | `support-triage@1.0.0` | **映射后兼容** | 14 |
| 调用方 | `caller-analytics-v2` | Analytics Warehouse Sync | 2.0.0 | `support-triage@2.0.0` | **原生兼容** | 0 |
| 解析器 | `parser-go-triage` | Go Triage Parser | 1.8.2 | `support-triage@1.0.0` | **映射后兼容** | 14 |
| 解析器 | `parser-ts-triage` | TypeScript Triage Parser | 2.3.1 | `support-triage@1.0.0` | **映射后兼容** | 12 |
| 解析器 | `parser-py-triage` | Python Triage Parser | 0.6.0 | `support-triage@1.0.0` | **映射后兼容** | 14 |

## 6. 兼容性失败字段明细

| 角色 | 版本 | 字段路径 | 错误码 | 严重度 | 实际值 | 期望 | 映射可解 | 说明 |
|---|---|---|---|---|---|---|---|---|
| 提示词 prm-triage-en | 2.1.0 | `assignee` | `unknown_field` | blocking | `Alice Chen` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `category` | `unknown_field` | blocking | `billing` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `confidence` | `unknown_field` | blocking | `0.93` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `estimated_hours` | `unknown_field` | blocking | `1.5` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `metadata` | `unknown_field` | blocking | `map[channel:web language:en]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `priority` | `unknown_field` | blocking | `urgent` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `sentiment` | `enum_value_invalid` | blocking | `negative` | `satisfied \| neutral \| frustrated` | 是 | value "negative" is not in the contract enum |
| 提示词 prm-triage-en | 2.1.0 | `tags` | `unknown_field` | blocking | `[double-charge billing]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `ticket_id` | `unknown_field` | blocking | `TKT-20261120-0091` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-en | 2.1.0 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 提示词 prm-triage-en | 2.1.0 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 提示词 prm-triage-en | 2.1.0 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 提示词 prm-triage-en | 2.1.0 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 提示词 prm-triage-en | 2.1.0 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 提示词 prm-triage-zh | 1.0.3 | `assignee` | `unknown_field` | blocking | `王磊` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `category` | `unknown_field` | blocking | `technical` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `confidence` | `unknown_field` | blocking | `0.88` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `estimated_hours` | `unknown_field` | blocking | `3` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `metadata` | `unknown_field` | blocking | `map[channel:mobile language:zh]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `priority` | `unknown_field` | blocking | `high` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `sentiment` | `enum_value_invalid` | blocking | `negative` | `satisfied \| neutral \| frustrated` | 是 | value "negative" is not in the contract enum |
| 提示词 prm-triage-zh | 1.0.3 | `tags` | `unknown_field` | blocking | `[login white-screen]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `ticket_id` | `unknown_field` | blocking | `TKT-20261121-1042` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-zh | 1.0.3 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 提示词 prm-triage-zh | 1.0.3 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 提示词 prm-triage-zh | 1.0.3 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 提示词 prm-triage-zh | 1.0.3 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 提示词 prm-triage-zh | 1.0.3 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 提示词 prm-triage-legacy | 0.4.1 | `category` | `unknown_field` | blocking | `outage` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-legacy | 0.4.1 | `priority` | `unknown_field` | blocking | `critical` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-legacy | 0.4.1 | `sentiment` | `enum_value_invalid` | blocking | `angry` | `satisfied \| neutral \| frustrated` | 否 | value "angry" is not in the contract enum |
| 提示词 prm-triage-legacy | 0.4.1 | `ticket_id` | `unknown_field` | blocking | `TKT-20241201-0007` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 提示词 prm-triage-legacy | 0.4.1 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 否 | required field is absent or null |
| 提示词 prm-triage-legacy | 0.4.1 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 否 | required field is absent or null |
| 提示词 prm-triage-legacy | 0.4.1 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 否 | required field is absent or null |
| 提示词 prm-triage-legacy | 0.4.1 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 否 | required field is absent or null |
| 提示词 prm-triage-legacy | 0.4.1 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 否 | required field is absent or null |
| 调用方 caller-support-portal | 3.2.0 | `assignee` | `unknown_field` | blocking | `Bob Singh` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `category` | `unknown_field` | blocking | `account` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `confidence` | `unknown_field` | blocking | `0.77` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `estimated_hours` | `unknown_field` | blocking | `0.5` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `metadata` | `unknown_field` | blocking | `map[channel:email language:en]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `priority` | `unknown_field` | blocking | `medium` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `tags` | `unknown_field` | blocking | `[password-reset]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `ticket_id` | `unknown_field` | blocking | `TKT-20261122-0003` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-support-portal | 3.2.0 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 调用方 caller-support-portal | 3.2.0 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 调用方 caller-support-portal | 3.2.0 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 调用方 caller-support-portal | 3.2.0 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 调用方 caller-support-portal | 3.2.0 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 调用方 caller-mobile-ios | 5.1.0 | `category` | `unknown_field` | blocking | `technical` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-mobile-ios | 5.1.0 | `priority` | `unknown_field` | blocking | `low` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-mobile-ios | 5.1.0 | `ticket_id` | `unknown_field` | blocking | `TKT-20261123-2210` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 否 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-mobile-ios | 5.1.0 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 否 | required field is absent or null |
| 调用方 caller-mobile-ios | 5.1.0 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 否 | required field is absent or null |
| 调用方 caller-mobile-ios | 5.1.0 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 否 | required field is absent or null |
| 调用方 caller-mobile-ios | 5.1.0 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 否 | required field is absent or null |
| 调用方 caller-mobile-ios | 5.1.0 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 否 | required field is absent or null |
| 调用方 caller-zendesk-bridge | 1.9.4 | `assignee` | `unknown_field` | blocking | `Claire Dubois` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `category` | `unknown_field` | blocking | `billing` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `confidence` | `unknown_field` | blocking | `0.91` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `estimated_hours` | `unknown_field` | blocking | `4` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `metadata` | `unknown_field` | blocking | `map[channel:phone language:fr]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `priority` | `unknown_field` | blocking | `high` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `sentiment` | `enum_value_invalid` | blocking | `negative` | `satisfied \| neutral \| frustrated` | 是 | value "negative" is not in the contract enum |
| 调用方 caller-zendesk-bridge | 1.9.4 | `tags` | `unknown_field` | blocking | `[invoice enterprise]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `ticket_id` | `unknown_field` | blocking | `ZEN-88412` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 调用方 caller-zendesk-bridge | 1.9.4 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 调用方 caller-zendesk-bridge | 1.9.4 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 调用方 caller-zendesk-bridge | 1.9.4 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 调用方 caller-zendesk-bridge | 1.9.4 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 调用方 caller-zendesk-bridge | 1.9.4 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 解析器 parser-go-triage | 1.8.2 | `assignee` | `unknown_field` | blocking | `Dana Park` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `category` | `unknown_field` | blocking | `technical` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `confidence` | `unknown_field` | blocking | `0.95` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `estimated_hours` | `unknown_field` | blocking | `2` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `metadata` | `unknown_field` | blocking | `map[channel:phone language:en]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `priority` | `unknown_field` | blocking | `urgent` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `sentiment` | `enum_value_invalid` | blocking | `negative` | `satisfied \| neutral \| frustrated` | 是 | value "negative" is not in the contract enum |
| 解析器 parser-go-triage | 1.8.2 | `tags` | `unknown_field` | blocking | `[mq latency prod]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `ticket_id` | `unknown_field` | blocking | `TKT-20261201-0101` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-go-triage | 1.8.2 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-go-triage | 1.8.2 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 解析器 parser-go-triage | 1.8.2 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 解析器 parser-go-triage | 1.8.2 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-go-triage | 1.8.2 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 解析器 parser-ts-triage | 2.3.1 | `assignee` | `unknown_field` | blocking | `Lin Wei` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `category` | `unknown_field` | blocking | `other` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `confidence` | `unknown_field` | blocking | `0.64` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `metadata` | `unknown_field` | blocking | `map[channel:web language:zh]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `priority` | `unknown_field` | blocking | `medium` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `tags` | `unknown_field` | blocking | `[feature-question export]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `ticket_id` | `unknown_field` | blocking | `TKT-20261201-0102` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-ts-triage | 2.3.1 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-ts-triage | 2.3.1 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 解析器 parser-ts-triage | 2.3.1 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 解析器 parser-ts-triage | 2.3.1 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-ts-triage | 2.3.1 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |
| 解析器 parser-py-triage | 0.6.0 | `assignee` | `unknown_field` | blocking | `Marco Rossi` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `category` | `unknown_field` | blocking | `account` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `confidence` | `unknown_field` | blocking | `0.81` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `estimated_hours` | `unknown_field` | blocking | `6` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `metadata` | `unknown_field` | blocking | `map[channel:web language:it]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `priority` | `unknown_field` | blocking | `high` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `sentiment` | `enum_value_invalid` | blocking | `negative` | `satisfied \| neutral \| frustrated` | 是 | value "negative" is not in the contract enum |
| 解析器 parser-py-triage | 0.6.0 | `tags` | `unknown_field` | blocking | `[sso login]` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `ticket_id` | `unknown_field` | blocking | `TKT-20261201-0103` | `case_id, channel, confidence_score, created_at, estimate, issue_category, labels, locale, owner, sentiment, severity, summary` | 是 | field is not declared in target contract (renamed or removed?) |
| 解析器 parser-py-triage | 0.6.0 | `case_id` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-py-triage | 0.6.0 | `issue_category` | `missing_required` | blocking | `—` | `non-null string enum(billing\|technical\|account\|other\|security\|outage)` | 是 | required field is absent or null |
| 解析器 parser-py-triage | 0.6.0 | `severity` | `missing_required` | blocking | `—` | `non-null string enum(P0\|P1\|P2\|P3\|blocker)` | 是 | required field is absent or null |
| 解析器 parser-py-triage | 0.6.0 | `locale` | `missing_required` | blocking | `—` | `non-null string` | 是 | required field is absent or null |
| 解析器 parser-py-triage | 0.6.0 | `owner` | `missing_required` | blocking | `—` | `non-null object` | 是 | required field is absent or null |

## 7. 旧提示词 / 调用方 / 解析器版本清单

版本清单已写入 `artifacts/compat-versions.json`（同时输出 `report/compat-versions.json`）。

- 提示词: `prm-triage-en@2.1.0`；`prm-triage-zh@1.0.3`；`prm-triage-legacy@0.4.1`
- 调用方: `caller-support-portal@3.2.0`；`caller-mobile-ios@5.1.0`；`caller-zendesk-bridge@1.9.4`；`caller-analytics-v2@2.0.0`
- 解析器: `parser-go-triage@1.8.2`；`parser-ts-triage@2.3.1`；`parser-py-triage@0.6.0`
