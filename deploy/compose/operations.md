# S1 运维要点（编排 docker-compose.s1.yml）

## 三层配置
| 层 | 载体 | 变更方式 | 示例 |
| --- | --- | --- | --- |
| 启动配置 | 环境变量（`CATCUBE_*`） | 重启生效 | `CATCUBE_ROLES`、`CATCUBE_REDIS_ADDR` |
| 业务配置 | `sys_settings` 表 | 后台改，热生效 | 限额、开关阈值 |
| 特性开关 | `sys_feature_flag` 表 | 后台改，热生效（灰度/回滚） | 新功能按用户/比例放量 |

## 定时任务运维

```bash
# 列出全部任务
docker compose --env-file deploy/compose/.env.single -f deploy/compose/docker-compose.single.yml \
  exec api catcube jobs
# 单跑一个任务（排障/补偿）
... exec api catcube jobs kernel.outbox_relay
# 顺序跑全部（谨慎，生产优先单跑）
... exec api catcube jobs all
```

## 健康检查
- `GET /healthz`：进程存活（负载存活探针）。
- `GET /readyz`：DB 可连且启动就绪（负载就绪探针；未就绪返回 503，不接流量）。

## 停机（先摘流量，再排空）
> 应用侧已实现优雅停机（`CATCUBE_DRAIN_SECONDS`，默认 5s）：收到 SIGTERM → `/readyz` 立即置 503（负载摘流量）→ 等待排空窗口 → `Shutdown` 等在途请求结束 → 退出。演练脚本：`deploy/scripts/drain-drill.sh`（实测：129 请求 0 个 5xx、观察到 80 次 503、5s 内优雅退出）。

1. 负载摘除 api 实例（`readyz` 由负载停止引流；`docker compose stop api` 前先下线）。
2. 等 api 在途请求结束（graceful，`CATCUBE_HTTP_ADDR` 服务端超时内）。
3. `docker compose stop worker`：worker/scheduler 处理完当前批次；多副本 Job 由 PG 咨询锁保证单活，重启后自动接管。
4. 最后停 db/redis（`stop` 而非 `down -v`，保留卷）。

## 统一存储配置（本地 / 阿里云 OSS / 腾讯云 COS）

后台路径：

```text
系统管理 → 系统配置 → 存储设置
```

支持：

- `local`：本地目录，默认 `/data/oss`（compose 持久卷 `ossdata`）
- `oss`：阿里云 OSS（Endpoint / Bucket / AK / SK / CDN）
- `cos`：腾讯云 COS（SecretId / SecretKey / Bucket / Region / 自定义域名）

保存后热加载，无需重启。页面提供：

- 当前存储方式、Bucket/Region/本地目录
- 连接测试（真实写入并删除 `.healthcheck` 临时对象）
- 平台文件数量/体积、有效引用文件、本地目录实际占用

本地目录切换前确认容器内路径可写；默认卷已按 `65532:65532` 初始化。若使用自定义目录，需保证 api 与 worker 两个容器挂载同一路径并有写权限。COS 建议使用子账号最小权限，SecretKey 只保存在 `sys_settings`，后台以掩码展示。

`scheduler` 角色在 api/worker 任一进程启动；多副本下通过 PG 咨询锁（`scheduler.NewRunner`）保证同一 Job 仅一个实例执行，无重复投递。

## 缓存
`CATCUBE_REDIS_ADDR` 配置后为 Redis 主缓存；连接失败自动回退进程内缓存（`adapters/redis.Fallback`，日志告警），业务不中断，Redis 恢复后自动切回。

## 云 S1 启动配置与生产前置

### 必需环境变量（api / worker 共用）

| 变量 | 说明 |
| --- | --- |
| `CATCUBE_DATABASE_URL` | 托管 PostgreSQL 16 连接串（含 `sslmode=require`）；迁移账号需 DDL 权限 |
| `CATCUBE_HTTP_ADDR` | api 监听地址（容器内 `:8080`） |
| `CATCUBE_ROLES` | api 实例 `api,admin`；worker 实例 `worker,scheduler` |
| `CATCUBE_REDIS_ADDR` / `CATCUBE_REDIS_PASSWORD` | Redis 7（S1 推荐主从/哨兵）；未配置回退进程内缓存 |
| `CATCUBE_WECHAT_APPID` / `CATCUBE_WECHAT_SECRET` | 小程序登录、手机号、小程序码；需配置服务器域名白名单 |
| `CATCUBE_WECHAT_PAY_*` | 微信支付 V3 商户号/证书序列号/APIv3Key/回调 URL；私钥与平台证书支持 `_FILE` 挂载；未配置回退开发态 |
| `CATCUBE_IDENTITY_ENC_KEY` / `CATCUBE_BLIND_KEY` | 32 字节 hex；必须由 KMS/密钥管理注入，丢失不可逆 |
| `CATCUBE_OSS_ENDPOINT` / `_BUCKET` / `CATCUBE_CDN_HOST` / `_AK` / `_SK` | 对象存储与 CDN 环境兜底；后台「系统配置 → 存储设置」优先 |
| `CATCUBE_MEDIA_LOCAL_PATH` | 本地目录兜底，默认 `/data/oss`（compose 已挂载 `ossdata`） |
| `CATCUBE_COS_*` | 腾讯云 COS 环境兜底；生产推荐直接在后台配置 SecretId/SecretKey |
| `CATCUBE_MODERATION` | 生产必须 `wechat`（文本同步 + 图片异步）；空/dev 会拒绝启动 |
| `CATCUBE_OTEL_*` | Collector 地址/采样；默认关闭 |
| `CATCUBE_DRAIN_SECONDS` | 优雅停机排空窗口（默认 5s） |
| `CATCUBE_ALERT_*` / `CATCUBE_CONTACT_DAILY_LIMIT` | 告警阈值与联系方式日限频 |
| `CATCUBE_MODERATION_CALLBACK_TOKEN` | 媒体异步机检回调 token（微信回调 URL 追加 `?token=`） |
| `notice.wechat_templates`（后台设置） | 订阅消息模板映射：`notice.code=wxTemplateID,...`；未配置时自动回退站内信 |
| `X-Review-Token`（请求头） | 退款/会员人工调整的双人复核令牌，必须是另一名具备对应权限的后台账号令牌 |

> 生产必须留空 `CATCUBE_SMS_DEV_CODE`；当前短信仅开发固定码，生产短信网关适配器待接入。

### 生产前置（代码侧未闭环）

| 能力 | 现状 | 云 S1 前需要 |
| --- | --- | --- |
| 微信支付 | ✅ V3 适配器已实现（JSAPI 下单/回调验签解密/退款）；生产未配置时自动禁用支付，开发/测试才回退 DevClient | 配置商户号、证书、APIv3Key、回调域名并完成真实小额验证 |
| 实名核验 | `internal/adapters/realname` 仅 DevClient | 第三方二要素供应商适配器与密钥 |
| 短信 | 仅 `CATCUBE_SMS_DEV_CODE` | 短信服务商适配器 + 模板报备 |
| 内容安全 | ✅ 微信文本机检 + 图片等异步检测回调（`MODERATION=wechat`，回调 `/api/mp/v1/moderation/notify`） | 配置微信内容安全权限、`MODERATION_CALLBACK_TOKEN`，并确保 media URL 公网可访问 |
| 对象存储 | ✅ 阿里云 OSS V1 + 腾讯云 COS q-sign + 本地目录统一适配；后台可切换、测试连接、查看平台文件用量 | 在「系统配置 → 存储设置」选择 COS，填写 Bucket/Region/SecretId/SecretKey，保存后测试并上传真实图片 |
| 小程序码 | `wechat.MiniProgramCode` 已实现 | 生产 appid/secret、页面路径白名单（圈名片依赖） |
