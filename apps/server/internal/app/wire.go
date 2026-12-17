// Package app 装配根：唯一同时 import 所有模块与适配器的地方。
// 读配置 → 选适配器 → 装载模块；S0→S1→S2 的差别只在这里与配置。
package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"catcube/internal/adapters/llm"
	"catcube/internal/adapters/local"
	"catcube/internal/adapters/moderation"
	"catcube/internal/adapters/ocr"
	"catcube/internal/adapters/pay"
	"catcube/internal/adapters/pg"
	"catcube/internal/adapters/realname"
	"catcube/internal/adapters/redis"
	"catcube/internal/adapters/sms"
	"catcube/internal/adapters/wechat"
	"catcube/internal/bff"
	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/config"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/deactguard"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/featureflag"
	"catcube/internal/kernel/httpx"
	"catcube/internal/kernel/menu"
	"catcube/internal/kernel/migrate"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/netutil"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/pagination"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/ratelimit"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/scheduler"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	"catcube/internal/kernel/statemachine"
	"catcube/internal/modules/ai"
	"catcube/internal/modules/channel"
	"catcube/internal/modules/circle"
	"catcube/internal/modules/content"
	contentcontract "catcube/internal/modules/content/contract"
	"catcube/internal/modules/cube"
	"catcube/internal/modules/discovery"
	"catcube/internal/modules/identity"
	"catcube/internal/modules/membership"
	"catcube/internal/modules/msg"
	"catcube/internal/modules/notice"
	"catcube/internal/modules/ops"
	"catcube/internal/modules/profile"
	"catcube/internal/modules/social"
	"catcube/internal/modules/trade"
	"catcube/internal/modules/trust"
	"catcube/internal/modules/verify"
	"catcube/internal/ports"
	"catcube/internal/shared/blobstore"
	"catcube/internal/shared/dict"
	"catcube/internal/shared/entityref"
	"catcube/internal/shared/media"
	"catcube/pkg/ids"
)

// decodeHexKey 解析 hex 密钥；未配置时使用开发派生密钥并告警（生产必须配置）。
func validHex32(hexKey string) bool {
	if len(hexKey) != 64 {
		return false
	}
	b, err := hex.DecodeString(hexKey)
	return err == nil && len(b) == 32
}

func decodeHexKey(hexKey, devSeed string) []byte {
	if hexKey != "" {
		if b, err := hex.DecodeString(hexKey); err == nil && len(b) == 32 {
			return b
		}
		slog.Warn("密钥格式非法（需 64 位十六进制），已回退开发密钥")
	} else {
		slog.Warn("未配置密钥，使用开发派生密钥（不可用于生产）")
	}
	sum := sha256.Sum256([]byte(devSeed))
	return sum[:]
}

// App 装配结果。
type App struct {
	Config  config.Config
	Pool    *db.Pool
	Bus     *eventbus.Bus
	Policy  *policy.Engine
	Modules []module.Module
	Mux     *http.ServeMux
	Sched   *scheduler.Runner
	Cache   ports.Cache              // 缓存（Redis 主备或进程内），供降级观测与测试
	AlertTh eventbus.AlertThresholds // Outbox 告警阈值（测试/看板）
	// StateMachines 全模块注册的状态机（表驱动自检，p1 §13.2）
	StateMachines []statemachine.Def
	// AuditPoints 全模块声明的审计点（敏感动词路由覆盖校验，p4 §5.3）
	AuditPoints []audit.Point
	// Audit 审计写入器（测试/治理工具复用）
	Audit *audit.Recorder
	// RBAC 后台角色权限（p4 §3，ADR-002）
	RBAC  *rbac.Store
	ready atomic.Bool // 就绪（停机时置 false，负载探针据此摘流量）
}

// Wire 装配。
func Wire(ctx context.Context, cfg config.Config) (*App, error) {
	if cfg.IsProduction() {
		if cfg.DevSMSCode != "" {
			return nil, fmt.Errorf("生产环境禁止配置 CATCUBE_SMS_DEV_CODE")
		}
		if !validHex32(cfg.IdentityEncKey) || !validHex32(cfg.BlindKey) {
			return nil, fmt.Errorf("生产环境必须配置 32 字节 hex 的 CATCUBE_IDENTITY_ENC_KEY/CATCUBE_BLIND_KEY")
		}
		if cfg.Moderation != "wechat" {
			return nil, fmt.Errorf("生产环境必须配置 CATCUBE_MODERATION=wechat（禁止空/开发态内容安全）")
		}
		if cfg.PayDev {
			return nil, fmt.Errorf("生产环境禁止 CATCUBE_PAY_DEV=1（开发态模拟支付）")
		}
		if cfg.AllowTestMode {
			return nil, fmt.Errorf("生产环境禁止 CATCUBE_ALLOW_TEST_MODE=1（会员免支付测试模式）")
		}
		if !cfg.RealnameManualReview {
			return nil, fmt.Errorf("生产环境必须开启实名人工审核（CATCUBE_REALNAME_MANUAL_REVIEW=true）")
		}
	}
	// 连接池与连接级超时：pgx 默认只有 max(4, NumCPU) 条连接且无语句超时，
	// 首屏聚合 + 后台鉴权会迅速排队；慢 SQL 也会长期占住连接。
	pool, err := db.Connect(ctx, cfg.DatabaseURL,
		db.WithPoolSize(int32(cfg.DBMaxConns), int32(cfg.DBMinConns)),
		db.WithConnLifetime(cfg.DBConnMaxLife, cfg.DBConnMaxIdle),
		db.WithStatementTimeout(cfg.DBStatementLimit),
		db.WithIdleTxTimeout(cfg.DBIdleTxLimit),
		db.WithLockTimeout(cfg.DBLockLimit),
	)
	if err != nil {
		return nil, err
	}

	// 客户端 IP 解析：只有来自回环/可信反代的请求才采信 X-Real-IP。
	// 未配置 CATCUBE_TRUSTED_PROXIES 时仅信任回环（容器部署需显式配置反代网段）。
	if err := netutil.Configure(cfg.TrustedProxies); err != nil {
		return nil, err
	}
	slog.Info("客户端 IP 解析策略", "trusted_proxies", netutil.TrustedProxies(), "loopback_always_trusted", true)

	// 雪花 ID 节点号：显式配置优先，否则按主机名稳定派生。
	// 多副本必须落在不同 node，否则同毫秒会生成相同 ID 造成主键冲突。
	nodeID, nodeSource := cfg.NodeID, "env:CATCUBE_NODE_ID"
	if nodeID <= 0 {
		nodeID = ids.NodeFromHostname()
		nodeSource = "hostname"
	}
	if nodeID > ids.MaxNode {
		return nil, fmt.Errorf("CATCUBE_NODE_ID 必须在 0..%d（当前 %d）", ids.MaxNode, nodeID)
	}
	ids.SetNode(nodeID)
	slog.Info("雪花 ID 节点号", "node_id", ids.Node(), "source", nodeSource)

	// 适配器选择（S0：pg 队列/搜索、local 缓存、wechat 登录骨架、oss 占位）
	queue := pg.NewQueue(pool)
	_ = queue
	// 缓存：配 Redis 时主备（Redis 失败回退进程内，p6 §4.4）；否则纯进程内（S0）
	memCache := local.NewCache()
	var cache ports.Cache = memCache
	// 限流计数后端：配置 Redis 时跨副本共享，否则 nil（纯进程内）
	var limitBackend ratelimit.Backend
	if cfg.RedisAddr != "" {
		// 连接池：单连接 + 全局锁会让所有缓存命令串行，Redis 抖动时还会持锁数秒
		rc := redis.NewPool(cfg.RedisAddr, cfg.RedisPassword, redis.Options{
			PoolSize:  int(cfg.RedisPoolSize),
			OpTimeout: cfg.RedisOpTimeout,
		})
		_ = rc.Ping(ctx) // 启动探测，失败即降级（不阻断启动）
		slog.Info("Redis 缓存启用", "addr", cfg.RedisAddr, "pool", rc.PoolSize(), "op_timeout", cfg.RedisOpTimeout)
		cache = redis.NewFallback(rc, memCache, func(err error) {
			slog.Warn("缓存降级至进程内", "err", err)
		})
		limitBackend = rc
	}
	// 敏感数据密钥：生产必配（缺失时开发态告警并使用派生密钥）
	encKey := decodeHexKey(cfg.IdentityEncKey, "catcube-dev-enc-key-32bytes!!")
	blindKey := decodeHexKey(cfg.BlindKey, "catcube-dev-blind-key-32bytes")
	encryptor, err := sensitive.NewEncryptor(encKey)
	if err != nil {
		return nil, err
	}

	// 内核机制
	outbox := pg.NewOutbox(pool)
	bus := eventbus.NewBus(outbox, pg.NewProcessed(pool))
	policyEngine := policy.NewEngine()
	auditStore := pg.NewAudit(pool)
	audit.SetMetrics(obs.Default())
	auditRec := audit.NewRecorder(auditStore)

	// 微信：配了 appid/secret 走真实接口，否则开发态假实现（登录链路可端到端跑通）
	settingsReg := settings.NewRegistry(pg.NewSettings(pool))
	// 双人复核清单来源（p4 §3.12）：从 settings 读取 `policy.dual_control`
	policyEngine.SetDualControlSource(func(ctx context.Context) (string, bool) {
		v, err := settingsReg.Get(ctx, 1, "policy.dual_control")
		if err != nil {
			return "", false
		}
		return v, true
	})
	// JWT 签名私钥：生产必须显式注入同一把密钥（多副本验签/重启不失效）
	if cfg.IsProduction() && strings.TrimSpace(cfg.JWTPrivateKey) == "" {
		return nil, fmt.Errorf("生产必须配置 CATCUBE_JWT_KEY 或 CATCUBE_JWT_KEY_FILE（RSA 私钥 PEM）")
	}
	// 实体解析注册表：跨模块只读引用（审核对象标题、用户昵称等）统一经此解析，避免直查对方表。
	entityReg := entityref.NewRegistry()
	// 注销守卫注册表：业务模块（如 cube）在装配期注册"有资产则不允许注销"的检查，
	// identity(R0) 在注销流程里回调，不再直接读上层模块的表。
	deactGuards := deactguard.NewRegistry()
	identityDeps := identity.Deps{
		Pool: pool, Bus: bus, Encryptor: encryptor, BlindKey: blindKey, DevSMSCode: cfg.DevSMSCode,
		JWTKey: []byte(cfg.JWTPrivateKey),
		Audit:  auditRec, Settings: settingsReg, Entities: entityReg, Guards: deactGuards,
		// 短信通道按后台「系统设置 → 短信网关」热配置选择（Router 每次发送时读取，可热切换/新增供应商）
		SMS: sms.NewRouter(settingsReg),
	}
	// 小程序接入信息优先从后台「小程序设置」读取（super admin 可改，热生效）；
	// 未配置时回退环境变量，仍为空则使用开发态实现。
	wechatClient := wechat.NewDynamicClient(settingsReg, cfg.WeChatAppID, cfg.WeChatAppSecret)
	notifyClient := wechat.NewNotifyClient(wechatClient.AccessToken)
	identityDeps.WeChat = wechatClient
	identityDeps.PhoneCode = wechatClient
	var miniCoder ports.MiniProgramCoder = wechatClient
	// 统一存储：有显式 OSS 环境时默认 OSS，否则使用本地持久卷；后台「系统配置 → 存储设置」可覆盖。
	defaultProvider := "local"
	if strings.TrimSpace(cfg.OSSEndpoint) != "" {
		defaultProvider = "oss"
	}
	storage := blobstore.New(settingsReg, blobstore.Options{
		DefaultProvider: defaultProvider,
		LocalPath:       cfg.MediaLocalPath,
		PublicBase:      cfg.PublicBaseURL,
		OSSEndpoint:     cfg.OSSEndpoint,
		OSSBucket:       cfg.OSSBucket,
		OSS_AK:          cfg.OSSAK,
		OSS_SK:          cfg.OSSSK,
		OSSCDNHost:      cfg.CDNHost,
		COSSecretID:     cfg.COSSecretID,
		COSSecretKey:    cfg.COSSecretKey,
		COSBucket:       cfg.COSBucket,
		COSRegion:       cfg.COSRegion,
		COSDomain:       cfg.COSDomain,
	})

	// 微信支付：商户配置齐全时启用 V3 真实适配器；未配置才回退开发态。
	var payClient ports.Pay = pay.NewDevClient()
	if cfg.WeChatPayMchID != "" {
		payAppID := strings.TrimSpace(cfg.WeChatAppID)
		if payAppID == "" {
			if v, err := settingsReg.Get(ctx, 1, "miniapp.appid"); err == nil {
				payAppID = strings.TrimSpace(v)
			}
		}
		pc, err := wechat.NewPayClient(wechat.PayConfig{
			AppID: payAppID, MchID: cfg.WeChatPayMchID, SerialNo: cfg.WeChatPaySerialNo,
			PrivateKey: cfg.WeChatPayPrivateKey, APIv3Key: cfg.WeChatPayAPIv3Key,
			NotifyURL: cfg.WeChatPayNotifyURL, PlatformCert: cfg.WeChatPayPlatformCert,
		})
		if err != nil {
			return nil, fmt.Errorf("微信支付配置非法: %w", err)
		}
		payClient = pc
		slog.Info("微信支付启用 V3 适配器", "mchid", cfg.WeChatPayMchID)
	} else if cfg.IsProduction() || !cfg.PayDev {
		payClient = pay.NewDisabledClient()
		slog.Warn("微信支付未开通（未配置商户号且未显式开启开发态支付），支付接口将明确失败")
	} else {
		slog.Warn("微信支付未配置商户号，使用开发态实现（仅限开发/测试）")
	}

	// 模块（shared + R0 + R1 + R2）
	identityMod := identity.New(identityDeps)
	// 鉴权函数：供 R0 trust 等无法依赖 identity 的同阶模块复用（经装配根注入）
	authFunc := func(ctx context.Context, token string) (int64, error) {
		uid, ver, err := identityMod.Facade().Authenticate(ctx, token)
		if err != nil {
			return 0, err
		}
		b, err := identityMod.Facade().UserBrief(ctx, uid)
		if err != nil || b.AuthzVer != ver || (b.Status != 0 && b.Status != 1) {
			return 0, fmt.Errorf("identity: 令牌已失效")
		}
		return uid, nil
	}
	var moderationClient ports.Moderation
	switch cfg.Moderation {
	case "wechat":
		moderationClient = moderation.NewClient(wechatClient.AccessToken)
		slog.Info("内容安全启用微信适配器")
	case "":
		// 未配置：不机检（开发/内测）；生产必须配置 wechat
	default:
		moderationClient = moderation.NewDevClient()
		slog.Info("内容安全启用开发实现", "mode", cfg.Moderation)
	}
	// 实体解析注册表已在前面创建（identity 注册 account.user，trust 等经此取昵称）。
	trustMod := trust.New(trust.Deps{Pool: pool, Moderation: moderationClient, Bus: bus, Auth: authFunc, Audit: auditRec,
		Entities: entityReg, AlertReviewBacklog: cfg.AlertReviewBacklog, CallbackToken: cfg.ModerationCallbackToken})
	dictMod := dict.New(pool, authFunc)
	mediaMod := media.New(pool, storage, authFunc, cfg.BlindKeyBytes(), settingsReg)
	trustMod.SetMediaResolver(func(ctx context.Context, fileID string) (string, error) {
		id, err := strconv.ParseInt(strings.TrimSpace(fileID), 10, 64)
		if err != nil || id <= 0 {
			return "", fmt.Errorf("media: 非法 file_id %q", fileID)
		}
		return mediaMod.Facade().URL(ctx, id, "orig")
	})
	// OCR 凭据优先读后台「系统设置 → OCR 接入」，环境变量仅作兜底。
	ocrClient := ocr.NewDynamic(settingsReg, ocr.TencentConfig{
		SecretID: cfg.TencentOCRSecretID, SecretKey: cfg.TencentOCRSecretKey,
		Region: cfg.TencentOCRRegion,
	})
	verifyMod := verify.New(verify.Deps{
		Pool: pool, Bus: bus, Verify: realname.NewDevClient(),
		Identity: identityMod.Facade(), Encryptor: encryptor, Audit: auditRec,
		ManualReview: cfg.RealnameManualReview,
		Media:        mediaMod.Facade(), OCR: ocrClient, OCRReject: cfg.OCRMismatchReject, Entities: entityReg,
		MaxMaterials: cfg.VerifyMaxMaterials, Policy: policyEngine,
	})
	profileMod := profile.New(profile.Deps{
		Pool: pool, Bus: bus, Media: mediaMod.Facade(), Dict: dictMod.Facade(),
		Identity: identityMod.Facade(), Encryptor: encryptor, EntityRegistry: entityReg,
		Audit: auditRec, RealName: verifyMod.Facade(), OrgCertified: verifyMod.Facade(),
		Settings: settingsReg, OCR: ocrClient,
	})
	contentMod := content.New(content.Deps{
		Pool: pool, Bus: bus, Dict: dictMod.Facade(), Trust: trustMod.Facade(), Media: mediaMod.Facade(), Settings: settingsReg,
		Identity: identityMod.Facade(), Policy: policyEngine, Encryptor: encryptor, EntityRegistry: entityReg,
		Audit: auditRec,
	})
	socialMod := social.New(social.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Resolver: entityReg, Policy: policyEngine,
		CardIdentity: func(ctx context.Context, userID int64) (int16, error) {
			c, err := profileMod.Facade().CardOf(ctx, userID)
			if err != nil {
				return 0, err
			}
			return c.IdentityType, nil
		},
	})
	msgMod := msg.New(msg.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Policy: policyEngine,
		Resolver: entityReg, Realtime: local.RealtimeNoop{}, Audit: auditRec, Storage: storage,
		Settings: settingsReg,
	})
	discoveryMod := discovery.New(discovery.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Settings: settingsReg, Outbox: outbox,
	})
	rbacStore := rbac.New(pool)
	// 私有材料（证件/资质）后台读取：需认证审核权限或超管；公共素材（封面/头像）不受限。
	mediaMod.SetPrivateReadGuard(func(ctx context.Context, uid int64) bool {
		if super, _ := rbacStore.IsSuper(ctx, uid); super {
			return true
		}
		ok, _ := rbacStore.HasPerm(ctx, uid, rbac.PermCertReview)
		return ok
	})
	// 上传/取签名 URL 的窗口计数：配 Redis 时跨副本，否则进程内
	mediaMod.SetWindowCounter(ratelimit.NewCounter(limitBackend, func(err error) {
		slog.Warn("媒体限流降级至进程内", "err", err)
	}))
	tradeMod := trade.New(trade.Deps{
		Pool: pool, Bus: bus, Pay: payClient, Identity: identityMod.Facade(), Audit: auditRec,
		Policy: policyEngine, RBAC: rbacStore, AlertRetryThreshold: cfg.AlertFulfillRetry,
	})
	// trade 注册注销守卫：退款处理中 / 分摊进行中（资金在途）时不允许注销
	deactGuards.Register("trade", tradeMod)
	membershipMod := membership.New(membership.Deps{
		Pool: pool, Bus: bus, Trade: tradeMod.Facade(), Verify: verifyMod.Facade(),
		Identity: identityMod.Facade(), Settings: settingsReg, Policy: policyEngine, Audit: auditRec, RBAC: rbacStore,
		Entities: entityReg, TestModeAllowed: cfg.AllowTestMode && !cfg.IsProduction(),
		PayEnabled: cfg.WeChatPayMchID != "" || (cfg.PayDev && !cfg.IsProduction()),
	})
	cubeMod := cube.New(cube.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Profile: profileMod.Facade(), Policy: policyEngine,
		Entities: entityReg, Audit: auditRec, Encryptor: encryptor, Trade: tradeMod.Facade(), Settings: settingsReg,
		Content: contentMod.Facade(), Msg: msgMod.Facade(),
	})
	// cube 注册注销守卫：仍是进行中猫立方的猫王时不允许注销（identity 不认识 cube 的表）
	deactGuards.Register("cube", cubeMod)
	circleMod := circle.New(circle.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Profile: profileMod.Facade(), Policy: policyEngine,
		Encryptor: encryptor, Entities: entityReg, Content: contentMod.Facade(), Cube: cubeMod.Facade(),
		Audit: auditRec, Coder: miniCoder, Settings: settingsReg,
	})
	// circle 注册注销守卫：仍是进行中圈子的圈主时不允许注销
	deactGuards.Register("circle", circleMod)
	// cube 作为群成员解析器注册给 msg（msg 不认识猫立方）
	msgMod.SetMemberResolver(cubeMod.SessionMemberResolver())
	noticeMod := notice.New(notice.Deps{
		Pool: pool, Bus: bus, Identity: identityMod.Facade(), Circle: circleMod.Facade(),
		Membership: membershipMod.Facade(), Cube: cubeMod.Facade(), Content: contentMod.Facade(),
		Audit: auditRec, Notifier: notifyClient, Settings: settingsReg, RBAC: rbacStore,
	})
	flagStore := featureflag.NewStore(pool)
	schedRunner := scheduler.NewRunner(pool, 20261013)
	opsMod := ops.New(ops.Deps{Pool: pool, Identity: identityMod.Facade(), Outbox: outbox, Bus: bus,
		Flags: flagStore, Settings: settingsReg, Storage: storage, Audit: auditRec, Runner: schedRunner, RBAC: rbacStore})
	aiMod := ai.New(ai.Deps{Pool: pool, Flags: flagStore, LLM: llm.NewDevClient(), Auth: authFunc,
		Settings: settingsReg, Dict: dictMod.Facade(), Audit: auditRec})
	channelMod := channel.New(channel.Deps{Pool: pool, Bus: bus, Auth: authFunc, Audit: auditRec, Dict: dictMod.Facade(), Cube: cubeMod.Facade(), Settings: settingsReg, Policy: policyEngine, RBAC: rbacStore})
	// 审核辅助（AI 预分类/摘要）：装配根桥接同阶模块（trust ← ai）
	trustMod.SetSuggester(aiSuggester{ai: aiMod.Facade()})
	mods := []module.Module{
		dictMod,
		mediaMod,
		opsMod,
		identityMod,
		trustMod,
		aiMod,
		profileMod,
		verifyMod,
		contentMod,
		socialMod,
		tradeMod,
		membershipMod,
		cubeMod,
		circleMod,
		channelMod,
		noticeMod,
		msgMod,
		discoveryMod,
	}

	// 模块开关（--modules / CATCUBE_MODULES）：空=全部；共享域与 ops 始终装载
	selected, err := selectModules(mods, cfg.Modules)
	if err != nil {
		return nil, err
	}
	mods = selected

	// 依赖拓扑装载：缺依赖启动即失败
	ordered, err := module.Load(mods)
	if err != nil {
		return nil, err
	}

	a := &App{Config: cfg, Pool: pool, Bus: bus, Policy: policyEngine, Modules: ordered, Mux: http.NewServeMux(), Sched: schedRunner, Cache: cache, Audit: auditRec, RBAC: rbacStore, AlertTh: eventbus.AlertThresholds{Backlog: cfg.AlertOutboxBacklog, OldestAge: cfg.AlertOutboxOldestSec, DeadCount: cfg.AlertOutboxDead}}

	// 后台统一守卫（唯一实现）：wire 路由、后台 RBAC 接口与 BFF 聚合路由共用同一套
	// 认证/准入/IP 白名单/二次验证/数据范围策略，避免两套实现漂移。
	adminGuard := adminauth.Guard{
		Authenticate: identityMod.Facade().Authenticate,
		UserBrief: func(ctx context.Context, uid int64) (int, int16, error) {
			b, err := identityMod.Facade().UserBrief(ctx, uid)
			return b.AuthzVer, b.Status, err
		},
		IsAdmin: rbacStore.IsAdmin,
		HasPerm: rbacStore.HasPerm,
		IsSuper: rbacStore.IsSuper,
		IPAllowlist: func(ctx context.Context) string {
			v, err := settingsReg.Get(ctx, 1, "admin.security.ip_allowlist")
			if err != nil {
				return ""
			}
			return v
		},
		RegionScope: rbacStore.RegionScope,
		StepUpRequired: func(ctx context.Context, uid int64) (bool, error) {
			// 先看总开关（超管后台可配），再判断该账号是否达阈值
			en, err := settingsReg.Get(ctx, 1, "admin.security.sms_2fa_enabled")
			if err != nil || !strings.EqualFold(strings.TrimSpace(en), "true") {
				return false, nil
			}
			return identityMod.Facade().AdminStepUpRequired(ctx, uid)
		},
		OnDenied: func(ctx context.Context, req *http.Request, uid int64, action string) {
			recordAdminDenied(req, a.Audit, uid, action)
		},
	}

	// 逐模块 Register：收集路由/事件/任务/能力
	for _, m := range ordered {
		reg := module.NewRegistry(m.Name())
		if err := m.Register(reg); err != nil {
			return nil, fmt.Errorf("wire: 模块 %s 注册失败: %w", m.Name(), err)
		}
		a.StateMachines = append(a.StateMachines, reg.StateMachines...)
		a.AuditPoints = append(a.AuditPoints, reg.AuditPoints...)
		for _, rt := range reg.Routes {
			h := rt.Handler
			if rt.Admin {
				if rt.Perm != "" {
					h = adminGuard.RequirePerm(rt.Perm, h)
				}
				h = adminGuard.WrapAdmin(h) // 后台路由硬门槛（超管或任一角色）
			}
			a.Mux.HandleFunc(rt.Method+" "+rt.Path, h)
		}
		bus.Register(reg.EventSubs)
		policyEngine.RegisterProviders(reg.CapProviders)
		policyEngine.RegisterRules(reg.PolicyRules)
		settingsReg.Register(reg.Settings)
		a.scheduler().Register(toSchedulerJobs(reg.Jobs))
	}

	// 后台治理（RBAC）审计点（内核接口，非模块路由；p4 §5.4 admin/内核）
	a.AuditPoints = append(a.AuditPoints,
		audit.Point{Action: "admin:login:password", Path: "/api/admin/v1/auth/password", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "admin:password:change", Path: "/api/admin/v1/auth/password/change", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "admin:password:reset:code", Path: "/api/admin/v1/auth/password/reset/code", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "admin:password:reset", Path: "/api/admin/v1/auth/password/reset", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "ops:rbac:role:set", Path: "/api/admin/v1/roles/{code}/permissions", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "ops:rbac:role:scope", Path: "/api/admin/v1/roles/{code}/scope", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "ops:rbac:role:create", Path: "/api/admin/v1/roles", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "ops:rbac:role:delete", Path: "/api/admin/v1/roles/{code}", Required: true, LogFailed: true, Module: "ops"},
		audit.Point{Action: "ops:rbac:assign", Path: "/api/admin/v1/admin-users/{id}/roles", Required: true, LogFailed: true, Module: "ops"},
	)

	// 履约能力注册（装配根唯一装配扩展点）：会员开通/续期由 trade 支付成功回调触发
	tradeMod.RegisterFulfiller(membershipMod)
	tradeMod.RegisterFulfiller(cubeMod)
	// 退款成功后的权益收回（与履约对称）：目前会员订单退款即终止会员期
	tradeMod.RegisterRefundHook(membershipMod)

	// 入驻通过但名片身份未同步的账号：启动时补偿同步一次（幂等）
	if n, err := profileMod.SyncOnboardingCards(context.Background()); err != nil {
		slog.Warn("profile 入驻身份补偿同步失败", "err", err)
	} else if n > 0 {
		slog.Info("profile 入驻身份补偿同步完成", "count", n)
	}

	// 敏感词库加载（后台可维护）：启动后周期刷新，保证机检词库生效
	_ = trustMod.LoadWords(context.Background())
	a.scheduler().Register([]scheduler.Job{{
		Name: "trust.load_words", Interval: time.Minute,
		Run: func(ctx context.Context) error { return trustMod.LoadWords(ctx) },
	}})

	// 事件投递 worker：轮询 Outbox 分发订阅（至少一次；订阅方幂等）
	alertTh := eventbus.AlertThresholds{Backlog: cfg.AlertOutboxBacklog, OldestAge: cfg.AlertOutboxOldestSec, DeadCount: cfg.AlertOutboxDead}
	// 保留期清理：Outbox/幂等/埋点/任务队列表只写不删会拖慢 Claim 与监控聚合
	retention := pg.NewRetention(pool)
	a.scheduler().Register([]scheduler.Job{
		{
			Name: "kernel.retention", Interval: 6 * time.Hour,
			Run: func(ctx context.Context) error {
				deleted, err := retention.Run(ctx)
				if err != nil {
					return err
				}
				slog.Info("保留期清理完成", "deleted", deleted)
				return nil
			},
		},
		{
			Name: "kernel.outbox_relay", Interval: 2 * time.Second,
			Run: func(ctx context.Context) error {
				_, err := bus.Relay(ctx, "worker", 200)
				return err
			},
		},
		{
			Name: "kernel.audit_verify", Interval: time.Hour,
			Run: func(ctx context.Context) error {
				// 审计哈希链增量断链/篡改检测告警（p6 §1.6）：自上次校验游标起，
				// 逐条重算 hash 并校验链条连接；篡改/插入/断链即告警。历史全量离线校验用 audit.VerifyChain。
				curID, curHash, err := auditStore.Cursor(ctx)
				if err != nil {
					return err
				}
				if curID == 0 {
					// 首次运行：以当前链尾为基线（不回溯历史，避免历史遗留误报）
					id, h, err := auditStore.Latest(ctx)
					if err != nil {
						return err
					}
					if id == 0 {
						obs.Default().SetGauge("catcube_audit_chain_ok", 1)
						return nil
					}
					obs.Default().SetGauge("catcube_audit_chain_ok", 1)
					return auditStore.SetCursor(ctx, id, h)
				}
				idx, msg, newID, newHash, err := audit.VerifyIncremental(ctx, auditStore, curID, curHash, 5000)
				if err != nil {
					return err
				}
				if idx > 0 {
					obs.Default().SetGauge("catcube_audit_chain_ok", 0)
					obs.Default().Alert("audit_chain_broken", fmt.Sprintf("%s（游标 id=%d）", msg, curID))
					return nil
				}
				obs.Default().SetGauge("catcube_audit_chain_ok", 1)
				if newID != curID {
					return auditStore.SetCursor(ctx, newID, newHash)
				}
				return nil
			},
		},
		{
			Name: "kernel.outbox_monitor", Interval: 30 * time.Second,
			Run: func(ctx context.Context) error {
				_, err := bus.ReportStats(ctx, alertTh)
				return err
			},
		},
	})

	// BFF 只读聚合层（组合各模块 contract）：首屏聚合与详情聚合
	bff.New(bff.Deps{
		Identity: identityMod.Facade(), Discovery: discoveryMod.Facade(), Profile: profileMod.Facade(),
		Social: socialMod.Facade(), Msg: msgMod.Facade(), Verify: verifyMod.Facade(),
		Membership: membershipMod.Facade(), Content: contentMod.Facade(),
		Cube: cubeMod.Facade(), Circle: circleMod.Facade(), Trust: trustMod.Facade(), Cache: cache,
		ContactDailyLimit: cfg.ContactDailyLimit, Audit: auditRec, RBAC: rbacStore, Settings: settingsReg,
	}).Register(a.Mux)

	// 跨模块扩展点装配（装配根唯一 import 所有模块）：审核对象提供者
	trustMod.RegisterSubjectProvider(profileMod)
	trustMod.RegisterSubjectProvider(verifyMod)
	trustMod.RegisterSubjectProvider(msgMod.ProviderFor())
	trustMod.RegisterSubjectProvider(circleMod.ProviderFor())
	for _, k := range []string{contentcontract.KindProject, contentcontract.KindProduct, contentcontract.KindMeeting, contentcontract.KindEvent} {
		trustMod.RegisterSubjectProvider(contentMod.ProviderFor(k))
	}

	// 后台菜单（DB 驱动）：默认返回全部可见树；?group=xxx 仅返回该一级分组。
	menuStore := menu.New(pool)
	menusHandler := func(w http.ResponseWriter, req *http.Request) {
		uid, _ := adminUID(req)
		isSuper, _ := a.RBAC.IsSuper(req.Context(), uid)
		all, err := menuStore.List(req.Context(), "")
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 9, "message": "菜单加载失败", "data": nil})
			return
		}
		visible := make([]menu.Item, 0, len(all))
		if isSuper {
			visible = all
		} else {
			perms, _ := a.RBAC.Perms(req.Context(), uid)
			permSet := map[string]bool{}
			for _, p := range perms {
				permSet[p] = true
			}
			for _, it := range all {
				if it.SuperOnly {
					continue
				}
				if it.RequiredPerm != "" && !permSet[it.RequiredPerm] {
					continue
				}
				// 分类节点（/m/ 占位路径）不按模块过滤，由子节点决定是否展示；
				// 其余节点按"模块 → 权限前缀"映射判定（不能用"权限前缀 == 模块名"）。
				if !strings.HasPrefix(it.Path, "/m/") && !rbac.ModuleVisible(it.Module, permSet) {
					continue
				}
				visible = append(visible, it)
			}
		}
		// 剪掉没有可见子节点的分类
		hasChild := map[string]bool{}
		for _, it := range visible {
			if it.ParentKey != "" {
				hasChild[it.ParentKey] = true
			}
		}
		kept := make([]menu.Item, 0, len(visible))
		for _, it := range visible {
			if strings.HasPrefix(it.Path, "/m/") && !hasChild[it.Key] {
				continue
			}
			kept = append(kept, it)
		}
		// 一级分组（按可见菜单去重，保持顺序）
		type groupInfo struct {
			Key   string `json:"key"`
			Label string `json:"label"`
			Order int    `json:"order"`
		}
		groups := make([]groupInfo, 0, 8)
		seen := map[string]bool{}
		for _, it := range kept {
			if seen[it.Group] {
				continue
			}
			seen[it.Group] = true
			groups = append(groups, groupInfo{Key: it.Group, Label: it.GroupLabel, Order: it.GroupOrder})
		}
		items := kept
		if g := strings.TrimSpace(req.URL.Query().Get("group")); g != "" {
			filtered := make([]menu.Item, 0, len(kept))
			for _, it := range kept {
				if it.Group == g {
					filtered = append(filtered, it)
				}
			}
			items = filtered
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok",
			"data": map[string]any{"items": items, "groups": groups}})
	}
	a.Mux.HandleFunc("GET /api/admin/v1/menus", adminGuard.WrapAdmin(menusHandler))

	// ---- 后台 RBAC 配置（p4 §3，ADR-002）----
	adminJSON := func(w http.ResponseWriter, code int, msg string, data any) {
		w.Header().Set("Content-Type", "application/json")
		if code != 0 {
			w.WriteHeader(http.StatusBadRequest)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
	}
	auditRBAC := func(req *http.Request, uid int64, action string, detail map[string]any, result audit.Result) {
		if a.Audit == nil {
			return
		}
		_ = a.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: action,
			Detail: detail, Result: result, IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
		})
	}
	editorOf := func(req *http.Request) (int64, bool, []string) {
		uid, _ := adminUID(req)
		super, _ := a.RBAC.IsSuper(req.Context(), uid)
		perms, _ := a.RBAC.Perms(req.Context(), uid)
		return uid, super, perms
	}
	rbacAdmin := func(next http.HandlerFunc) http.HandlerFunc {
		return adminGuard.WrapAdmin(next)
	}
	rbacWrite := func(next http.HandlerFunc) http.HandlerFunc {
		return rbacAdmin(adminGuard.RequirePerm(rbac.PermRBACManage, next))
	}
	a.Mux.HandleFunc("GET /api/admin/v1/me", rbacAdmin(func(w http.ResponseWriter, req *http.Request) {
		uid, _ := adminUID(req)
		brief, _ := identityMod.Facade().UserBrief(req.Context(), uid)
		super, _ := a.RBAC.IsSuper(req.Context(), uid)
		codes, _ := a.RBAC.AdminRoles(req.Context(), uid)
		all, _ := a.RBAC.Roles(req.Context())
		names := map[string]string{}
		for _, r := range all {
			names[r.Code] = r.Name
		}
		roles := make([]map[string]string, 0, len(codes))
		for _, c := range codes {
			roles = append(roles, map[string]string{"code": c, "name": names[c]})
		}
		// perms 供前端做按钮级权限（超管返回全部权限点）；后端 requirePerm 仍是权威。
		perms, _ := a.RBAC.Perms(req.Context(), uid)
		if perms == nil {
			perms = []string{}
		}
		adminJSON(w, 0, "ok", map[string]any{
			"user_id": strconv.FormatInt(uid, 10), "nickname": brief.Nickname,
			"super": super, "roles": roles, "perms": perms,
		})
	}))

	a.Mux.HandleFunc("GET /api/admin/v1/permissions", rbacAdmin(func(w http.ResponseWriter, req *http.Request) {
		adminJSON(w, 0, "ok", map[string]any{"items": rbac.Registry()})
	}))
	a.Mux.HandleFunc("GET /api/admin/v1/roles", rbacAdmin(func(w http.ResponseWriter, req *http.Request) {
		roles, err := a.RBAC.Roles(req.Context())
		if err != nil {
			adminJSON(w, 9, err.Error(), nil)
			return
		}
		adminJSON(w, 0, "ok", map[string]any{"items": roles})
	}))
	a.Mux.HandleFunc("GET /api/admin/v1/roles/{code}/permissions", rbacAdmin(func(w http.ResponseWriter, req *http.Request) {
		perms, err := a.RBAC.RolePerms(req.Context(), req.PathValue("code"))
		if err != nil {
			adminJSON(w, 9, err.Error(), nil)
			return
		}
		adminJSON(w, 0, "ok", map[string]any{"perms": perms})
	}))
	a.Mux.HandleFunc("PUT /api/admin/v1/roles/{code}/permissions", rbacWrite(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Perms []string `json:"perms"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			adminJSON(w, 1, "参数错误", nil)
			return
		}
		uid, super, perms := editorOf(req)
		code := req.PathValue("code")
		if err := a.RBAC.SetRolePerms(req.Context(), code, body.Perms, super, perms); err != nil {
			auditRBAC(req, uid, "ops:rbac:role:set", map[string]any{"code": code, "perms": body.Perms, "err": err.Error()}, audit.ResultDenied)
			adminJSON(w, 1, err.Error(), nil)
			return
		}
		auditRBAC(req, uid, "ops:rbac:role:set", map[string]any{"code": code, "perms": body.Perms}, audit.ResultOK)
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))
	a.Mux.HandleFunc("PUT /api/admin/v1/roles/{code}/scope", rbacWrite(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			RegionCodes    []string `json:"region_codes"`
			IncludeSubtree bool     `json:"include_subtree"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			adminJSON(w, 1, "参数错误", nil)
			return
		}
		uid, super, _ := editorOf(req)
		if !super {
			adminJSON(w, 3, "仅超管可修改角色数据范围", nil)
			return
		}
		code := req.PathValue("code")
		if err := a.RBAC.SetRoleScope(req.Context(), code, body.RegionCodes, body.IncludeSubtree); err != nil {
			auditRBAC(req, uid, "ops:rbac:role:scope", map[string]any{"code": code, "err": err.Error()}, audit.ResultDenied)
			adminJSON(w, 1, err.Error(), nil)
			return
		}
		auditRBAC(req, uid, "ops:rbac:role:scope", map[string]any{"code": code, "region_codes": body.RegionCodes, "include_subtree": body.IncludeSubtree}, audit.ResultOK)
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))
	a.Mux.HandleFunc("POST /api/admin/v1/roles", rbacWrite(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Code string `json:"code"`
			Name string `json:"name"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			adminJSON(w, 1, "参数错误", nil)
			return
		}
		uid, _, _ := editorOf(req)
		if err := a.RBAC.CreateRole(req.Context(), body.Code, body.Name); err != nil {
			auditRBAC(req, uid, "ops:rbac:role:create", map[string]any{"code": body.Code, "err": err.Error()}, audit.ResultFailed)
			adminJSON(w, 1, err.Error(), nil)
			return
		}
		auditRBAC(req, uid, "ops:rbac:role:create", map[string]any{"code": body.Code, "name": body.Name}, audit.ResultOK)
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))
	a.Mux.HandleFunc("DELETE /api/admin/v1/roles/{code}", rbacWrite(func(w http.ResponseWriter, req *http.Request) {
		uid, _, _ := editorOf(req)
		code := req.PathValue("code")
		if err := a.RBAC.DeleteRole(req.Context(), code); err != nil {
			auditRBAC(req, uid, "ops:rbac:role:delete", map[string]any{"code": code, "err": err.Error()}, audit.ResultFailed)
			adminJSON(w, 1, err.Error(), nil)
			return
		}
		auditRBAC(req, uid, "ops:rbac:role:delete", map[string]any{"code": code}, audit.ResultOK)
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))
	a.Mux.HandleFunc("GET /api/admin/v1/admin-users/{id}/roles", rbacAdmin(func(w http.ResponseWriter, req *http.Request) {
		uid, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
		roles, err := a.RBAC.AdminRoles(req.Context(), uid)
		if err != nil {
			adminJSON(w, 9, err.Error(), nil)
			return
		}
		super, _ := a.RBAC.IsSuper(req.Context(), uid)
		adminJSON(w, 0, "ok", map[string]any{"roles": roles, "super": super})
	}))
	a.Mux.HandleFunc("PUT /api/admin/v1/admin-users/{id}/roles", rbacWrite(func(w http.ResponseWriter, req *http.Request) {
		uid, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
		var body struct {
			Roles []string `json:"roles"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			adminJSON(w, 1, "参数错误", nil)
			return
		}
		editor, super, perms := editorOf(req)
		if err := a.RBAC.AssignRoles(req.Context(), uid, body.Roles, super, perms); err != nil {
			auditRBAC(req, editor, "ops:rbac:assign", map[string]any{"user_id": uid, "roles": body.Roles, "err": err.Error()}, audit.ResultDenied)
			adminJSON(w, 1, err.Error(), nil)
			return
		}
		auditRBAC(req, editor, "ops:rbac:assign", map[string]any{"user_id": uid, "roles": body.Roles}, audit.ResultOK)
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))

	// 后台口令登录（生产主路径；手机号+密码，PBKDF2 哈希经 env 注入）
	adminLoginLimiter := ratelimit.New(limitBackend,
		ratelimit.Policy{Limit: adminLoginLimit, Window: adminLoginWindow},
		func(err error) { slog.Warn("登录限流降级至进程内", "err", err) })
	resetCodeLimiter := ratelimit.New(limitBackend,
		ratelimit.Policy{Limit: adminSMSLimit, Window: adminSMSWindow},
		func(err error) { slog.Warn("短信限流降级至进程内", "err", err) })
	a.Mux.HandleFunc("POST /api/admin/v1/auth/password", adminPasswordLogin(identityMod.Facade(), cfg, settingsReg, a.Audit, adminLoginLimiter))
	a.Mux.HandleFunc("POST /api/admin/v1/auth/password/reset/code", adminPasswordResetCode(identityMod.Facade(), cfg, a.Audit, resetCodeLimiter))
	a.Mux.HandleFunc("POST /api/admin/v1/auth/password/reset", adminPasswordReset(identityMod.Facade(), cfg, settingsReg, a.Audit, adminLoginLimiter))

	// 后台短信二次验证（p4 §3.4）：仅需已登录（令牌有效），不经后台准入/权限门禁
	adminTokenAuth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			token := adminauth.Token(req)
			if token == "" {
				http.Error(w, `{"code":2,"message":"未登录"}`, http.StatusUnauthorized)
				return
			}
			uid, _, err := identityMod.Facade().Authenticate(req.Context(), token)
			if err != nil {
				http.Error(w, `{"code":2,"message":"登录已失效"}`, http.StatusUnauthorized)
				return
			}
			next(w, req.WithContext(adminauth.WithUserID(req.Context(), uid)))
		}
	}
	a.Mux.HandleFunc("POST /api/admin/v1/auth/password/change", adminTokenAuth(adminPasswordChange(identityMod.Facade(), cfg, settingsReg, a.Audit, adminLoginLimiter)))
	a.Mux.HandleFunc("POST /api/admin/v1/auth/step-up/code", adminTokenAuth(func(w http.ResponseWriter, req *http.Request) {
		uid, _ := adminUID(req)
		if err := identityMod.Facade().SendStepUpCode(req.Context(), uid); err != nil {
			adminJSON(w, 1, "验证码发送失败", nil)
			return
		}
		adminJSON(w, 0, "ok", map[string]any{"sent": true})
	}))
	a.Mux.HandleFunc("POST /api/admin/v1/auth/step-up", adminTokenAuth(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			adminJSON(w, 1, "参数错误", nil)
			return
		}
		uid, _ := adminUID(req)
		if err := identityMod.Facade().VerifyStepUpCode(req.Context(), uid, body.Code); err != nil {
			adminJSON(w, 1, "验证码错误", nil)
			return
		}
		adminJSON(w, 0, "ok", map[string]any{"ok": true})
	}))

	// 指标导出（Prometheus 文本格式）
	a.Mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write([]byte(obs.Default().Render()))
	})

	// 健康检查
	a.Mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	a.Mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil || !a.ready.Load() {
			http.Error(w, `{"status":"not_ready"}`, http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	})

	// 事件订阅示例：identity.UserDeactivated → 各模块自行处理（p2 起逐模块补）
	return a, nil
}

func (a *App) scheduler() *scheduler.Runner {
	if a.Sched == nil {
		a.Sched = scheduler.NewRunner(a.Pool, 20261013)
	}
	return a.Sched
}

func toSchedulerJobs(jobs []module.JobDef) []scheduler.Job {
	out := make([]scheduler.Job, len(jobs))
	for i, j := range jobs {
		out[i] = scheduler.Job{Name: j.Name, Interval: j.Interval, Run: j.Run}
	}
	return out
}

// adminUID 取后台已认证用户（adminauth.WrapAdmin 注入）。
func adminUID(req *http.Request) (int64, bool) {
	return adminauth.UserIDFrom(req.Context())
}

func clientIP(req *http.Request) string {
	return netutil.ClientIP(req)
}

// recordAdminDenied 记后台拒绝审计（防爆破/越权尝试）。
func recordAdminDenied(req *http.Request, rec *audit.Recorder, uid int64, action string) {
	if rec == nil {
		return
	}
	_ = rec.Record(req.Context(), nil, audit.Entry{
		ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: action,
		Detail: map[string]any{"path": req.URL.Path, "method": req.Method}, Result: audit.ResultDenied,
		IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
	})
}

// EnsureAdmins 按手机号授予平台管理员（运维引导：首个管理员/自助恢复）。
func EnsureAdmins(ctx context.Context, pool *db.Pool, blindKey []byte, phones []string) (int, error) {
	n := 0
	for _, p := range phones {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		hmac := sensitive.BlindIndex(blindKey, p)
		tag, err := pool.Exec(ctx, `
			UPDATE idn_user SET admin_role=1, authz_ver=authz_ver+1, updated_at=now()
			WHERE phone_hmac = $1`, hmac)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// SeedDict 幂等导入字典种子（seed 子命令）。
func SeedDict(ctx context.Context, a *App, dir string) (int, error) {
	for _, m := range a.Modules {
		if d, ok := m.(*dict.Module); ok {
			return d.Seed(ctx, dir)
		}
	}
	return 0, fmt.Errorf("dict 模块未装载")
}

// SeedSensitive 幂等导入敏感词/引流词种子（seed 子命令）。
func SeedSensitive(ctx context.Context, a *App, path string) (int, error) {
	for _, m := range a.Modules {
		if tm, ok := m.(*trust.Module); ok {
			return tm.SeedWords(ctx, path)
		}
	}
	return 0, fmt.Errorf("trust 模块未装载")
}

// selectModules 按 --modules 过滤（空=全部）：共享域与 ops 始终装载；
// 被启用模块的依赖自动向上补齐（传递闭包），未知模块名报错。
func selectModules(all []module.Module, enabled []string) ([]module.Module, error) {
	if len(enabled) == 0 {
		return all, nil
	}
	byName := map[string]module.Module{}
	for _, m := range all {
		byName[m.Name()] = m
	}
	on := map[string]bool{}
	for _, n := range enabled {
		if _, ok := byName[n]; !ok {
			return nil, fmt.Errorf("modules: 未知模块 %q", n)
		}
		on[n] = true
	}
	// 传递补齐依赖
	changed := true
	for changed {
		changed = false
		for name := range on {
			for _, dep := range byName[name].DependsOn() {
				if _, ok := byName[dep]; !ok {
					return nil, fmt.Errorf("modules: %q 依赖缺失的 %q", name, dep)
				}
				if !on[dep] {
					on[dep] = true
					changed = true
				}
			}
		}
	}
	var out []module.Module
	for _, m := range all {
		if m.Rank() == module.RankShared || m.Name() == "ops" || on[m.Name()] {
			out = append(out, m)
		}
	}
	return out, nil
}

// RunMigrations 执行内核表 + 各模块迁移（按拓扑顺序）。
func RunMigrations(ctx context.Context, pool *db.Pool, mods []module.Module) error {
	if _, err := pool.Exec(ctx, pg.KernelTables()); err != nil {
		return fmt.Errorf("migrate: 内核表失败: %w", err)
	}
	// 每模块迁移以 SQL 内容哈希为版本：脚本为幂等 DDL（IF NOT EXISTS），
	// 内容变更即重新应用，避免"新增表被 version=1 已应用而跳过"。
	type migrator interface{ Migrations() string }
	type versionedMigrator interface{ VersionedMigrations() []migrate.Migration }
	var sources []migrate.Source
	for _, m := range mods {
		if mm, ok := m.(migrator); ok {
			sql := mm.Migrations()
			if strings.TrimSpace(sql) == "" {
				continue // 无自有表（如 ops）
			}
			version := int(crc32.ChecksumIEEE([]byte(sql)) & 0x7fffffff) // 收敛到 int4 正区间
			sources = append(sources, migrate.Source{
				Module:     m.Name(),
				Migrations: []migrate.Migration{{Version: version, Name: "init", SQL: sql}},
			})
		}
		if vm, ok := m.(versionedMigrator); ok {
			if extra := vm.VersionedMigrations(); len(extra) > 0 {
				sources = append(sources, migrate.Source{Module: m.Name(), Migrations: extra})
			}
		}
	}
	if err := migrate.NewRunner(pool).Apply(ctx, sources); err != nil {
		return err
	}
	if err := seedRBAC(ctx, pool); err != nil {
		return err
	}
	return seedAdminMenus(ctx, pool)
}

// seedRBAC 幂等写入后台五角色与默认权限矩阵（p4 §3，ADR-002）。
func seedRBAC(ctx context.Context, pool *db.Pool) error {
	if err := rbac.New(pool).Seed(ctx); err != nil {
		return err
	}
	// 新增权限一次性回填：仅当全系统尚无任何角色持有该权限时，授予内置角色。
	// 避免每次启动覆盖运营后续的权限调整。
	for _, g := range rbac.BackfillPerms() {
		var n int
		if err := pool.QueryRow(ctx,
			`SELECT count(1) FROM sys_admin_role_permission WHERE perm=$1`, g.Perm).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO sys_admin_role_permission (role_id, perm)
			SELECT id, $1 FROM sys_admin_role WHERE code=$2
			ON CONFLICT DO NOTHING`, g.Perm, g.Role); err != nil {
			return err
		}
	}
	return nil
}

// Serve 启动 HTTP（api/admin 角色）。
func (a *App) Serve(ctx context.Context) error {
	a.ready.Store(true)
	srv := &http.Server{
		Addr:              a.Config.HTTPAddr,
		Handler:           httpx.Secure(a.Config.Env == "production", pagination.Middleware(a.Config.PaginationMaxLimit, obs.RequestIDMiddleware(obs.RecoverMiddleware(a.Mux)))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		// 停机流程（p6 §3.2）：先置未就绪（负载探针据此摘流量）→ 等待排空窗口 → 优雅关闭（等在途请求）。
		a.ready.Store(false)
		drain := time.Duration(a.Config.DrainSeconds) * time.Second
		obs.Log(ctx).Info("开始排空：已置未就绪，等待摘流量", "drain_seconds", a.Config.DrainSeconds)
		if drain > 0 {
			// 注意：此处 ctx 已取消（正是触发停机的信号），排空窗口须独立计时
			time.Sleep(drain)
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			obs.Default().Alert("shutdown_incomplete", err.Error())
		}
		obs.Log(ctx).Info("优雅停机完成")
	}()
	obs.Log(ctx).Info("catcube 启动", "addr", a.Config.HTTPAddr, "roles", a.Config.Roles)
	err := srv.ListenAndServe()
	if err == http.ErrServerClosed {
		<-drained // 等排空+优雅关闭完成，避免进程提前退出中断在途请求
		return nil
	}
	return err
}
