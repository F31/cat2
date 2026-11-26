# p7-registration-dual-path · 任务清单

## 1. 短信端口与适配器

- [x] 1.1 新增 `ports.SMS`（`SendCode`）与 `ports.SMSError{Code,Message,Retryable}`，业务错误不重试
- [x] 1.2 新增 `internal/adapters/sms/tencent.go`：SendSms 2021-01-11、TC3-HMAC-SHA256 签名、E.164 归一化、按号码状态判定成功
- [x] 1.3 错误分类：`InternalError/RequestLimitExceeded/5xx/429` 可重试；`AuthFailure/InvalidParameter/FailedOperation.*` 不可重试
- [x] 1.4 `sms.Disabled`（生产显式关闭时明确失败）
- [x] 1.5 单测：成功报文/签名稳定性/业务错误/系统错误/网络错误/号码归一化/缺配置
- [x] 1.6 模板多变量支持：按 `CATCUBE_SMS_TEMPLATE_PARAMS` 顺序组装（code=验证码、ttl=有效期分钟），适配已审核模板 2755965「验证码为 {1}，有效期 {2} 分钟」

## 2. 发送台账与补偿

- [x] 2.1 迁移 `idn_sms_message`（状态/尝试次数/供应商流水/错误码/退避时间/密文手机号/IP，索引 due/phone/ip）
- [x] 2.2 同事务写入验证码与台账（`CreateSMSCodeAndMessage`），旧码作废
- [x] 2.3 同步发送（2s 超时）→ 成功置已受理、可重试失败退避 5s/15s/45s、业务失败直接死信
- [x] 2.4 同号同场景 60s 去重；单号 10 条/日、单 IP 20 条/日（可配）
- [x] 2.5 `identity.sms_dispatch` 每 5s 补偿：`FOR UPDATE SKIP LOCKED` 领取、重发前轮换验证码（不落明文）
- [x] 2.6 指标 `catcube_sms_sent_total` / `failed_total` / `retry_total` / `dead_total`，死信触发 `sms_send_dead` 告警
- [x] 2.7 验证码不再写入日志

## 3. 注册语义与错误码

- [x] 3.1 `/auth/phone` 支持 `identity_type`（1 个人 / 2 组织），仅新用户生效
- [x] 3.2 错误码 `010009` 短信通道不可用（502）、`010010` 当日次数用尽（429），登记 `contracts/errors/README.md`
- [x] 3.3 限频/去重/通道失败分别映射到 `010006` / `010009` / `010010`

## 4. 装配与配置

- [x] 4.1 短信网关改为后台热配置（`ops` 模块注册 `sms.*` SettingsSchema）：供应商、签名、模板/变量顺序、每日限额、腾讯云凭据（敏感项脱敏、`ops:settings:set` 审计）
- [x] 4.2 新增 `sms.Router`：每次发送读取配置并热切换；`disabled` 返回 010009、`dev` 本地模拟、`tencent` 按配置构造客户端（配置指纹命中则复用）
- [x] 4.3 环境变量 `CATCUBE_SMS_*` 已移除（仅保留开发用 `CATCUBE_SMS_DEV_CODE`）；`docker-compose.single.yml` / `.env.single.example` 改为说明「在后台配置」
- [ ] 4.4 S1 编排统一 env_file 后复核短信配置（当前 S1 compose 仅透传少量变量）
- [ ] 4.5 预发环境在后台填入腾讯云凭据 + 签名 + 模板，真发 1 条核对 `SerialNo` 与文案（模板 2755965：{1}=验证码、{2}=有效期分钟）
- [x] 4.6 后台「短信网关」增加「发送测试短信」：`POST /api/admin/v1/sms/test`（`ops:settings:set` 权限、审计 `identity:sms:test`、手机号脱敏），前端输入号码真实发送 1 条并显示流水号/错误码

## 5. 小程序双路径

- [x] 5.1 登录页两个入口：微信手机号一键（主）/ 手机号验证码（次），共用协议勾选与身份选择
- [x] 5.2 新增 `pages/auth/phone`：号码校验、60s 倒计时、6 位输入、错误码提示
- [x] 5.3 微信一键失败（拒绝/频繁/其他）自动引导到验证码页，保留身份选择
- [x] 5.4 `api-client` 的 `smsLogin` 增加 `identityType` 参数

## 6. 契约与验证

- [x] 6.1 `mp.yaml` 的 `/auth/phone` 已补 `identity_type`；`mp.gen.go` 已用 `go tool oapi-codegen` 重生成；`schema.d.ts` 因本机 pnpm 依赖链接损坏（`@redocly/openapi-core` 无法解析）**手工按生成格式同步**，需在健康环境跑 `make gen` 复核无 drift
- [x] 6.2 `go build ./...`、`go vet`、`gofmt`、`go test ./internal/adapters/sms/... ./internal/modules/identity/...` 通过
- [x] 6.3 集成测试已编写：`TestIntegrationSMSRegisterMergesWithWeChat`（短信注册 → 重复发送去重 → 同号微信合并 + identity_type 落库），`go vet -tags=integration` 通过
- [ ] 6.4 在真实 PostgreSQL 执行 `go test -tags=integration ./internal/modules/identity/...`（本机无 PG）
