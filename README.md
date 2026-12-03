# 工具授权服务（Go 1.24 标准库）

按 **用户 + 租户 + 动作** 拆分的工具凭据最小权限服务。所有工具调用在执行前检查：

1. 本地 mock 给出的最小 OAuth 范围；
2. 用户授权记录是否存在、是否匹配用户/租户/动作；
3. 关联 OAuth grant 是否有效、未过期、范围足够；
4. 凭据是否绑定到同一用户/租户/动作/提供方。

敏感凭据只存在于进程内 `Vault`，不会写入 JSON、不会出现在模型上下文、不会出现在工具结果或错误信息中。

## 快速开始

```bash
go test ./...
go run ./cmd/authzd -addr :8080 -data ./data -admin-token dev-admin-token
```

启动后会生成一个演示授权，终端只输出 `grant_id` 和授权页地址，不输出凭据：

```text
grant_id=grant_mail_send_u1_t1
authorization_page=/auth/authorize?grant_id=grant_mail_send_u1_t1
```

## 主要接口

```bash
# 本地 mock 最小权限建议
curl 'http://localhost:8080/v1/least-privilege?action=email.send'

# 模型上下文：只有授权元数据，没有 credential_ref / secret
curl 'http://localhost:8080/v1/context/grants?user_id=u1&tenant_id=t1'

# 调用前检查 OAuth 范围和用户授权，然后执行
curl -X POST http://localhost:8080/v1/tools/invoke \
  -H 'Content-Type: application/json' \
  -d '{"tenant_id":"t1","user_id":"u1","action":"email.send","grant_id":"grant_mail_send_u1_t1"}'

# 可核验授权页（含撤销按钮）
curl 'http://localhost:8080/auth/authorize?grant_id=grant_mail_send_u1_t1'

# 授权记录 + SHA-256 摘要
curl 'http://localhost:8080/auth/verify?grant_id=grant_mail_send_u1_t1'

# 管理员立即撤销
curl -X POST http://localhost:8080/v1/admin/revocations \
  -H 'Authorization: Bearer dev-admin-token' \
  -H 'Content-Type: application/json' \
  -d '{"grant_id":"grant_mail_send_u1_t1","reason":"security incident"}'
```

## 撤销语义

- 撤销在 `Store` 互斥锁内原子生效：先完成撤销的调用一定被阻断，先完成授权检查的调用视为已开始。
- 撤销同时标记用户授权和关联 OAuth grant，并写入不可变撤销记录。
- 新调用、新任务、尚未启动的任务步骤立即返回 `403 authorization_revoked`。
- 运行中的任务只允许**已经进入执行**的获批步骤完成；后续步骤被标记为 `blocked`。
- 授权页的自助撤销使用 HMAC 签名的短期 CSRF token，提交后 303 跳回授权页。

## JSON 持久化

所有授权状态原子写入 `<data>/state.json`（临时文件 + `fsync` + rename）：

```json
{
  "version": 1,
  "oauth_grants": [
    {"id": "oauth_mail_u1_t1", "provider": "mail",
     "scopes": ["mail.draft", "mail.send"], "status": "revoked"}
  ],
  "user_grants": [
    {"id": "grant_mail_send_u1_t1", "action": "email.send",
     "scopes": ["mail.send"], "credential_ref": "cred_...", "status": "revoked"}
  ],
  "revocations": [
    {"id": "rev_...", "grant_id": "...", "oauth_grant_id": "...",
     "scopes": ["mail.draft", "mail.send"], "reason": "...", "actor": "admin"}
  ]
}
```

`oauth_grants.scopes` 留存 OAuth 范围，`revocations.scopes` 留存撤销时的范围快照。
`credential_ref` 只是内存凭据的索引，不是凭据值；secret 从不写入该文件。

## 核验方式

`/auth/verify?grant_id=...` 返回 `verification_record` 和 `digest`。摘要算法为
`sha256(canonical-json)`：用 Go `encoding/json` 序列化该记录，scope 数组按字典序排序，
再计算 SHA-256。授权页展示同一摘要；可附加 `&digest=...` 让接口返回 `matches`。

## 安全边界

- `Vault` 只接受单一 `(user, tenant, action, provider)` 元组的凭据，禁止跨租户复用。
- 工具输出在返回前清洗 raw、JSON 转义和 Base64 形式的已知 secret。
- 工具执行错误在返回和审计日志前同样清洗。
- 管理接口使用 Bearer token；空 token 时管理员接口关闭。
- 授权页设置 CSP、`no-store`、`nosniff`、`DENY` 和 `no-referrer`。
- 任务规划只接受同一动作/同一 grant 的步骤，不能借助任务扩大范围。

## 测试覆盖

`go test -race ./...` 覆盖：范围上限校验、跨用户/租户拒绝、撤销后立即阻断、
撤销期间在途步骤完成但下一步阻断、JSON 重载后仍撤销、授权页摘要可复算、
管理员与页面自助撤销、模型上下文和工具输出不泄露 secret。
