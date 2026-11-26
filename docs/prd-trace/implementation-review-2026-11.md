# 猫平方代码实现审视报告（2026-11-02）

> 范围：读《详细设计 v1.5》(2026-10-23)、《技术方案 v2.5》、`openspec/` 全部 7 个 change，并对 `apps/server`、`apps/miniapp`、`apps/admin-web`、`contracts/` 做静态审计 + 可执行项实跑。
> 口径：`✅ 已验证` / `◐ 部分` / `❌ 缺失` / `⚠️ 存疑未验证`。所有结论附证据路径；未实跑的项一律标 ⚠️。
> 本报告只做审视与任务准备，未改动任何业务代码。

## 1. 结论摘要

| 维度 | 评估 | 依据 |
| --- | --- | --- |
| 设计与实现对齐 | **高**（IA 层已对齐 v1.5） | 四 Tab + 发现双频道已落地；v1.5 只改导航，未动字段/状态/权限 |
| 一期功能完成度 | **85%–90%** | p1/p2/p3/p5 实质完成，p4 59/64，p6 代码项闭环 |
| 上线就绪度 | **◐ 约 70%** | 资金链路、实名、JWT 多副本、监控/压测/发版仍有硬缺口 |
| 工程质量 | **◐ 中上** | `go build`/`archcheck`/`logscan`/单测全绿；前端 i18n、lint 门禁、生成类型消费缺失 |
| 流程账目 | **需修正** | p0 未回填、p4 记 59/59 实为 59/64、10-18 后新功能无 OpenSpec 提案、`openspec/specs/` 不存在 |

一句话：**功能面基本齐了，问题集中在「上线最后一公里」和「规范债」，其中 5 个是 P0 级硬缺陷（资金/实名/多副本）。**

## 2. 设计基线（v1.5）

- v1.5 相对 v1.4 **只调整信息架构**：5 Tab → 4 Tab（发现 / 猫立方 / 消息 / 我的），发现为导航壳内含「广场 / 圈子」双频道，圈子不再单独占 Tab；新圈 7 天准入改为「仅可搜索，期满进圈子频道发现流」；行业保持两级（`prf`/`dict` 表结构未变）。
- 文档规模：469 段 / 99 表；9.3 待确认 22 条；附录 A–E 变更记录完整。
- 待回写项：PRD v2.5 的 5.2.2 / 5.12.4 / 附录 A.1 仍是 5 Tab 表述，设计文档明确要求出 **PRD v2.6** 只改导航归属。
- 9.3 中 #13（后台五角色）、#16（佣金）、#3（AI 纳入一期）在 `docs/prd-trace/pending-confirmations.md` 已记录**已确认**，但 **v1.5 正文 9.3 未回填**，属文档同步债。

## 3. 实现现状

### 3.1 后端（`apps/server`，不含 vendor）

| 指标 | 实测 |
| --- | --- |
| Go 文件 / 代码行 | 270 文件（internal+cmd+pkg）；约 5.8 万行 |
| 测试文件 | 69 个 `*_test.go` |
| 模块目录 | 16 个 + `shared/{dict,media}` + `entityref`（文档记 17 模块，命名口径差异，非缺失） |
| 路由 | 252 条 `module.Route{}`；按契约口径 mp 140 path / 162 op，admin 107 / 117 |
| 契约路径 | `mp.yaml` 137 path / 159 op；`admin.yaml` 105 / 115；`open.yaml` 不存在（一期无开放平台） |
| 表 | 模块迁移 82 表 + 内核 12 表 = 94（文档 99 表，差异为视图/预留表） |
| 迁移形式 | Go 字符串常量，**每模块一条 CRC32 内容哈希迁移**，按依赖拓扑排序，无逐版本与回滚 |

实跑（2026-11-02）：

- `go build ./...` ✅ 0 错（需把 `GOCACHE` 指到工作区，沙箱默认缓存目录不可写）
- `tools/archcheck`（依赖阶梯 / 表前缀 / infra 禁令 / bff 只读）✅ 全通过
- `tools/logscan`（日志敏感信息）✅ 通过
- `go test ./internal/modules/... ./internal/kernel/... ./internal/adapters/...` ✅ 全绿
- 集成测试 `-tags=integration` ⚠️ 需 PG，未跑

内核实况：Outbox（PG 表 + 2s relay + 幂等消费，17 订阅 / 61 发布）✅；状态机 16 个定义 ✅ 但 `onChange` 全为 nil；审计 74 个审计点、46 处写入 + 哈希链 ✅；微信支付 V3（验签 + AES-GCM）✅；微信内容安全 ✅；JWT RS256 ✅；AES-GCM + `phone_hmac` ✅。
**有代码但未接线**：`kernel/quota`、`kernel/scopedrepo`、`sensitive.Visible[T]`（全仓 0 业务引用）；`kernel/idempotency` 中间件无引用。

### 3.2 前端

| 应用 | 规模 | 状态 |
| --- | --- | --- |
| miniapp | 38 页 / 12 分包；TabBar 4 个 | 34 页接真实接口，**零 mock**；骨架/静态 4 页 |
| admin-web | 33 个 page 文件 / 32 条受保护路由 | 22 页真实接口 + 9 个薄壳（复用 SettingsCenter 等），**零假数据** |

- 契约生成是真的：`make gen` → `schema.d.ts`(137 paths) / `admin-schema.d.ts`(105) + Go stub；CI 有 `git diff` 漂移检查 ✅
- 但**生成类型基本没被消费**：`packages/api-client/src/index.ts` 1060 行手写 60 个 DTO，`paths`/`components` 仅 re-export；admin-web 只用类型、数据层自写 `fetch`（`api/admin.ts:24-37`）而绕过 `createClient`
- 5 个契约外端点：`admin/auth/password`、`admin/me`、`mp/dict/options`、`dict/subject-types`、`flags`
- 前端依赖当前**未安装完整**（`apps/*/node_modules` 下 react/antd 为空），`tsc` 报大量 `TS2307`；这是环境问题，**不是代码缺陷**，`make typecheck` 需先 `pnpm install` ⚠️

### 3.3 v1.5 变更落地核对

| v1.5 变更 | 状态 | 证据 |
| --- | --- | --- |
| 四 Tab（发现/猫立方/消息/我的） | ✅ | `apps/miniapp/src/app.config.ts:35-65` |
| 发现双频道「广场/圈子」 | ✅ | `pages/discover/index.tsx:90-166`，圈子委托 `CircleChannel` |
| 广场六类筛选 + 换一批 + 提示条 | ✅ | `discover/index.tsx:14-22,126-162` |
| 圈子 Tab 去「广场」子页 | ✅ | commit `c9bb1b4` |
| 行业两级 | ✅ | `dict` 两级种子 + `parent_code` |
| **新圈 7 天「仅可搜索」** | ◐ **只做了排序沉底** | `cir_circle.recommendable_at = now()+7d`（`store.go:138`）仅用于 `sort=recommend` 排序（`store.go:188`），默认排序与 `/circles/discover` 仍会返回新圈，未实现「不进发现流 / 仅可搜索」 |

## 4. 偏差与缺陷清单

### P0 — 上线阻断（资金 / 安全 / 多副本）

| # | 问题 | 证据 | 影响 |
| --- | --- | --- | --- |
| 1 | **JWT 密钥进程内随机生成**，注释写「生产经启动配置注入」但全仓无注入点、无 `CATCUBE_JWT_*` 配置 | `modules/identity/module.go:59` → `app/token.go:24`（`rsa.GenerateKey`）；`kernel/config/config.go` 无 JWT 项 | S1 `api×2` 下 A 实例签发的 token 在 B 实例验不过（约 50% 401）；单实例重启后全部 access token 失效 |
| 2 | **实名二要素恒用 DevClient**（仅格式校验即通过） | `app/wire.go:251`；`adapters/realname/dev.go` | 生产环境实名认证形同虚设，合规风险 |
| 3 | **分摊成团不入认筹者**：成团回调只把创建时的 `snapshot.member_ids` 加进立方，`pledged_count` 有、认筹者 ID 无 | `cube/internal/app/plans.go:237-274` | 付了钱的人拿不到共建成员身份，`cube.Plan` 却已开通 → 资损/客诉 |
| 4 | **未成团退款失败后不再重试**：先把组置 `Failed`，再逐笔退款，失败仅 `slog.Warn` 后 `continue` | `trade/internal/app/apportions.go:134-160` | 退款静默丢失，且组已终结无法被下次扫描捞回 |
| 5 | **微信退款「受理即成功」**：`Refund` 只调申请接口就返回 nil，无退款结果回调/查询 | `adapters/wechat/pay.go:341-354` | 微信侧退款失败时平台已记成功 → 对账差异 |
| 6 | **LLM 恒 DevClient**（返回模板） | `app/wire.go:300`；`adapters/llm/dev.go` | AI 四个场景打开开关后仍是假数据，与 ADR-003「经独立网关接入」不符 |

> 6 条中 1–5 为代码缺陷，可在无外部依赖下修复并有单测；6 需网关凭据，但「适配器 + 配置校验」可先落地。

### P1 — 规范与门禁（影响长期可维护性）

| # | 问题 | 证据 |
| --- | --- | --- |
| 7 | **i18n 完全缺失**：无 `locales/`、0 处 `t()`；硬编码中文约 668（miniapp）+ 961（admin）条，违反 `openspec/project.md:78-84` | `apps/miniapp/src/pages/**`、`apps/admin-web/src/pages/**`、`packages/policy-hints/src/index.ts` |
| 8 | **无 `MMNNNN` → 本地化文案映射**，前端直出后端中文 `message`（违反 project.md:81） | `packages/api-client/src/index.ts:622`、`apps/admin-web/src/api/admin.ts:15`、`pages/content/detail.tsx:141-208` |
| 9 | **lint 门禁空转**：全仓无 eslint 配置，两个 app 的 `lint` 脚本却调 `eslint`，且未声明依赖 | `apps/*/package.json`；`.eslintrc*` / `eslint.config.*` 0 命中 |
| 10 | `gen` 双轨：根 `package.json` 的 `gen` 仍是 `echo` 占位，真正管线在 Makefile | `package.json:7` vs `Makefile:5-15` |
| 11 | CI 只有 5 个 job，**无 integration job**；CI Go 1.25 与 `go.mod` 的 1.26.0 不一致 | `.github/workflows/ci.yml` |
| 12 | 生成代码未用：`internal/gen`（9.5k 行）无引用；api-client 手写 DTO 与 schema 有漂移风险 | `apps/server/internal/gen/`、`packages/api-client/src/index.ts` |
| 13 | Quota / ScopedRepo / Visible 死代码，限额规则散落在各模块 SQL（如 `circle/internal/infra/store.go:204-217`） | `kernel/quota`、`kernel/scopedrepo`、`kernel/sensitive` |
| 14 | 数据范围仅 2 处使用（`channel/module.go:469`、`ops/export.go:226`），多数 admin 列表未按区域过滤 | 同上 |
| 15 | 限流只覆盖后台登录/SMS，公开读接口无限流 | `internal/app/` |

### P2 — 功能收尾与工程债

| # | 问题 | 证据 |
| --- | --- | --- |
| 16 | 新圈 7 天准入只做排序沉底，未实现 v1.5 的「仅可搜索、不进发现流」 | `circle/internal/infra/store.go:188` |
| 17 | 4 个静态/骨架页：`settings/index`(28 行)、`settings/agreement`(36 行静态长文)、`home-circle`(9 行壳)、`channel/join`(40 行) | `apps/miniapp/src/pages/**` |
| 18 | 后台菜单兜底缺 6 条：`/dict`、`/exports`、`/governance`、`/ai-prompts`、`/badges`、`/users/:id/360` | `apps/admin-web/src/layout/AdminLayout.tsx:15-36` |
| 19 | channel / notice / ops 模块 **0 单测** | 模块目录 |
| 20 | 迁移无逐版本与回滚；`dict`/`sensitive` 种子只在 `catcube seed` CLI 导入，启动不自动 | `migrations.go`、`wire.go:1007-1019` |
| 21 | 分摊成团事件缺 `pledger_ids`，`pledged_count` 与成员表无对账 | 同 P0-3 |
| 22 | 前端无数据层（无 react-query/swr），每页 `useState+useEffect`，Dashboard 有 `.catch(() => undefined)` 静默吞错 | `apps/admin-web/src/pages/Dashboard.tsx:23,27` |
| 23 | `docs/prd-trace` 的 #12（认证展示位置）、#19（互相关注展示）、#22（广场混排圈卡片）仍 ◐ 未落地 | `pending-confirmations.md` |

## 5. OpenSpec 账目问题

| 项 | 实际 | 应修正为 |
| --- | --- | --- |
| p0-initiation | 1/31 勾选 | 外部事项确实未完，但 §4.2 已入库却未勾；需回填或明确「外部未启动」 |
| p4-channel-admin | 文档记 59/59 | tasks.md 另有 5 个 `◐`（3.2/3.5/3.6/3.7/3.10），实为 **59/64** |
| p1 §3.5 违规样例 | 已勾 | `tools/archcheck/main_test.go` 只有 SQL 前缀 3 例，阶梯/infra/bff 三类无 fixture |
| p6 §2.4 吞吐 18,483 条/秒 | 已勾 | 只有 `t.Logf`，无速率断言；本机无 PG，**不可复现** |
| p2 §10.1「5 Tab」 | 已勾 | 代码是 4 Tab（v1.5 后未回填） |
| p3 §9.1 `pages/cube/index` | 已勾 | 实际为 `pages/home-cube/index.tsx` |
| `openspec/specs/` | 不存在 | 7 个 change 从未归档，规格从未合并 |
| 10-18 ~ 10-24 新功能 | 无提案 | 产品库、圈子报名、四 Tab、组织会员、微信支付/内容安全异步回调、权限数据范围均**跳过 OpenSpec 流程**直接提交 |

## 6. 后续开发任务建议

### 泳道 A：上线就绪（P0，建议 2–3 周，可完全在仓库内闭环前 5 项）

1. **JWT 密钥可注入**：`CATCUBE_JWT_KEY`（PEM/hex）启动注入，生产缺失即启动失败；补跨实例验签集成测试。
2. **实名二要素生产适配器**：新增 `adapters/realname/<厂商>.go` + 端口契约套件；`wire.go` 按 `CATCUBE_REALNAME` 选择，生产禁止 DevClient（对齐现有 `CATCUBE_MODERATION` 模式）。
3. **分摊闭环**：`ApportionFormed` 事件带 `pledger_ids`；成团事务内加成员并校验；未成团退款改为「先退款后置 Failed」+ 失败重试队列（复用 Outbox 死信/告警）。
4. **退款结果对接**：微信退款回调 + 主动查询；`trd_refund` 增加 `notified_at`，状态以微信结果为准；对账脚本改为「平台 vs 微信账单」。
5. **LLM 网关适配器**：按 ADR-003 走标准 OpenAI 兼容协议 + 安全围栏；开关关闭时保持 `030001` 降级。
6. 外部项（需环境/账号）：监控栈接入、云 S1 压测归档、渗透测试、微信审核发版、短信通道。

### 泳道 B：规范债（P1，建议 2 周，与 A 并行）

7. **i18n 落地**：`apps/*/locales/zh-CN/*.json` + `t(key)`；先写提取脚本（AST 扫 JSX 文本/字符串），按「四 Tab + 登录 + 详情 + 后台高频页」分批迁移；CI 加硬编码扫描。
8. **错误码本地化**：生成 `MMNNNN → key` 映射（从 `contracts/errors/` + 后端码表），前端统一 `toMessage(code)`；后端 `writeErr` 不再下发用户文案。
9. **门禁修复**：补 eslint 配置与依赖、`make lint` 纳入前端；CI 增 integration job（service container PG）、Go 版本对齐；根 `package.json` 的 `gen` 改为调 Makefile 目标。
10. **契约收敛**：5 个契约外端点补进 yaml；admin-web 改用 `createClient`；逐步删除手写 DTO，改用 `schema.d.ts` 派生类型。
11. **内核接线**：把散落限额改为 `QuotaDef` 注册（先 circle/content 两处打样），`ScopedRepo` 在 admin 列表落地，补数据范围测试。

### 泳道 C：功能收尾（P2，按产品优先级排）

12. 新圈 7 天准入按 v1.5 修正（发现流过滤 + 搜索兜底 + 状态提示）。
13. 4 个静态页补全（设置页、协议页接口化、圈子频道首页收编、渠道加入页）。
14. 后台菜单兜底 6 条 + 菜单权限点校验。
15. channel / notice / ops 补单测（目标：每个至少 domain + 一个集成用例）。
16. #12 / #19 / #22 产品决策项落地（认证标识展示位、互关统计、广场混排圈卡片实验开关）。
17. PRD v2.6 回写（导航归属）+ 设计文档 9.3 回填已确认结论。

## 7. 建议的 OpenSpec 变更切分

| change-id | 内容 | 退出标准 |
| --- | --- | --- |
| `p7-launch-integrity` | 泳道 A 的 1–5（代码可闭环部分） | 5 条 P0 各有回归测试；`make test` + 集成测试全绿；S1 双副本登录不再 401 |
| `p8-i18n-and-gates` | 泳道 B 的 7–11 | `locales` 覆盖 Top 页面；CI 硬编码扫描通过；integration job 生效 |
| `p9-feature-closeout` | 泳道 C | v1.5 §6 新圈规则有测试；静态页清零；PRD v2.6 发布 |

前置：先把 p1–p6 归档进 `openspec/specs/`（按 AGENTS.md 约定），并把 10-18 后的功能补一份回溯提案，否则账目会继续失真。

## 8. 证据索引

- 设计：`docs/猫平方详细设计方案_v1.5.docx`（§5.16、附录 E、§8.4、§9.3）、`docs/猫平方_技术方案设计_v2.5.md`
- 账目：`openspec/changes/*/tasks.md`、`docs/prd-trace/{README,pending-confirmations,p6-exit-report,stage-delivery-report}.md`
- 后端：`apps/server/internal/app/wire.go`、`modules/{identity,verify,trade,cube}/…`、`kernel/{quota,scopedrepo,sensitive,eventbus,statemachine}`
- 前端：`apps/miniapp/src/app.config.ts`、`pages/discover/index.tsx`、`apps/admin-web/src/{api/admin.ts,layout/AdminLayout.tsx}`
- 门禁：`Makefile`、`.github/workflows/ci.yml`、`tools/{archcheck,logscan,loadtest}`

## 9. 修复进展（2026-11-12）

| 项 | 状态 | 证据 |
| --- | --- | --- |
| P0-1 JWT 私钥随机生成 | ✅ 已修复并上线 | `CATCUBE_JWT_KEY(_FILE)` 注入、生产强制校验、跨实例共享密钥测试；见 `docs/adr/ADR-005-jwt-key-injection.md` |
| P0-3 成团漏加认筹者 | ✅ 已修复并上线 | `trade.ApportionFormed` 增加 `pledger_ids`；cube 加「快照成员 + 认筹人 + 发起人」且不降级已有角色；见 `openspec/changes/p8-trade-integrity/` |
| P0-4 未成团退款失败无重试 | ✅ 已修复并上线 | 改为「退完才终结」，失败保留进行中由调度重试 |
| P0-5 微信退款受理即成功 | ✅ 已修复并上线 | 退款受理记「处理中」+ `QueryRefund` 立即确认 + `trade.refund_sync` 每 2 分钟兜底；只有 SUCCESS 才置成功 |
| P0-2 实名恒用 DevClient | ◐ 待修 | 需实名核验服务商凭据 |
| P0-6 LLM 恒 DevClient | ◐ 待修 | 需 AI 网关接入 |
| 短信注册双路径 | ✅ 已上线 | 后台热配置 + 发送台账/重试 + 后台「发送测试短信」；模板 2755965 真发成功 |
| 小程序切 bjmpf.com | ✅ 已构建待上传 | `apps/miniapp/dist` 已用新域名构建；微信后台需加服务器域名 |
