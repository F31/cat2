# p7-registration-dual-path · 首次注册双路径（微信手机号 / 短信验证码）

## Why

- 首次注册当前只有「微信手机号一键」一条路：用户拒绝授权、微信侧频繁/额度受限、或主体资质不支持时无法注册。
- 短信通道为空转实现：`identity.Deps.Notify` 从未注入，`/auth/phone/code` 返回成功但验证码只写日志，生产不可用。
- 发送链路无台账、无去重、无限频、无补偿：接入真实网关后会出现「码没发但显示成功」「重复计费」「被刷成本」。
- 腾讯云 SendSms（2021-01-11）已申请，具备落地条件。

## What Changes

- 新增 `ports.SMS` 端口与腾讯云适配器（TC3-HMAC-SHA256 签名、SendSms、错误分类）。
- `identity` 新增 `idn_sms_message` 发送台账：验证码与台账同事务落库 → 同步发送（2s 超时）→ 失败退避重试 → 死信告警；`identity.sms_dispatch` 补偿任务（scheduler 单活 + `FOR UPDATE SKIP LOCKED`）。
- 同号 60s 去重、单号/单 IP 日限额、验证码不入日志。
- 短信注册支持 `identity_type`（个人/组织），与微信路径一致。
- 新增错误码 `010009`（通道不可用）、`010010`（当日次数用尽）。
- 小程序登录页提供双入口，并新增手机号验证码页；微信一键失败自动引导到验证码路径。

## Impact

- 受影响 capabilities：`identity`（注册/登录/验证码）、`platform-kernel`（SMS 端口与适配器装配）、`miniapp`（登录注册 UI）。
- 受影响代码：`internal/ports`、`internal/adapters/sms`、`internal/kernel/config`、`internal/app/wire.go`、`internal/modules/identity/**`、`apps/miniapp/src/pages/auth/**`、`packages/api-client`。
- 数据：新增表 `idn_sms_message`（idn_ 前缀，identity 归属）；无破坏性迁移。
- 配置：短信网关**全部改为后台「系统设置 → 短信网关」热配置**（`settings.Schema`，敏感项脱敏），不再依赖环境变量：
  - `sms.provider`（disabled/dev/tencent）、`sms.sign`
  - `sms.template.login`（默认 2755965）、`sms.template.params`（默认 `code,ttl`）
  - `sms.daily_limit.phone` / `sms.daily_limit.ip`
  - `sms.tencent.secret_id` / `secret_key`（敏感）、`sdk_app_id`、`region`、`endpoint`
  - 运行时由 `sms.Router` 每次发送读取配置并热切换供应商；新增供应商只需扩展 Router 分支。
- 契约：`/auth/phone` 新增可选 `identity_type`（处理端已接受）；`mp.yaml` 与生成物 `mp.gen.go` / `schema.d.ts` 待在具备生成工具的环境补 `make gen`。
