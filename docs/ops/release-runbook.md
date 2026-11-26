# 发布手册（runbook）

> 适用：本仓库后端 + 小程序的一次常规发布。目标是把「生成契约 → 类型检查 → 构建 → 冒烟 → 上传发版」压成一条命令，人工只剩微信开发者工具上传与后台提审。
> 关联：`deploy/compose/operations.md`（停机/排空）、`docs/ops/launch-checklist.md`（上线总检查）、`docs/ops/gray-release-plan.md`（灰度）。

## 0. 一次性前置

| 项 | 要求 |
| --- | --- |
| Node | ≥ 18（仓库脚本与 Taro 3.6 要求） |
| pnpm | 通过 corepack 提供即可：`corepack pnpm --version` |
| Go | ≥ 1.24（`make gen` 用 `go tool oapi-codegen`） |
| 依赖 | 仓库根执行过 `make install`（= `corepack pnpm install`），`node_modules` 存在 |
| 小程序后台 | `bjmpf.com` 已加入 **downloadFile 合法域名**（图片缩略图）；「麦克风」隐私声明已生效；同声传译插件已添加（如启用语音） |

## 1. 一键执行

```bash
# 全流程：契约生成 → 类型检查 → 构建
make release

# 等价写法（Windows 没有 make 时）
node scripts/release.mjs

# 构建后顺带冒烟（只读：/readyz、/users/me、/feed）
node scripts/release.mjs --smoke https://bjmpf.com --token "$TOKEN"

# 只做检查/构建，不动契约
node scripts/release.mjs --skip-gen --smoke http://127.0.0.1:8080
```

| 参数 | 作用 |
| --- | --- |
| `--skip-gen` | 跳过契约生成（本次没改 OpenAPI 时用） |
| `--skip-typecheck` | 跳过类型检查（不建议） |
| `--skip-build` | 只生成 + 检查，不构建 |
| `--smoke <baseUrl>` | 构建后对指定后端做只读冒烟 |
| `--token <token>` | 冒烟时额外校验 `/users/me` 与 `/feed` |
| `--dry-run` | 只打印将执行的命令 |

脚本失败即停（非 0 退出），不会在检查未过时继续构建。

## 2. 分步手册

### 2.1 契约生成

```bash
make gen
git status --short packages/api-client/src packages/domain-types/src apps/server/internal/gen
```

生成物必须一起提交，否则 CI 的契约一致性检查会红。若本次只改后端实现、没动 `contracts/openapi`，可 `--skip-gen`。

### 2.2 后端

```bash
cd apps/server && go build ./... && go vet -tags=integration ./...
# 单机 compose（按实际文件调整）
docker compose --env-file deploy/compose/.env.single \
  -f deploy/compose/docker-compose.single.yml up -d --build api worker
docker compose --env-file deploy/compose/.env.single \
  -f deploy/compose/docker-compose.single.yml ps
```

- 启动时自动跑模块迁移（新增表/列均是 `IF NOT EXISTS`，可重复执行）。
- 重启会走优雅停机（`CATCUBE_DRAIN_SECONDS`，默认 5s）；多副本请逐台滚动，先摘流量。
- 冒烟：

```bash
curl -s https://bjmpf.com/readyz
curl -s https://bjmpf.com/api/mp/v1/users/me -H "Authorization: Bearer $TOKEN" | jq '{id,nickname,phone_masked}'
curl -s "https://bjmpf.com/api/mp/v1/feed?limit=5" -H "Authorization: Bearer $TOKEN" | jq '[.data.items[].type]'
```

### 2.3 小程序

```bash
make install        # 首次或依赖变更后
make typecheck
corepack pnpm --filter @catcube/miniapp build:weapp   # 产物 apps/miniapp/dist
```

人工步骤（不可自动化）：

1. 微信开发者工具导入 `apps/miniapp/dist` → 上传（版本号按 `x.y.z`，备注写清本次变更）。
2. 小程序后台 → 版本管理 → 提交审核（备注：语音仅转文字不存录音；图片走签名 URL）。
3. 审核通过 → 发布（可先「分阶段发布」给内部体验成员）。

### 2.3.1 自动上传（可选，miniprogram-ci）

上传这一步可以脚本化；**提交审核与发布仍必须在公众平台后台人工完成**。

一次性准备（小程序管理员）：

1. 后台「开发管理 → 开发设置 → 小程序代码上传」生成并下载上传密钥 `private.<appid>.key`；
2. 同页配置 IP 白名单（CI 出口 IP；GitHub 托管 runner 出口不固定，需评估风险或改用固定出口）；
3. 安装 SDK：`corepack pnpm add -D -w miniprogram-ci`（更新 lockfile，提交）。

执行：

```bash
make release                       # 先构建，确保 dist 是最新（脚本会提示 src 比 dist 新）
WX_PRIVATE_KEY_PATH=/secure/private.wx....key \
  make upload-weapp VERSION=1.2.3 DESC="反馈语音+缩略图"
# 或
WX_PRIVATE_KEY_PATH=... node scripts/upload-weapp.mjs --version 1.2.3 --desc "..." --dry-run
```

脚本会从 `apps/miniapp/dist/project.config.json` 自动读 AppID（也可 `WX_APPID` / `--appid` 覆盖），
用 `miniprogram-ci` 上传为体验版；`--dry-run` 只校验参数与产物。

## 3. 本次发布包含的改动（2026-11-17 批次）

**后端**

- `PUT /api/mp/v1/users/me` 改昵称；`GET /users/me` 增加 `phone_masked`。
- 注册不再写死昵称/姓名「猫平方用户」。
- 广场「全部」= 候选 + 已审核内容混排（登录前后一致）。
- 内容类目直读投影（审核通过即出现），`Search` 支持 offset。
- `GET /media/{id}` + `/media/{id}/raw`（HMAC 签名 URL，供 `<Image>` 加载）。
- 名片 `avatar_file_id` / `qualification_file_ids` 兼容字符串 ID（修复保存失败）。
- 认证缺目标组织返回 `100011` 可读文案；猫立方区分「猫蜜未实名」`130015`。

**小程序**

- 「我的」显示 姓名 / 昵称（可改）/ 掩码手机号；`me.user_id` → `me.id`。
- 反馈列表与上传组件显示缩略图，点击看大图。
- 反馈语音输入（开关 `ai.voice` 控制，默认关）。
- 广场登录后可见已审核内容。

## 4. 验收清单

| # | 场景 | 期望 |
| --- | --- | --- |
| 1 | 我的 | 三行信息正确；改昵称即时生效；不再显示「猫平方用户」 |
| 2 | 广场（登录/游客） | 都能看到已审核内容；「项目/产品/会议/活动」tab 有数据 |
| 3 | 换一批 | 不重复、不空转 |
| 4 | 反馈 | 列表缩略图、上传即预览、点击大图 |
| 5 | 名片保存 | 设置头像后可保存 |
| 6 | 个人企业身份 | 缺目标组织提示「请填写目标企业/组织账号 ID」 |
| 7 | 猫立方 | 猫蜜未实名提示让对方实名，不再跳本人实名页 |
| 8 | 语音（若开） | 按住说话出字、上滑取消、60s 自动结束、关闭开关入口消失 |

## 5. 回滚

| 层 | 手段 | 影响面 |
| --- | --- | --- |
| 语音输入 | 后台关 `ai.voice` | 秒级，无需发版 |
| 广场混排 | 回滚后端镜像（上一 tag） | 需重启 |
| 小程序 | 后台「版本回退」到上一线上版本 | 需审核/发布流程 |
| 数据 | 本次无破坏性 schema 变更；新列/新表可保留 | — |

## 6. 常见问题

- **`spawn EPERM` / `Access is denied`**：运行环境限制了子进程或工作区写入。改用普通终端（非受限沙箱）或在 CI 里跑 `make release`。
- **开发者工具报「插件未找到」**：小程序后台未添加同声传译插件，或 `app.config.ts` 的 `plugins` 注释未按版本打开。
- **图片空白**：`bjmpf.com` 未加入 downloadFile 合法域名；或签名 URL 过期（前端会自动重新申请）。
- **生成物与 CI 不一致**：本地没跑 `make gen` 就提交了 `contracts/openapi` 改动。
