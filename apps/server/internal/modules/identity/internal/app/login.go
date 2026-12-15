// Package app identity 应用服务：登录注册一体化、令牌轮换、短信备选、注销。
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/modules/identity/contract"
	"catcube/internal/modules/identity/internal/domain"
	"catcube/internal/modules/identity/internal/infra"
	"catcube/internal/ports"
	"catcube/pkg/ids"
)

// RefreshTTL refresh token 有效期（滚动轮换）。
const RefreshTTL = 7 * 24 * time.Hour

// SMSCodeTTL 验证码有效期。
const SMSCodeTTL = 5 * time.Minute

// 验证码场景：不同场景的码互不通用（登录码不能拿去二次验证或重置密码）。
const (
	SceneLogin  = "login"
	SceneStepUp = "step_up"
	SceneReset  = "reset"
)

// SMSCodeMaxAttempts 单个验证码允许的最大校验次数，超过即作废。
const SMSCodeMaxAttempts = 5

// PhoneExchanger 微信手机号获取（真实实现与开发态假实现都满足）。
type PhoneExchanger interface {
	Code2Session(ctx context.Context, code string) (openID, sessionKey string, err error)
	GetPhoneNumberByCode(ctx context.Context, code string) (string, error)
}

// SettingsReader 业务配置读取（*settings.Registry 满足；短信配置热生效）。
type SettingsReader interface {
	Get(ctx context.Context, spaceID int16, key string) (string, error)
	Int(ctx context.Context, spaceID int16, key string) (int64, error)
}

// Repo 应用层所需仓储能力（PG 实现见 infra.Store）。
type Repo interface {
	FindUserByPhoneHMAC(ctx context.Context, hmac []byte) (infra.User, error)
	FindUserByOpenID(ctx context.Context, openID string) (infra.User, error)
	UserByID(ctx context.Context, id int64) (infra.User, error)
	CreateUser(ctx context.Context, tx db.Tx, u infra.User) (int64, error)
	BindOpenID(ctx context.Context, tx db.Tx, userID int64, openID string) error
	TouchActive(ctx context.Context, userID int64) error
	ActiveSessions(ctx context.Context, userID int64) ([]domain.SessionBrief, error)
	RevokeSessions(ctx context.Context, tx db.Tx, ids []int64) error
	RevokeSession(ctx context.Context, sessionID int64) error
	RevokeAllSessions(ctx context.Context, tx db.Tx, userID int64) (int64, error)
	BumpAuthzVer(ctx context.Context, tx db.Tx, userID int64) error
	SessionAlive(ctx context.Context, sessionID int64) (bool, error)
	CreateSession(ctx context.Context, tx db.Tx, userID int64, refreshHash []byte, device string, ttl time.Duration) (int64, error)
	SessionByRefreshHash(ctx context.Context, hash []byte) (infra.Session, error)
	RotateSession(ctx context.Context, tx db.Tx, sessionID int64, newHash []byte, ttl time.Duration) error
	RecordAttempt(ctx context.Context, tx db.Tx, userID int64, phoneHMAC []byte, success bool, ip string) error
	RecentFailures(ctx context.Context, phoneHMAC []byte) (int, time.Time, error)
	FailuresSinceLastSuccess(ctx context.Context, phoneHMAC []byte) (int, error)
	ConsumeSMSCode(ctx context.Context, phoneHMAC, codeHash []byte, scene string) (bool, error)
	FailSMSCode(ctx context.Context, phoneHMAC []byte, scene string, maxAttempts int) error
	// 短信发送台账（p7 双路径注册：先落库再发送）
	CreateSMSCodeAndMessage(ctx context.Context, phoneHMAC, codeHash, phoneEnc []byte,
		ttl time.Duration, scene, templateID, ip string) (int64, error)
	RefreshSMSCode(ctx context.Context, phoneHMAC, codeHash []byte, scene string, ttl time.Duration) error
	RecentSMSSent(ctx context.Context, phoneHMAC []byte, scene string, window time.Duration) (time.Time, bool, error)
	CountSMSToday(ctx context.Context, phoneHMAC []byte, ip string) (phoneN, ipN int, err error)
	ListDueSMS(ctx context.Context, limit int) ([]infra.SMSMessage, error)
	MarkSMSResult(ctx context.Context, id int64, status int16, providerMsg, errCode string, nextRetry time.Time) error
}

// Service 身份应用服务。
type Service struct {
	repo     Repo
	pool     *db.Pool
	tokens   *TokenService
	wechat   PhoneExchanger
	enc      *sensitive.Encryptor
	blindKey []byte
	bus      *eventbus.Bus
	sms      ports.SMS
	settings SettingsReader
	// DevSMSCode 非空时作为固定验证码（开发/联调），生产留空走真实短信。
	DevSMSCode string
	// failThreshold 登录失败阈值（超管可配；p4 §3.4）。
	failThreshold func(ctx context.Context) int
}

// Options 构造参数。
type Options struct {
	Repo      Repo
	Pool      *db.Pool
	Tokens    *TokenService
	WeChat    PhoneExchanger
	Encryptor *sensitive.Encryptor
	BlindKey  []byte
	Bus       *eventbus.Bus
	SMS       ports.SMS
	// Settings 业务配置（短信模板/参数/限额；热生效）。
	Settings   SettingsReader
	DevSMSCode string
	// FailThreshold 登录失败阈值提供者（缺省 5）。
	FailThreshold func(ctx context.Context) int
}

func NewService(o Options) *Service {
	// 归一化 typed-nil：Deps 里未配置的 *settings.Registry 赋给接口后 != nil，
	// 直接调用会空指针；这里显式降级为 nil，走默认值。
	if o.Settings != nil {
		if v := reflect.ValueOf(o.Settings); v.Kind() == reflect.Ptr && v.IsNil() {
			o.Settings = nil
		}
	}
	return &Service{
		repo: o.Repo, pool: o.Pool, tokens: o.Tokens, wechat: o.WeChat,
		enc: o.Encryptor, blindKey: o.BlindKey, bus: o.Bus,
		sms: o.SMS, settings: o.Settings,
		DevSMSCode: o.DevSMSCode, failThreshold: o.FailThreshold,
	}
}

// threshold 当前登录失败阈值（缺省 domain.FailThreshold）。
func (s *Service) threshold(ctx context.Context) int {
	if s.failThreshold != nil {
		if v := s.failThreshold(ctx); v > 0 {
			return v
		}
	}
	return domain.FailThreshold
}

// AdminStepUpRequired 后台账号是否需短信二次验证（自上次成功以来失败达阈值；p4 §3.4）。
func (s *Service) AdminStepUpRequired(ctx context.Context, userID int64) (bool, error) {
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return false, nil // 无此用户按无需处理
	}
	n, err := s.repo.FailuresSinceLastSuccess(ctx, u.PhoneHMAC)
	if err != nil {
		return false, err
	}
	return n >= s.threshold(ctx), nil
}

// SendStepUpCode 向账号绑定手机号发送二次验证码（独立场景，login 码不可复用）。
func (s *Service) SendStepUpCode(ctx context.Context, userID int64) error {
	return s.sendSMSCodeToUser(ctx, userID, SceneStepUp)
}

// SendPasswordResetCode 向账号绑定手机号发送找回密码验证码（独立场景）。
func (s *Service) SendPasswordResetCode(ctx context.Context, userID int64) error {
	return s.sendSMSCodeToUser(ctx, userID, SceneReset)
}

func (s *Service) sendSMSCodeToUser(ctx context.Context, userID int64, scene string) error {
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return domain.ErrPhoneRequired
	}
	phone, err := s.plainPhone(u)
	if err != nil || phone == "" {
		return domain.ErrPhoneRequired
	}
	return s.requestSMSCode(ctx, phone, scene, "")
}

// VerifyStepUpCode 校验二次验证码；成功记录一次成功尝试（清除失败计数）。
func (s *Service) VerifyStepUpCode(ctx context.Context, userID int64, code string) error {
	return s.verifySMSCode(ctx, userID, code, SceneStepUp)
}

// VerifyPasswordResetCode 校验找回密码验证码；成功记录一次成功尝试。
func (s *Service) VerifyPasswordResetCode(ctx context.Context, userID int64, code string) error {
	return s.verifySMSCode(ctx, userID, code, SceneReset)
}

// verifySMSCode 按场景校验验证码：失败累计该码尝试次数，达到上限即作废。
func (s *Service) verifySMSCode(ctx context.Context, userID int64, code, scene string) error {
	if code == "" {
		return domain.ErrCodeInvalid
	}
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return domain.ErrCodeInvalid
	}
	ok, err := s.repo.ConsumeSMSCode(ctx, u.PhoneHMAC, codeHash(u.PhoneHMAC, code), scene)
	if err != nil {
		return err
	}
	if !ok {
		// 单码限次：与按 IP 的登录限流互补，封住"同一码无限猜"
		_ = s.repo.FailSMSCode(ctx, u.PhoneHMAC, scene, SMSCodeMaxAttempts)
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.RecordAttempt(ctx, tx, u.ID, u.PhoneHMAC, false, "")
		})
		return domain.ErrCodeInvalid
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.RecordAttempt(ctx, tx, u.ID, u.PhoneHMAC, true, "")
	})
}

// Logout 登出当前会话：按 Access Token 里的 sid 吊销，重复调用幂等。
func (s *Service) Logout(ctx context.Context, accessToken string) error {
	if s.tokens == nil || accessToken == "" {
		return nil
	}
	claims, err := s.tokens.Verify(accessToken)
	if err != nil {
		return nil // 令牌已失效：无需吊销
	}
	if claims.Sid <= 0 {
		return nil
	}
	return s.repo.RevokeSession(ctx, claims.Sid)
}

// ForceLogoutAll 强制下线：吊销该账号全部会话并递增 authz_ver。
// 用于改密 / 短信重置密码后的止损：旧 Access（2h）与 Refresh（7 天）必须立即作废。
func (s *Service) ForceLogoutAll(ctx context.Context, userID int64) (int64, error) {
	var revoked int64
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		n, err := s.repo.RevokeAllSessions(ctx, tx, userID)
		if err != nil {
			return err
		}
		if err := s.repo.BumpAuthzVer(ctx, tx, userID); err != nil {
			return err
		}
		revoked = n
		return nil
	})
	return revoked, err
}

// plainPhone 解密账号手机号。
func (s *Service) plainPhone(u infra.User) (string, error) {
	if s.enc == nil {
		return string(u.PhoneEnc), nil
	}
	raw, err := s.enc.Decrypt(u.PhoneEnc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// LoginResult 登录结果。
type LoginResult struct {
	UserID   int64
	IsNew    bool
	Tokens   contract.Tokens
	Nickname string
}

// WeChatLogin 微信登录注册一体化：code2session → 手机号 → 盲索引查/建 → 会话。
// identityType 仅在注册新用户时生效（1个人/2组织；0=默认个人），老用户忽略。
func (s *Service) WeChatLogin(ctx context.Context, code, phoneCode, device, ip string, identityType int16) (LoginResult, error) {
	if code == "" {
		return LoginResult{}, fmt.Errorf("identity: 缺少微信 code")
	}
	openID, _, err := s.wechat.Code2Session(ctx, code)
	if err != nil {
		slog.Warn("identity 微信 code2session 失败", "err", err)
		return LoginResult{}, fmt.Errorf("%w: %v", domain.ErrWeChatUpstream, err)
	}
	if phoneCode == "" {
		// 静默登录：已注册用户按 openid 直接换发令牌，不再要求手机号授权；
		// 新用户仍必须走手机号授权完成注册。
		u, err := s.repo.FindUserByOpenID(ctx, openID)
		if err != nil {
			if err == infra.ErrNotFound {
				return LoginResult{}, domain.ErrPhoneRequired
			}
			return LoginResult{}, err
		}
		if !domain.CanLogin(u.Status) {
			return LoginResult{}, domain.StatusError(u.Status)
		}
		tokens, err := s.startSession(ctx, u.ID, u.AuthzVer, device)
		if err != nil {
			return LoginResult{}, err
		}
		_ = s.repo.TouchActive(ctx, u.ID)
		return LoginResult{UserID: u.ID, Tokens: tokens, Nickname: u.Nickname}, nil
	}
	phone, err := s.wechat.GetPhoneNumberByCode(ctx, phoneCode)
	if err != nil {
		slog.Warn("identity 微信手机号换取失败", "err", err)
		return LoginResult{}, fmt.Errorf("%w: %v", domain.ErrWeChatUpstream, err)
	}
	if !domain.ValidPhone(phone) {
		return LoginResult{}, domain.ErrPhoneRequired
	}
	hmac := sensitive.BlindIndex(s.blindKey, phone)

	u, err := s.repo.FindUserByPhoneHMAC(ctx, hmac)
	isNew := false
	switch {
	case err == infra.ErrNotFound:
		isNew = true
		// 注册阶段不预置个人身份（旧客户端固定传 1 也不能绕过入驻选择）；仅保留显式组织兼容。
		if identityType != 2 {
			identityType = 0 // 0=未选择身份，由入驻时选择并锁定
		}
		if u, err = s.register(ctx, openID, phone, hmac, identityType); err != nil {
			return LoginResult{}, err
		}
	case err != nil:
		return LoginResult{}, err
	default:
		if !domain.CanLogin(u.Status) {
			return LoginResult{}, domain.StatusError(u.Status)
		}
		if u.OpenID != openID {
			if err := s.pool.InTx(ctx, func(tx db.Tx) error {
				return s.repo.BindOpenID(ctx, tx, u.ID, openID)
			}); err != nil {
				return LoginResult{}, err
			}
		}
	}

	tokens, err := s.startSession(ctx, u.ID, u.AuthzVer, device)
	if err != nil {
		return LoginResult{}, err
	}
	_ = s.repo.TouchActive(ctx, u.ID)
	return LoginResult{UserID: u.ID, IsNew: isNew, Tokens: tokens, Nickname: u.Nickname}, nil
}

// register 新建用户并发布 UserRegistered（同事务）。
func (s *Service) register(ctx context.Context, openID, phone string, hmac []byte, identityType int16) (infra.User, error) {
	var phoneEnc []byte
	if s.enc != nil {
		v, err := s.enc.Encrypt([]byte(phone))
		if err != nil {
			return infra.User{}, err
		}
		phoneEnc = v
	} else {
		phoneEnc = []byte(phone) // 未配置密钥（开发）：明文占位，启动时已告警
	}
	// 昵称不再写平台占位名：留空由用户在「我的」里设置，避免所有账号都叫「猫平方用户」
	u := infra.User{OpenID: openID, PhoneEnc: phoneEnc, PhoneHMAC: hmac, AuthzVer: 1, IdentityType: identityType}
	err := s.pool.InTx(ctx, func(tx db.Tx) error {
		id, err := s.repo.CreateUser(ctx, tx, u)
		if err != nil {
			return err
		}
		u.ID = id
		obs.Default().Inc("catcube_user_registered_total")
		if s.bus == nil {
			return nil
		}
		return s.bus.Publish(ctx, tx, contract.NewEvent(ids.New().String(), contract.EventUserRegistered, id))
	})
	if err != nil {
		return infra.User{}, err
	}
	return u, nil
}

// startSession 会话上限（≤3，最旧优先吊销）+ 新会话 + Access 签发。
func (s *Service) startSession(ctx context.Context, userID int64, authzVer int, device string) (contract.Tokens, error) {
	plain, hash, err := NewRefreshToken()
	if err != nil {
		return contract.Tokens{}, err
	}
	existing, err := s.repo.ActiveSessions(ctx, userID)
	if err != nil {
		return contract.Tokens{}, err
	}
	revoke := domain.SessionsToRevoke(existing, domain.MaxSessions)

	var sid int64
	err = s.pool.InTx(ctx, func(tx db.Tx) error {
		if err := s.repo.RevokeSessions(ctx, tx, revoke); err != nil {
			return err
		}
		var e error
		sid, e = s.repo.CreateSession(ctx, tx, userID, hash, device, RefreshTTL)
		return e
	})
	if err != nil {
		return contract.Tokens{}, err
	}
	access, err := s.tokens.IssueAccess(userID, sid, authzVer)
	if err != nil {
		return contract.Tokens{}, err
	}
	return contract.Tokens{AccessToken: access, RefreshToken: plain, ExpiresIn: int(s.tokens.AccessTTL().Seconds())}, nil
}

// IssueTokens 为已认证用户直接签发会话（后台口令登录）。
func (s *Service) IssueTokens(ctx context.Context, userID int64, device string) (contract.Tokens, error) {
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return contract.Tokens{}, err
	}
	if !domain.CanLogin(u.Status) {
		return contract.Tokens{}, domain.StatusError(u.Status)
	}
	return s.startSession(ctx, u.ID, u.AuthzVer, device)
}

// Refresh 刷新：校验 refresh 哈希 → 滚动轮换 → 新 Access（authz_ver 取当前值，消除陈旧窗口）。
func (s *Service) Refresh(ctx context.Context, refreshPlain string) (contract.Tokens, error) {
	if refreshPlain == "" {
		return contract.Tokens{}, domain.ErrRefreshInvalid
	}
	sum := sha256.Sum256([]byte(refreshPlain))
	sess, err := s.repo.SessionByRefreshHash(ctx, sum[:])
	if err == infra.ErrNotFound {
		return contract.Tokens{}, domain.ErrRefreshInvalid
	}
	if err != nil {
		return contract.Tokens{}, err
	}
	u, err := s.repo.UserByID(ctx, sess.UserID)
	if err != nil {
		return contract.Tokens{}, domain.ErrRefreshInvalid
	}
	if !domain.CanLogin(u.Status) {
		return contract.Tokens{}, domain.StatusError(u.Status)
	}
	newPlain, newHash, err := NewRefreshToken()
	if err != nil {
		return contract.Tokens{}, err
	}
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.RotateSession(ctx, tx, sess.ID, newHash, RefreshTTL)
	}); err != nil {
		return contract.Tokens{}, err
	}
	access, err := s.tokens.IssueAccess(u.ID, sess.ID, u.AuthzVer)
	if err != nil {
		return contract.Tokens{}, err
	}
	return contract.Tokens{AccessToken: access, RefreshToken: newPlain, ExpiresIn: int(s.tokens.AccessTTL().Seconds())}, nil
}

// SMSLogin 短信验证码登录（备选通道）：锁定 → 校验码 → 查/建用户 → 会话。
// identityType 仅注册新用户时生效（0=默认个人），与微信路径口径一致。
func (s *Service) SMSLogin(ctx context.Context, phone, code, device, ip string, identityType int16) (LoginResult, error) {
	if !domain.ValidPhone(phone) || code == "" {
		return LoginResult{}, domain.ErrPhoneRequired
	}
	hmac := sensitive.BlindIndex(s.blindKey, phone)
	fails, lastFail, err := s.repo.RecentFailures(ctx, hmac)
	if err != nil {
		return LoginResult{}, err
	}
	if domain.LockedN(fails, lastFail, time.Now(), s.threshold(ctx)) {
		return LoginResult{}, domain.ErrLocked
	}
	ok, err := s.repo.ConsumeSMSCode(ctx, hmac, codeHash(hmac, code), SceneLogin)
	if err != nil {
		return LoginResult{}, err
	}
	if !ok {
		_ = s.repo.FailSMSCode(ctx, hmac, SceneLogin, SMSCodeMaxAttempts)
		_ = s.pool.InTx(ctx, func(tx db.Tx) error {
			return s.repo.RecordAttempt(ctx, tx, 0, hmac, false, ip)
		})
		return LoginResult{}, domain.ErrCodeInvalid
	}

	u, err := s.repo.FindUserByPhoneHMAC(ctx, hmac)
	isNew := false
	switch {
	case err == infra.ErrNotFound:
		isNew = true
		// 注册阶段不预置个人身份；仅保留显式组织兼容。
		if identityType != 2 {
			identityType = 0 // 0=未选择身份，由入驻时选择并锁定
		}
		if u, err = s.register(ctx, "", phone, hmac, identityType); err != nil {
			return LoginResult{}, err
		}
	case err != nil:
		return LoginResult{}, err
	default:
		if !domain.CanLogin(u.Status) {
			return LoginResult{}, domain.StatusError(u.Status)
		}
	}
	tokens, err := s.startSession(ctx, u.ID, u.AuthzVer, device)
	if err != nil {
		return LoginResult{}, err
	}
	_ = s.pool.InTx(ctx, func(tx db.Tx) error {
		return s.repo.RecordAttempt(ctx, tx, u.ID, hmac, true, ip)
	})
	return LoginResult{UserID: u.ID, IsNew: isNew, Tokens: tokens, Nickname: u.Nickname}, nil
}

// randomCode 6 位数字验证码。
func randomCode() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.BigEndian.Uint32(b[:]) % 1000000
	return fmt.Sprintf("%06d", n)
}

// codeHash 验证码哈希（与手机号盲索引绑定，防撞库/彩虹表）。
func codeHash(phoneHMAC []byte, code string) []byte {
	h := sha256.New()
	h.Write(phoneHMAC)
	h.Write([]byte(":"))
	h.Write([]byte(code))
	return h.Sum(nil)
}
