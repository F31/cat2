// Package identity R0 账号模块：微信登录注册一体化、令牌与会话、authz_ver、账号状态、注销。
// 实名核验属 verify（R2）；本模块只暴露 AuthzBump 供其回写。
package identity

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/deactguard"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/netutil"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	"catcube/internal/modules/identity/contract"
	"catcube/internal/modules/identity/internal/app"
	"catcube/internal/modules/identity/internal/domain"
	"catcube/internal/modules/identity/internal/infra"
	"catcube/internal/ports"
	"catcube/internal/shared/entityref"
	"catcube/pkg/ids"
	"catcube/pkg/mask"
)

// Deps 装配依赖。
type Deps struct {
	Pool       *db.Pool
	WeChat     ports.WeChatAuth
	PhoneCode  app.PhoneExchanger // 手机号获取（新版 code 接口；开发态为假实现）
	Bus        *eventbus.Bus
	Encryptor  *sensitive.Encryptor // 手机号/证件号字段加密（生产必配）
	BlindKey   []byte               // phone_hmac 独立密钥
	JWTKey     []byte               // Access Token 签名私钥（PEM；生产必配，空=临时密钥）
	SMS        ports.SMS            // 短信通道（设置页按供应商热切换）
	DevSMSCode string
	Audit      *audit.Recorder    // 后台封禁/解封操作审计
	Settings   *settings.Registry // 登录失败阈值等安全配置（p4 §3.4）
	// Entities 实体解析注册表（account.user 供其他模块取昵称）
	Entities *entityref.Registry
	// Guards 注销前置守卫（业务模块注册：有资产未处置时拒绝注销）
	Guards *deactguard.Registry
}

// Module identity 模块。
type Module struct {
	deps  Deps
	token *app.TokenService
	svc   *app.Service
	store *infra.Store
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string        { return "identity" }
func (m *Module) Rank() module.Rank   { return module.RankR0 }
func (m *Module) DependsOn() []string { return []string{"dict"} }

// Register 注册路由与能力提供者。
func (m *Module) Register(r *module.Registry) error {
	ts, err := app.NewTokenService(m.deps.JWTKey)
	if err != nil {
		return err
	}
	m.token = ts
	m.store = infra.NewStore(m.deps.Pool)
	// 注册实体解析器：其他模块经 entityref 取昵称，不再直查 idn_user。
	if m.deps.Entities != nil {
		m.deps.Entities.Register("account.user", m)
	}
	exchanger := m.deps.PhoneCode
	if exchanger == nil {
		exchanger = realPhoneExchanger{m.deps.WeChat}
	}
	m.svc = app.NewService(app.Options{
		Repo: m.store, Pool: m.deps.Pool, Tokens: ts, WeChat: exchanger,
		Encryptor: m.deps.Encryptor, BlindKey: m.deps.BlindKey, Bus: m.deps.Bus,
		SMS: m.deps.SMS, Settings: m.deps.Settings, DevSMSCode: m.deps.DevSMSCode,
		FailThreshold: func(ctx context.Context) int {
			if m.deps.Settings == nil {
				return domain.FailThreshold
			}
			if v, err := m.deps.Settings.Int(ctx, 1, "admin.security.login_fail_threshold"); err == nil && v > 0 {
				return int(v)
			}
			return domain.FailThreshold
		},
	})

	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/auth/wechat", Handler: m.handleWechatLogin},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/auth/phone/code", Handler: m.handleSMSCode},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/auth/phone", Handler: m.handleSMSLogin},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/auth/refresh", Handler: m.handleRefresh},
		// 登出幂等：令牌已失效时也返回成功（不套 auth 包装，避免二次登出报 401）
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/auth/logout", Handler: m.handleLogout},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/consents", Handler: m.auth(m.handleConsent)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/users/me", Handler: m.auth(m.handleMe)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/users/me", Handler: m.auth(m.handleUpdateMe)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/users/me/identity", Handler: m.auth(m.handleUpdateIdentity)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/users/me/deactivate", Handler: m.auth(m.handleDeactivate)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/users/me/deactivation", Handler: m.auth(m.handleDeactivationStatus)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/users/me/deactivation/cancel", Handler: m.auth(m.handleCancelDeactivation)},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/users", Handler: m.handleAdminUsers, Admin: true, Perm: "governance:user:read"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/users/brief", Handler: m.handleAdminUsersBrief, Admin: true, Perm: "governance:user:read"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/users/{id}", Handler: m.handleAdminUserDetail, Admin: true, Perm: "governance:user:read"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/users", Handler: m.handleAdminCreateUser, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPut, Path: "/api/admin/v1/users/{id}", Handler: m.handleAdminUpdateUser, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/users/{id}/ban", Handler: m.handleAdminBan, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/users/{id}/unban", Handler: m.handleAdminUnban, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodDelete, Path: "/api/admin/v1/users/{id}", Handler: m.handleAdminDeleteUser, Admin: true, Perm: "governance:user:restrict"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/sms/test", Handler: m.handleSMSTest, Admin: true, Perm: "ops:settings:set"},
	)
	// CapabilityProvider：账号状态（实名能力在 verify 注册，此处恒 false）
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "identity:user:create", Path: "/api/admin/v1/users", Required: true, LogFailed: true, Module: "identity"},
		audit.Point{Action: "identity:user:update", Path: "/api/admin/v1/users/{id}", Required: true, LogFailed: true, Module: "identity"}, audit.Point{Action: "identity:user:ban", Path: "/api/admin/v1/users/{id}/ban", Required: true, LogFailed: true, Module: "identity"},
		audit.Point{Action: "identity:user:unban", Path: "/api/admin/v1/users/{id}/unban", Required: true, LogFailed: true, Module: "identity"},
		audit.Point{Action: "identity:user:delete", Path: "/api/admin/v1/users/{id}", Required: true, LogFailed: true, Module: "identity"},
		audit.Point{Action: "identity:consent:record", Path: "/api/mp/v1/consents", Required: true, LogFailed: false, Module: "identity"},
		audit.Point{Action: "identity:user:deactivate", Path: "/api/mp/v1/users/me/deactivate", Required: true, LogFailed: false, Module: "identity"},
		audit.Point{Action: "identity:login:locked", Path: "/api/mp/v1/auth/phone", Required: true, LogFailed: true, Module: "identity"},
		audit.Point{Action: "identity:sms:test", Path: "/api/admin/v1/sms/test", Required: true, LogFailed: true, Module: "identity"},
	)
	r.CapProviders = append(r.CapProviders, capProvider{m})
	// 短信补偿：重发待发/待重试验证码（scheduler 单活，FOR UPDATE SKIP LOCKED 领取）
	r.Jobs = append(r.Jobs, module.JobDef{Name: "identity.sms_dispatch", Interval: 5 * time.Second, Run: m.svc.DispatchDueSMS})
	r.Jobs = append(r.Jobs, module.JobDef{Name: "identity.deactivate_due", Interval: time.Hour, Run: m.ProcessDueDeactivations})
	// 会员权益变化 → 递增授权版本，消除令牌陈旧窗口（topic 按契约；R0 不 import membership R3）
	r.EventSubs = append(r.EventSubs,
		eventbus.Subscription{Topic: memberActivatedTopic, Handler: m.onMembershipChange},
		eventbus.Subscription{Topic: memberExpiredTopic, Handler: m.onMembershipChange},
	)
	return nil
}

// 会员事件 topic（与 membership 契约一致，避免跨阶 import）。
const (
	memberActivatedTopic = "membership.MemberActivated.v1"
	memberExpiredTopic   = "membership.MemberExpired.v1"
)

// onMembershipChange 会员生效/过期 → AuthzBump。
func (m *Module) onMembershipChange(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return m.AuthzBump(ctx, p.UserID)
}

func (m *Module) Migrations() string { return migrations }

// IsAdmin 是否平台管理员。
func (m *Module) IsAdmin(ctx context.Context, userID int64) (bool, error) {
	role, err := infra.NewStore(m.deps.Pool).AdminRole(ctx, userID)
	if err != nil {
		return false, nil
	}
	return role > 0, nil
}

// AdminStepUpRequired 后台账号是否需短信二次验证（p4 §3.4）。
func (m *Module) AdminStepUpRequired(ctx context.Context, userID int64) (bool, error) {
	return m.svc.AdminStepUpRequired(ctx, userID)
}

// SendStepUpCode 发送后台二次验证短信。
func (m *Module) SendStepUpCode(ctx context.Context, userID int64) error {
	return m.svc.SendStepUpCode(ctx, userID)
}

// VerifyStepUpCode 校验后台二次验证码。
func (m *Module) VerifyStepUpCode(ctx context.Context, userID int64, code string) error {
	return m.svc.VerifyStepUpCode(ctx, userID, code)
}

// SendPasswordResetCode 发送后台找回密码验证码。
func (m *Module) SendPasswordResetCode(ctx context.Context, userID int64) error {
	return m.svc.SendPasswordResetCode(ctx, userID)
}

// VerifyPasswordResetCode 校验后台找回密码验证码。
func (m *Module) VerifyPasswordResetCode(ctx context.Context, userID int64, code string) error {
	return m.svc.VerifyPasswordResetCode(ctx, userID, code)
}

// GrantAdmin 授予/取消平台管理员。
func (m *Module) GrantAdmin(ctx context.Context, userID int64, admin bool) error {
	r := 0
	if admin {
		r = 1
	}
	return infra.NewStore(m.deps.Pool).SetAdminRole(ctx, userID, int16(r))
}

// AdminSearchUsers 后台用户检索（手机号经盲索引精确匹配）。
func (m *Module) AdminSearchUsers(ctx context.Context, f contract.AdminUserFilter) ([]contract.AdminUserRow, error) {
	var phoneHMAC []byte
	if f.Phone != "" {
		phoneHMAC = sensitive.BlindIndex(m.deps.BlindKey, f.Phone)
	}
	rows, err := m.store.AdminSearchUsers(ctx, infra.AdminUserFilter{
		Status: f.Status, Q: f.Q, PhoneHMAC: phoneHMAC, RealnameState: f.RealnameStatus,
		IdentityType: f.IdentityType, FromUnix: f.FromUnix, ToUnix: f.ToUnix, Limit: f.Limit, Offset: f.Offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]contract.AdminUserRow, 0, len(rows))
	for _, u := range rows {
		var created int64
		if !u.CreatedAt.IsZero() {
			created = u.CreatedAt.Unix()
		}
		realName, idMasked := m.realnameFields(u.RealNameEnc, u.IDCardNoEnc)
		out = append(out, contract.AdminUserRow{ID: u.ID, Nickname: u.Nickname, Status: u.Status,
			IdentityType: u.IdentityType, RealnameStatus: u.RealnameStatus,
			PhoneMasked: m.maskPhone(u.PhoneEnc), RealName: realName, IDCardMasked: idMasked,
			RegionCode: u.RegionCode, CreatedAt: created})
	}
	return out, nil
}

// realnameFields 解密后台展示所需的姓名与脱敏证件号；失败时返回空，不阻断列表。
func (m *Module) realnameFields(nameEnc, idEnc []byte) (string, string) {
	if m.deps.Encryptor == nil {
		return "", ""
	}
	var name, id string
	if plain, err := m.deps.Encryptor.Decrypt(nameEnc); err == nil {
		name = string(plain)
	}
	if plain, err := m.deps.Encryptor.Decrypt(idEnc); err == nil {
		id = mask.IDCard(string(plain))
	}
	return name, id
}

// encryptRealname 加密姓名/证件号（二者必须同时提供）。
func (m *Module) encryptRealname(name, idCardNo string) ([]byte, []byte, error) {
	if m.deps.Encryptor == nil {
		return nil, nil, errors.New("identity: 加密未配置")
	}
	nameEnc, err := m.deps.Encryptor.Encrypt([]byte(name))
	if err != nil {
		return nil, nil, err
	}
	idEnc, err := m.deps.Encryptor.Encrypt([]byte(idCardNo))
	if err != nil {
		return nil, nil, err
	}
	return nameEnc, idEnc, nil
}

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

// Authenticate 校验 Access Token（签名/有效期）。
// UserIDByPhone 按盲索引查已有用户（不建号）。
func (m *Module) UserIDByPhone(ctx context.Context, phone string) (int64, error) {
	u, err := m.store.FindUserByPhoneHMAC(ctx, sensitive.BlindIndex(m.deps.BlindKey, phone))
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

// IssueTokens 为已认证用户签发会话。
func (m *Module) IssueTokens(ctx context.Context, userID int64, device string) (contract.Tokens, error) {
	return m.svc.IssueTokens(ctx, userID, device)
}

// Authenticate 校验 Access Token：签名/有效期 + 会话未吊销。
// 只验签不看 sid 时，被踢下线、登出或改密后的令牌在 2 小时有效期内仍然可用。
func (m *Module) Authenticate(ctx context.Context, accessToken string) (int64, int, error) {
	claims, err := m.token.Verify(accessToken)
	if err != nil {
		return 0, 0, err
	}
	if claims.Sid > 0 {
		alive, err := m.store.SessionAlive(ctx, claims.Sid)
		if err != nil {
			return 0, 0, err
		}
		if !alive {
			return 0, 0, domain.ErrSessionRevoked
		}
	}
	return claims.Sub, claims.AuthzVer, nil
}

// Logout 登出当前会话（按 Access Token 的 sid 吊销，幂等）。
func (m *Module) Logout(ctx context.Context, accessToken string) error {
	return m.svc.Logout(ctx, accessToken)
}

// ForceLogoutAll 吊销账号全部会话并递增 authz_ver，返回吊销的会话数。
func (m *Module) ForceLogoutAll(ctx context.Context, userID int64) (int64, error) {
	return m.svc.ForceLogoutAll(ctx, userID)
}

// SessionOf 活跃会话数。
func (m *Module) SessionOf(ctx context.Context, userID int64) (int, error) {
	sessions, err := m.store.ActiveSessions(ctx, userID)
	return len(sessions), err
}

// UserBrief 用户摘要。
func (m *Module) UserBrief(ctx context.Context, userID int64) (contract.UserBrief, error) {
	u, err := m.store.UserByID(ctx, userID)
	if err != nil {
		return contract.UserBrief{}, err
	}
	return contract.UserBrief{
		ID: u.ID, Nickname: u.Nickname, Status: int16(u.Status),
		IdentityType: u.IdentityType, AuthzVer: u.AuthzVer,
		RealnameStatus: int16(u.RealnameStatus),
		PhoneMasked:    m.maskPhone(u.PhoneEnc),
	}, nil
}

// UserIDsByRegion 按行政区划筛用户 ID（供其他模块做地区筛选，避免直读 idn_user）。
func (m *Module) UserIDsByRegion(ctx context.Context, regions []string, subtree bool) ([]int64, error) {
	return m.store.UserIDsByRegion(ctx, regions, subtree)
}

// UpdateNickname 本人修改昵称（去首尾空白，1–20 字）。
func (m *Module) UpdateNickname(ctx context.Context, userID int64, nickname string) (contract.UserBrief, error) {
	nick := strings.TrimSpace(nickname)
	if n := utf8.RuneCountInString(nick); n < 1 || n > 20 {
		return contract.UserBrief{}, errNicknameInvalid
	}
	if err := m.store.UpdateNickname(ctx, userID, nick); err != nil {
		return contract.UserBrief{}, err
	}
	return m.UserBrief(ctx, userID)
}

// AssignIdentityType 入驻通过后写入首次选择的身份；不递增授权版本，避免当前会话失效。
func (m *Module) AssignIdentityType(ctx context.Context, userID int64, identityType int16) error {
	if identityType != 1 && identityType != 2 {
		return errIdentityInvalid
	}
	return m.store.UpdateIdentity(ctx, userID, identityType)
}

// SetIdentityType 平台审核通过后切换身份；同步递增授权版本，旧令牌立即失效。
func (m *Module) SetIdentityType(ctx context.Context, userID int64, identityType int16) error {
	if identityType != 1 && identityType != 2 {
		return errIdentityInvalid
	}
	if err := m.store.UpdateIdentity(ctx, userID, identityType); err != nil {
		return err
	}
	return m.store.BumpAuthz(ctx, userID)
}

// OpenID 返回用户当前微信 openid（支付 JSAPI 使用）。
func (m *Module) OpenID(ctx context.Context, userID int64) (string, error) {
	u, err := m.store.UserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return u.OpenID, nil
}

// AuthzBump 权限变更递增授权版本（消除令牌陈旧窗口）。
func (m *Module) AuthzBump(ctx context.Context, userID int64) error {
	return infra.NewStore(m.deps.Pool).BumpAuthz(ctx, userID)
}

// MarkRealname 回写实名核验结果（verify 经此，不读 idn_user）。
func (m *Module) MarkRealname(ctx context.Context, userID int64, status int16) error {
	return infra.NewStore(m.deps.Pool).MarkRealname(ctx, userID, status)
}

// RequestDeactivation 用户提交注销：进入 7 天冷静期，不立即匿名化。
// 提交时先跑一遍守卫，把"有资产不能注销"尽早告诉用户（而不是等 7 天后定时任务失败）。
func (m *Module) RequestDeactivation(ctx context.Context, userID int64) (time.Time, error) {
	if err := m.deps.Guards.Check(ctx, m.deps.Pool, userID); err != nil {
		return time.Time{}, err
	}
	effectiveAt := time.Now().UTC().AddDate(0, 0, 7)
	if err := m.store.RequestDeactivation(ctx, userID, effectiveAt); err != nil {
		return time.Time{}, err
	}
	return effectiveAt, nil
}

// CancelDeactivation 冷静期内撤销注销。
func (m *Module) CancelDeactivation(ctx context.Context, userID int64) error {
	return m.store.CancelDeactivation(ctx, userID)
}

// DeactivationStatus 查询冷静期状态。
func (m *Module) DeactivationStatus(ctx context.Context, userID int64) (int16, *time.Time, error) {
	return m.store.DeactivationStatus(ctx, userID)
}

// ProcessDueDeactivations 到期执行最终匿名化（SchedulerJob）。
func (m *Module) ProcessDueDeactivations(ctx context.Context) error {
	ids, err := m.store.DueDeactivations(ctx, 50)
	if err != nil {
		return err
	}
	for _, uid := range ids {
		if err := m.Deactivate(ctx, uid); err != nil {
			slog.Warn("identity 注销到期执行失败", "user", uid, "err", err)
			continue
		}
		_ = m.store.MarkDeactivationDone(ctx, uid)
	}
	return nil
}

// Deactivate 注销：匿名化本模块数据并发布事件（其他模块订阅后各自处理）。
// 走守卫检查——用户自助注销与冷静期到期执行都应尊重"有资产未处置"。
func (m *Module) Deactivate(ctx context.Context, userID int64) error {
	return m.deactivate(ctx, userID, true)
}

// ForceDeactivate 运营强制注销：跳过守卫。
// 场景：违规账号即使仍持有立方/圈子/在途资金，也必须能被平台处理，
// 否则守卫会变成"作恶者的护身符"。调用方须为后台管理员并留审计。
func (m *Module) ForceDeactivate(ctx context.Context, userID int64) error {
	return m.deactivate(ctx, userID, false)
}

func (m *Module) deactivate(ctx context.Context, userID int64, checkGuards bool) error {
	return m.deps.Pool.InTx(ctx, func(tx db.Tx) error {
		// 注销前置守卫（各业务模块注册）：有资产未处置时拒绝，identity 不认识对方表。
		if checkGuards {
			if err := m.deps.Guards.Check(ctx, tx, userID); err != nil {
				return err
			}
		}
		if err := m.store.LogDeactivation(ctx, tx, userID, "用户主动注销"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE idn_user SET status=3, nickname='已注销用户', avatar_file_id=NULL,
				wechat_openid=NULL, phone_enc=NULL, phone_hmac=NULL,
				id_card_name_enc=NULL, id_card_no_enc=NULL, updated_at=now()
			WHERE id=$1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE idn_session SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
			return err
		}
		if m.deps.Bus != nil {
			return m.deps.Bus.Publish(ctx, tx,
				contract.NewEvent(ids.New().String(), contract.EventUserDeactivated, userID))
		}
		return nil
	})
}

// realPhoneExchanger 适配旧版端口（session_key 解密路径）到 PhoneExchanger 接口。
// 新版 getuserphonenumber（code 接口）由 wechat.AuthClient 直接实现。
type realPhoneExchanger struct{ ports.WeChatAuth }

func (r realPhoneExchanger) GetPhoneNumberByCode(ctx context.Context, code string) (string, error) {
	return r.GetPhoneNumber(ctx, "", code, "")
}

// ---- HTTP 层 ----

// identity 错误码（contracts/errors/README.md；数值即 MMNNNN，前导零省略）。
const (
	codeParamInvalid   = 1     // 000001
	codeUnauthorized   = 2     // 000002
	codeForbidden      = 3     // 000003
	codeUpstreamFail   = 8     // 000008
	codeInternal       = 9     // 000009
	codeWeChatCode     = 10001 // 010001 微信 code 无效或已使用
	codeRefreshInvalid = 10002 // 010002 refresh token 失效或被撤销
	codeDeactivated    = 10003 // 010003 账号已注销
	codeBanned         = 10004 // 010004 账号被停用
	codeSMSCodeInvalid = 10005 // 010005 短信验证码无效或已过期
	codeLocked         = 10006 // 010006 登录尝试过于频繁
	codePhoneInvalid   = 10007 // 010007 手机号缺失或非法
	codeSMSUpstream    = 10009 // 010009 短信通道暂不可用
	codeSMSQuota       = 10010 // 010010 今日验证码次数已用尽
	codeNicknameBad    = 10011 // 010011 昵称不合法（1–20 字）
)

var errNicknameInvalid = errors.New("identity: 昵称需 1-20 个字符")
var errIdentityInvalid = errors.New("identity: 身份类型非法")

type loginReq struct {
	Code          string `json:"code"`
	EncryptedData string `json:"encrypted_data"`
	IV            string `json:"iv"`
	PhoneCode     string `json:"phone_code"`
	Device        string `json:"device"`
	IdentityType  int16  `json:"identity_type"` // 注册时生效：1个人/2组织；登录老用户忽略
}

type tokensResp struct {
	UserID int64           `json:"user_id,string"`
	New    bool            `json:"new"`
	Tokens contract.Tokens `json:"tokens"`
}

func (m *Module) handleWechatLogin(w http.ResponseWriter, req *http.Request) {
	var body loginReq
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Code == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	phoneCode := body.PhoneCode
	if phoneCode == "" {
		phoneCode = body.EncryptedData // 兼容旧字段名
	}
	if body.IdentityType < 0 || body.IdentityType > 2 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	res, err := m.svc.WeChatLogin(req.Context(), body.Code, phoneCode, body.Device, clientIP(req), body.IdentityType)
	if err != nil {
		m.auditLoginDenied(req, err)
		writeLoginErr(w, err)
		return
	}
	writeData(w, tokensResp{UserID: res.UserID, New: res.IsNew, Tokens: res.Tokens})
}

type smsReq struct {
	Phone        string `json:"phone"`
	Code         string `json:"code"`
	Device       string `json:"device"`
	IdentityType int16  `json:"identity_type"` // 注册时生效：1个人/2组织；老用户忽略
}

func (m *Module) handleSMSCode(w http.ResponseWriter, req *http.Request) {
	var body smsReq
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RequestSMSCode(req.Context(), body.Phone, clientIP(req)); err != nil {
		writeLoginErr(w, err)
		return
	}
	writeData(w, map[string]any{"sent": true})
}

func (m *Module) handleSMSLogin(w http.ResponseWriter, req *http.Request) {
	var body smsReq
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if body.IdentityType < 0 || body.IdentityType > 2 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	res, err := m.svc.SMSLogin(req.Context(), body.Phone, body.Code, body.Device, clientIP(req), body.IdentityType)
	if err != nil {
		m.auditLoginDenied(req, err)
		writeLoginErr(w, err)
		return
	}
	writeData(w, tokensResp{UserID: res.UserID, New: res.IsNew, Tokens: res.Tokens})
}

func (m *Module) handleRefresh(w http.ResponseWriter, req *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	tokens, err := m.svc.Refresh(req.Context(), body.RefreshToken)
	if err != nil {
		writeLoginErr(w, err)
		return
	}
	writeData(w, tokens)
}

// handleLogout 登出：吊销当前会话（按 Access Token 的 sid），幂等。
func (m *Module) handleLogout(w http.ResponseWriter, req *http.Request) {
	token := ""
	if h := req.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimPrefix(h, "Bearer ")
	}
	if err := m.svc.Logout(req.Context(), token); err != nil {
		writeErr(w, codeInternal, "登出失败")
		return
	}
	writeData(w, map[string]any{"logout": true})
}

func (m *Module) handleMe(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	brief, err := m.UserBrief(req.Context(), uid)
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	phoneMasked := ""
	if u, err := m.store.UserByID(req.Context(), uid); err == nil {
		phoneMasked = m.maskPhone(u.PhoneEnc)
	}
	writeData(w, struct {
		contract.UserBrief
		PhoneMasked string `json:"phone_masked"`
	}{UserBrief: brief, PhoneMasked: phoneMasked})
}

// handleUpdateMe 本人修改昵称（姓名在名片里维护，不在这里改）。
func (m *Module) handleUpdateMe(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Nickname string `json:"nickname"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	brief, err := m.UpdateNickname(req.Context(), userIDFrom(req.Context()), body.Nickname)
	if err != nil {
		if errors.Is(err, errNicknameInvalid) {
			writeErr(w, codeNicknameBad, "昵称需 1-20 个字符")
			return
		}
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, brief)
}

func (m *Module) handleUpdateIdentity(w http.ResponseWriter, req *http.Request) {
	var body struct {
		IdentityType int16 `json:"identity_type"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || (body.IdentityType != 1 && body.IdentityType != 2) {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	// 入驻后切换个人/组织身份不再即时生效，统一走资料页提交 + 后台审核。
	writeErr(w, codeForbidden, "身份变更需在资料页提交后台审核")
}

func (m *Module) handleDeactivate(w http.ResponseWriter, req *http.Request) {
	uid := userIDFrom(req.Context())
	effectiveAt, err := m.RequestDeactivation(req.Context(), uid)
	if err != nil {
		// 守卫拒绝（如仍是进行中猫立方的猫王）→ 403 + 具体原因；其它错误按内部故障处理
		if deactguard.IsBlocked(err) {
			writeErr(w, codeForbidden, deactguard.ReasonOf(err))
			return
		}
		writeErr(w, codeInternal, "服务错误")
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: uid, ActorType: audit.ActorUser, Channel: "mp", Action: "identity:user:deactivate",
			TargetRef: fmt.Sprintf(`{"type":"user","id":"%d"}`, uid),
			Detail:    map[string]any{"effective_at": effectiveAt, "cooling_days": 7},
			Result:    audit.ResultOK, IP: clientIP(req), UserAgent: req.UserAgent(),
			RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"pending": true, "effective_at": effectiveAt, "cooling_days": 7})
}

func (m *Module) handleDeactivationStatus(w http.ResponseWriter, req *http.Request) {
	status, at, err := m.DeactivationStatus(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{"status": status, "effective_at": at})
}

func (m *Module) handleCancelDeactivation(w http.ResponseWriter, req *http.Request) {
	if err := m.CancelDeactivation(req.Context(), userIDFrom(req.Context())); err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	writeData(w, map[string]any{"cancelled": true})
}

// auditLoginDenied 登录拒绝（锁定/失败）审计：防爆破与撞库溯源。
func (m *Module) auditLoginDenied(req *http.Request, cause error) {
	if m.deps.Audit == nil || !errors.Is(cause, domain.ErrLocked) {
		return
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: 0, ActorType: audit.ActorUser, Channel: "mp", Action: "identity:login:locked",
		Result: audit.ResultDenied, IP: clientIP(req), UserAgent: req.UserAgent(),
		RequestID: audit.RequestIDOf(req.Context()),
	})
}

// auth 鉴权中间件：Bearer → 验签 → 比对 authz_ver（消除陈旧窗口）→ 账号状态。
func (m *Module) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		token := authctx.Bearer(req)
		if token == "" {
			writeErr(w, codeUnauthorized, "未登录")
			return
		}
		uid, ver, err := m.Authenticate(req.Context(), token)
		if err != nil {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		u, err := m.store.UserByID(req.Context(), uid)
		if err != nil {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		if u.AuthzVer != ver {
			writeErr(w, codeUnauthorized, "权限已变更，请重新登录")
			return
		}
		if !domain.CanLogin(u.Status) {
			if u.Status == domain.StatusDeactivated {
				writeErr(w, codeDeactivated, "账号已注销")
			} else {
				writeErr(w, codeBanned, "账号被停用")
			}
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func clientIP(req *http.Request) string {
	return netutil.ClientIP(req)
}

// writeLoginErr 错误 → 错误码（见 contracts/errors/README.md 01 段）。
func writeLoginErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrAccountDeactivated):
		writeErr(w, codeDeactivated, "账号已注销")
	case errors.Is(err, domain.ErrAccountBanned):
		writeErr(w, codeBanned, "账号被停用")
	case errors.Is(err, domain.ErrLocked):
		writeErr(w, codeLocked, "尝试过于频繁，请稍后再试")
	case errors.Is(err, domain.ErrCodeInvalid):
		writeErr(w, codeSMSCodeInvalid, "验证码无效或已过期")
	case errors.Is(err, domain.ErrPhoneRequired):
		writeErr(w, codePhoneInvalid, "缺少或非法的手机号")
	case errors.Is(err, domain.ErrSMSTooFrequent):
		writeErr(w, codeLocked, "验证码发送过于频繁，请稍后再试")
	case errors.Is(err, domain.ErrSMSQuotaExceeded):
		writeErr(w, codeSMSQuota, "今日验证码次数已用尽")
	case errors.Is(err, domain.ErrSMSUpstream):
		writeErr(w, codeSMSUpstream, "短信通道暂不可用")
	case errors.Is(err, domain.ErrRefreshInvalid):
		writeErr(w, codeRefreshInvalid, "refresh token 失效或被撤销")
	case errors.Is(err, domain.ErrWeChatUpstream):
		writeErr(w, codeUpstreamFail, "微信授权失败")
	default:
		writeErr(w, codeInternal, "服务错误")
	}
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

// httpStatus 错误码 → HTTP 状态码（contracts/errors/README.md 通用段 + identity 段）。
func httpStatus(code int) int {
	switch code {
	case codeUnauthorized, codeRefreshInvalid:
		return http.StatusUnauthorized
	case codeForbidden, codeDeactivated, codeBanned:
		return http.StatusForbidden
	case codeParamInvalid, codePhoneInvalid, codeSMSCodeInvalid, codeWeChatCode, codeNicknameBad:
		return http.StatusBadRequest
	case codeLocked, codeSMSQuota:
		return http.StatusTooManyRequests
	case codeUpstreamFail, codeSMSUpstream:
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func writeErr(w http.ResponseWriter, code int, message string) {
	apperr.Write(w, apperr.New(httpStatus(code), code, message))
}

// ---- 后台管理（RBAC 细化在 p4；此阶段经登录态鉴权 + Admin 路由标记）----

func (m *Module) maskPhone(enc []byte) string {
	if m.deps.Encryptor == nil || len(enc) == 0 {
		return ""
	}
	plain, err := m.deps.Encryptor.Decrypt(enc)
	if err != nil {
		return ""
	}
	return mask.Phone(string(plain))
}

func (m *Module) handleAdminUsers(w http.ResponseWriter, req *http.Request) {
	status := int16(-1)
	if s := req.URL.Query().Get("status"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			status = int16(v)
		}
	}
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := m.store.AdminListUsers(req.Context(), status, req.URL.Query().Get("q"), limit)
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	scope, scoped := adminauth.ScopeFrom(req.Context())
	for _, u := range rows {
		if scoped && scope.Restricted && !scope.Allowed(u.RegionCode) {
			continue
		}
		realName, _ := m.realnameFields(u.RealNameEnc, u.IDCardNoEnc)
		items = append(items, map[string]any{
			"id": strconv.FormatInt(u.ID, 10), "nickname": u.Nickname, "status": u.Status,
			"identity_type": u.IdentityType, "realname_status": u.RealnameStatus,
			"real_name": realName, "phone_masked": m.maskPhone(u.PhoneEnc), "created_at": u.CreatedAt,
		})
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleAdminUsersBrief(w http.ResponseWriter, req *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 100 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	ids := make([]int64, 0, len(body.IDs))
	for _, raw := range body.IDs {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	users, err := m.store.UsersByIDs(req.Context(), ids)
	if err != nil {
		writeErr(w, codeInternal, "查询失败")
		return
	}
	items := make([]map[string]any, 0, len(users))
	for _, u := range users {
		realName, _ := m.realnameFields(u.RealNameEnc, u.IDCardNoEnc)
		items = append(items, map[string]any{
			"id": strconv.FormatInt(u.ID, 10), "nickname": u.Nickname, "real_name": realName,
			"phone_masked": m.maskPhone(u.PhoneEnc), "status": u.Status,
			"identity_type": u.IdentityType, "realname_status": u.RealnameStatus,
		})
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleAdminUserDetail(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	u, err := m.store.UserByID(req.Context(), id)
	if err != nil {
		writeErr(w, codeParamInvalid, "用户不存在")
		return
	}
	if scope, ok := adminauth.ScopeFrom(req.Context()); ok && scope.Restricted && !scope.Allowed(u.RegionCode) {
		writeErr(w, codeUnauthorized, "无权查看该区域用户")
		return
	}
	realName, _ := m.realnameFields(u.RealNameEnc, u.IDCardNoEnc)
	writeData(w, map[string]any{
		"id": strconv.FormatInt(u.ID, 10), "nickname": u.Nickname, "real_name": realName,
		"phone_masked": m.maskPhone(u.PhoneEnc), "status": u.Status,
		"identity_type": u.IdentityType, "realname_status": u.RealnameStatus,
	})
}

// handleAdminCreateUser 后台新增用户（手机号唯一；写审计）。
func (m *Module) handleAdminCreateUser(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Nickname     string `json:"nickname"`
		Phone        string `json:"phone"`
		IdentityType int16  `json:"identity_type"`
		RealName     string `json:"real_name"`
		IDCardNo     string `json:"id_card_no"`
		RegionCode   string `json:"region_code"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	body.Nickname = strings.TrimSpace(body.Nickname)
	body.Phone = strings.TrimSpace(body.Phone)
	body.RealName = strings.TrimSpace(body.RealName)
	body.IDCardNo = strings.TrimSpace(body.IDCardNo)
	body.RegionCode = strings.TrimSpace(body.RegionCode)
	if body.IdentityType == 0 {
		body.IdentityType = 1
	}
	if body.Nickname == "" || len([]rune(body.Nickname)) > 32 || !domain.ValidPhone(body.Phone) ||
		(body.IdentityType != 1 && body.IdentityType != 2) || len(body.RegionCode) > 12 {
		writeErr(w, codeParamInvalid, "昵称/手机号/主体类型/区域不合法")
		return
	}
	var nameEnc, idEnc []byte
	if body.RealName != "" || body.IDCardNo != "" {
		if body.RealName == "" || len([]rune(body.RealName)) > 64 || !domain.ValidIDCard(body.IDCardNo) {
			writeErr(w, codeParamInvalid, "姓名/身份证号不合法")
			return
		}
		var err error
		nameEnc, idEnc, err = m.encryptRealname(body.RealName, body.IDCardNo)
		if err != nil {
			writeErr(w, codeInternal, "加密未配置或服务错误")
			return
		}
	}
	enc, err := m.deps.Encryptor.Encrypt([]byte(body.Phone))
	if err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	hmac := sensitive.BlindIndex(m.deps.BlindKey, body.Phone)
	id := int64(ids.New())
	if err := infra.NewStore(m.deps.Pool).CreateAdminUser(req.Context(), id, enc, hmac, body.Nickname,
		body.IdentityType, nameEnc, idEnc, body.RegionCode); err != nil {
		writeErr(w, 1, "手机号已存在或创建失败")
		return
	}
	m.auditUserEdit(req, "identity:user:create", id,
		map[string]any{"nickname": body.Nickname, "phone_masked": mask.Phone(body.Phone),
			"identity_type": body.IdentityType, "real_name": body.RealName,
			"id_card_masked": mask.IDCard(body.IDCardNo), "region_code": body.RegionCode}, nil)
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10), "nickname": body.Nickname,
		"phone_masked": mask.Phone(body.Phone), "identity_type": body.IdentityType,
		"real_name": body.RealName, "id_card_masked": mask.IDCard(body.IDCardNo), "region_code": body.RegionCode})
}

// handleAdminUpdateUser 后台编辑用户资料（昵称/手机号/主体类型；手机号变更会递增授权版本）。
func (m *Module) handleAdminUpdateUser(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var body struct {
		Nickname     string `json:"nickname"`
		Phone        string `json:"phone"`
		IdentityType int16  `json:"identity_type"`
		RealName     string `json:"real_name"`
		IDCardNo     string `json:"id_card_no"`
		RegionCode   string `json:"region_code"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	body.Nickname = strings.TrimSpace(body.Nickname)
	body.Phone = strings.TrimSpace(body.Phone)
	body.RealName = strings.TrimSpace(body.RealName)
	body.IDCardNo = strings.TrimSpace(body.IDCardNo)
	body.RegionCode = strings.TrimSpace(body.RegionCode)
	cur, err := m.store.UserByID(req.Context(), id)
	if err != nil {
		writeErr(w, 140001, "用户不存在")
		return
	}
	nickname, identityType := cur.Nickname, cur.IdentityType
	if body.Nickname != "" {
		if len([]rune(body.Nickname)) > 32 {
			writeErr(w, codeParamInvalid, "昵称过长")
			return
		}
		nickname = body.Nickname
	}
	if body.IdentityType == 1 || body.IdentityType == 2 {
		identityType = body.IdentityType
	}
	enc, hmac := cur.PhoneEnc, cur.PhoneHMAC
	phoneMasked := m.maskPhone(cur.PhoneEnc)
	bump := 0
	if body.Phone != "" {
		if !domain.ValidPhone(body.Phone) {
			writeErr(w, codeParamInvalid, "手机号不合法")
			return
		}
		if m.deps.Encryptor == nil {
			writeErr(w, codeInternal, "加密未配置")
			return
		}
		enc, err = m.deps.Encryptor.Encrypt([]byte(body.Phone))
		if err != nil {
			writeErr(w, codeInternal, "服务错误")
			return
		}
		hmac = sensitive.BlindIndex(m.deps.BlindKey, body.Phone)
		phoneMasked = mask.Phone(body.Phone)
		bump = 1
	}
	nameEnc, idEnc := cur.RealNameEnc, cur.IDCardNoEnc
	beforeRealName, beforeIDMasked := m.realnameFields(cur.RealNameEnc, cur.IDCardNoEnc)
	realName, idMasked := beforeRealName, beforeIDMasked
	if body.RealName != "" || body.IDCardNo != "" {
		if cur.RealnameStatus == domain.RealnameVerified {
			writeErr(w, codeForbidden, "已实名用户的姓名/证件号不可直接修改，请先撤销实名认证")
			return
		}
		if body.RealName == "" || len([]rune(body.RealName)) > 64 || !domain.ValidIDCard(body.IDCardNo) {
			writeErr(w, codeParamInvalid, "姓名/身份证号不合法")
			return
		}
		nameEnc, idEnc, err = m.encryptRealname(body.RealName, body.IDCardNo)
		if err != nil {
			writeErr(w, codeInternal, "加密未配置或服务错误")
			return
		}
		realName, idMasked = body.RealName, mask.IDCard(body.IDCardNo)
		bump = 1
	}
	regionCode := cur.RegionCode
	if body.RegionCode != "" {
		if len(body.RegionCode) > 12 {
			writeErr(w, codeParamInvalid, "区域编码不合法")
			return
		}
		regionCode = body.RegionCode
	}
	if err := infra.NewStore(m.deps.Pool).UpdateUser(req.Context(), id, nickname, identityType,
		enc, hmac, nameEnc, idEnc, regionCode, bump); err != nil {
		writeErr(w, 1, "手机号已存在或更新失败")
		return
	}
	m.auditUserEdit(req, "identity:user:update", id,
		map[string]any{"nickname": nickname, "phone_masked": phoneMasked, "identity_type": identityType,
			"real_name": realName, "id_card_masked": idMasked, "region_code": regionCode},
		map[string]any{"nickname": cur.Nickname, "phone_masked": m.maskPhone(cur.PhoneEnc),
			"identity_type": cur.IdentityType, "real_name": beforeRealName,
			"id_card_masked": beforeIDMasked, "region_code": cur.RegionCode})
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10), "nickname": nickname,
		"phone_masked": phoneMasked, "identity_type": identityType, "real_name": realName,
		"id_card_masked": idMasked, "region_code": regionCode})
}

// auditUserEdit 后台新增/编辑用户审计。
func (m *Module) auditUserEdit(req *http.Request, action string, id int64, after, before any) {
	if m.deps.Audit == nil {
		return
	}
	detail := map[string]any{"after": after}
	if before != nil {
		detail["before"] = before
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: action, TargetRef: fmt.Sprintf(`{"type":"user","id":"%d"}`, id),
		Detail: detail, Result: audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
	})
}

// handleAdminDeleteUser 后台软删除/注销用户（保留历史数据，禁止登录）。
func (m *Module) handleAdminDeleteUser(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	// 运营强制注销：跳过业务守卫（否则持有立方/圈子的违规账号无法被平台处理），
	// 但审计里明确记录 forced=true，便于事后追溯。
	if err := m.ForceDeactivate(req.Context(), id); err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	m.auditUserEdit(req, "identity:user:delete", id, map[string]any{"status": "deactivated", "forced": true}, nil)
	writeData(w, map[string]any{"deleted": true})
}

func (m *Module) handleAdminBan(w http.ResponseWriter, req *http.Request) {
	m.setUserStatus(w, req, domain.StatusBanned)
}

// handleSMSTest 后台测试短信通道：真实发送 1 条，用于验证凭据/签名/模板配置。
func (m *Module) handleSMSTest(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Phone string `json:"phone"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || strings.TrimSpace(body.Phone) == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	phone := strings.TrimSpace(body.Phone)
	res, err := m.svc.SendTestSMS(req.Context(), phone)
	if err != nil {
		m.auditSMSTest(req, phone, false, err.Error())
		writeErr(w, codeSMSUpstream, "短信发送失败："+err.Error())
		return
	}
	m.auditSMSTest(req, phone, true, res.ProviderID)
	writeData(w, map[string]any{"sent": res.Sent, "provider_id": res.ProviderID,
		"template_id": res.TemplateID, "note": res.Note})
}

// auditSMSTest 短信测试发送审计（手机号脱敏，不落明文）。
func (m *Module) auditSMSTest(req *http.Request, phone string, ok bool, detail string) {
	if m.deps.Audit == nil {
		return
	}
	result := "ok"
	if !ok {
		result = "failed"
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: "identity:sms:test", TargetRef: `{"type":"sms","id":"test"}`,
		Detail: map[string]any{"phone_masked": mask.Phone(phone), "result": result, "detail": detail},
		Result: audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
	})
}

func (m *Module) handleAdminUnban(w http.ResponseWriter, req *http.Request) {
	m.setUserStatus(w, req, domain.StatusActive)
}

func (m *Module) setUserStatus(w http.ResponseWriter, req *http.Request, status domain.UserStatus) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	if err := m.store.SetStatus(req.Context(), id, int16(status)); err != nil {
		writeErr(w, codeInternal, "服务错误")
		return
	}
	// 账号状态变化 → 递增授权版本，旧令牌立即失效
	_ = m.AuthzBump(req.Context(), id)
	m.auditStatus(req, id, status, body.Reason)
	writeData(w, map[string]any{"status": int16(status)})
}

// auditStatus 后台封禁/解封落审计（哈希链）。
func (m *Module) auditStatus(req *http.Request, targetID int64, status domain.UserStatus, reason string) {
	if m.deps.Audit == nil {
		return
	}
	action := "identity:user:ban"
	if status == domain.StatusActive {
		action = "identity:user:unban"
	}
	ip := req.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 {
		ip = ip[:i]
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: action, TargetRef: fmt.Sprintf(`{"type":"user","id":"%d"}`, targetID),
		Detail: map[string]any{"reason": reason}, Result: audit.ResultOK,
		IP: ip, UserAgent: req.UserAgent(),
	})
}

// capProvider 账号状态能力提供者。
type capProvider struct{ m *Module }

func (p capProvider) Name() string { return "identity" }

func (p capProvider) Has(ctx context.Context, userID int64, capability string) (bool, error) {
	switch capability {
	case "account.active":
		b, err := p.m.UserBrief(ctx, userID)
		if err != nil {
			return false, err
		}
		return b.Status == 0, nil
	case "realname": // 实名能力在 verify（R2）注册；此处恒 false
		return false, nil
	default:
		return false, nil
	}
}

// Resolve 实现 entityref.Resolver：account.user 供其他模块取昵称，无需直查 idn_user。
func (m *Module) Resolve(ctx context.Context, ref entityref.Ref) (entityref.Info, error) {
	if ref.Type != "account.user" {
		return entityref.Info{}, errors.New("identity: 不支持的类型")
	}
	u, err := m.store.UserByID(ctx, ref.ID)
	if err != nil {
		return entityref.Info{}, err
	}
	status := "active"
	if u.Status != domain.StatusActive {
		status = "inactive"
	}
	return entityref.Info{Title: u.Nickname, Status: status, Visibility: "platform"}, nil
}

var _ contract.Facade = (*Module)(nil)
