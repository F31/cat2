# ADR-005：JWT 签名私钥改为启动注入

- 状态：采纳
- 日期：2026-11-12
- 相关：`apps/server/internal/modules/identity/internal/app/token.go`、`internal/app/wire.go`、`deploy/compose`

## 背景

`NewTokenService()` 原先在进程内用 `rsa.GenerateKey` 生成密钥对。由此产生两个问题：

1. **多副本不可用**：S1 拓扑 `api×2` 下，A 实例签发的 Access Token 在 B 实例验签失败（约一半请求 401）。
2. **重启即失效**：单实例重启后所有 Access Token 立即不可用；虽然 Refresh Token 存库可续期，但小程序端未实现自动刷新，用户实际体验为被强制登出。

## 决策

- 新增启动配置 `CATCUBE_JWT_KEY`（PEM 内容）或 `CATCUBE_JWT_KEY_FILE`（文件路径，推荐），支持 PKCS#1 / PKCS#8 RSA 私钥，要求 ≥2048 位。
- 生产环境（`CATCUBE_ENV=production`）**未配置即拒绝启动**；开发环境允许为空，回退为临时密钥并保持原有可用性。
- 密钥文件挂载到 `deploy/compose/secrets/jwt_private_key.pem`，容器以 uid 65532 运行，文件 owner 需匹配。
- 生成方式写入部署文档；多副本共用同一把密钥。

## 影响

- 更换密钥会使全部 Access Token 失效：用户需重新登录一次（Refresh Token 仍在库中，接口层可续期）。
- 启动参数校验失败会阻止服务启动，避免“多副本能起但一半请求 401”的隐性故障。
- 未引入 JWT 轮换（kid/多密钥并存）：当前单密钥满足一期；若后续需要无感轮换，再增加 `kid` 与密钥集合。

## 备选方案

- 用非对称密钥但放在数据库：启动时依赖 DB 可用，且密钥易被导出，不如挂载文件。
- 继续使用进程内密钥并做 sticky session：无法覆盖重启/滚动发布，放弃。
