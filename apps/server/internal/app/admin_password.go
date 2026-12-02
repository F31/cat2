package app

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/config"
	"catcube/internal/kernel/obs"
	"catcube/internal/kernel/ratelimit"
	"catcube/internal/kernel/settings"
	idcontract "catcube/internal/modules/identity/contract"
)

// errString 审计 detail 里记录错误文本（nil 记空串）。
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

const (
	adminPasswordIter   = 210000
	adminPasswordMinLen = 8
)

// HashAdminPassword 生成 PBKDF2-SHA256 口令哈希（格式：pbkdf2-sha256$iter$saltHex$hashHex）。
func HashAdminPassword(password string) (string, error) {
	if len(password) < adminPasswordMinLen {
		return "", fmt.Errorf("后台密码至少 %d 位", adminPasswordMinLen)
	}
	salt := make([]byte, 16)
	if _, err := randRead(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, adminPasswordIter, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", adminPasswordIter, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

// VerifyAdminPassword 校验口令（常量时间比较）。
func VerifyAdminPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 10000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// 后台口令登录限流：按来源 IP，5 次/10 分钟；验证码发送：按 手机号+IP，1 次/分钟。
// 统一走 ratelimit（配置 Redis 时跨副本生效，故障时降级为进程内）。
const (
	adminLoginLimit  = 5
	adminLoginWindow = 10 * time.Minute
	adminSMSLimit    = 1
	adminSMSWindow   = time.Minute
	adminLoginKeyPF  = "admin:login:"    // + clientIP
	adminSMSKeyPF    = "admin:sms:code:" // + phone|clientIP
)

// allow 预检限流；查询失败按放行处理（ratelimit 内部已降级，这里只兜底）。
func allow(ctx context.Context, lim ratelimit.Limiter, key string) bool {
	if lim == nil {
		return true
	}
	ok, err := lim.Allow(ctx, key)
	return err != nil || ok
}

func addHit(ctx context.Context, lim ratelimit.Limiter, key string) {
	if lim == nil {
		return
	}
	if err := lim.Add(ctx, key); err != nil {
		slog.Warn("限流计数写入失败", "key", key, "err", err)
	}
}

func clearHits(ctx context.Context, lim ratelimit.Limiter, key string) {
	if lim == nil {
		return
	}
	_ = lim.Reset(ctx, key)
}

// currentAdminPasswordHash 优先使用后台修改后的 DB 哈希，未修改时回退 env。
func currentAdminPasswordHash(ctx context.Context, cfg config.Config, reg *settings.Registry) string {
	hash := strings.TrimSpace(cfg.AdminPasswordHash)
	if reg != nil {
		if v, err := reg.Get(ctx, 1, settings.AdminPasswordHashKey); err == nil && strings.TrimSpace(v) != "" {
			hash = strings.TrimSpace(v)
		}
	}
	return hash
}

// adminPasswordLogin 后台口令登录：手机号 + 密码（PBKDF2 哈希经 env 注入，单管理员起步）。
func adminPasswordLogin(id idcontract.Facade, cfg config.Config, reg *settings.Registry, rec *audit.Recorder, lim ratelimit.Limiter) http.HandlerFunc {
	type reqBody struct {
		Phone    string `json:"phone"`
		Password string `json:"password"`
	}
	type respTokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	write := func(w http.ResponseWriter, status int, code int, msg string, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
	}
	return func(w http.ResponseWriter, req *http.Request) {
		ip := clientIP(req)
		key := adminLoginKeyPF + ip
		if !allow(req.Context(), lim, key) {
			http.Error(w, `{"code":3,"message":"尝试过于频繁，请稍后再试"}`, http.StatusTooManyRequests)
			return
		}
		adminHash := currentAdminPasswordHash(req.Context(), cfg, reg)
		if cfg.AdminPhone == "" || adminHash == "" {
			write(w, http.StatusServiceUnavailable, 9, "后台口令登录未配置", nil)
			return
		}
		var body reqBody
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			write(w, http.StatusBadRequest, 1, "参数错误", nil)
			return
		}
		phone := strings.TrimSpace(body.Phone)
		ok := phone == strings.TrimSpace(cfg.AdminPhone) && VerifyAdminPassword(adminHash, body.Password)
		if !ok {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, 0, "admin:login:password")
			write(w, http.StatusUnauthorized, 2, "手机号或密码错误", nil)
			return
		}
		uid, err := id.UserIDByPhone(req.Context(), phone)
		if err != nil {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, 0, "admin:login:password")
			write(w, http.StatusUnauthorized, 2, "手机号或密码错误", nil)
			return
		}
		tokens, err := id.IssueTokens(req.Context(), uid, "admin-web")
		if err != nil {
			write(w, http.StatusForbidden, 4, "账号不可用", nil)
			return
		}
		clearHits(req.Context(), lim, key)
		if rec != nil {
			_ = rec.Record(req.Context(), nil, audit.Entry{
				ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:login:password",
				Result: audit.ResultOK, IP: ip, RequestID: obs.RequestID(req.Context()),
			})
		}
		write(w, http.StatusOK, 0, "ok", map[string]any{
			"user_id": strconv.FormatInt(uid, 10),
			"tokens":  respTokens{AccessToken: tokens.AccessToken, RefreshToken: tokens.RefreshToken, ExpiresIn: tokens.ExpiresIn},
		})
	}
}

// adminPasswordChange 修改后台主管理员密码：校验旧密码 → 写入 DB 哈希（热生效）。
func adminPasswordChange(id idcontract.Facade, cfg config.Config, reg *settings.Registry, rec *audit.Recorder, lim ratelimit.Limiter) http.HandlerFunc {
	type reqBody struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	write := func(w http.ResponseWriter, status int, code int, msg string, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
	}
	recordFailed := func(req *http.Request, uid int64) {
		if rec == nil {
			return
		}
		_ = rec.Record(req.Context(), nil, audit.Entry{
			ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:change",
			Result: audit.ResultFailed, IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
		})
	}
	return func(w http.ResponseWriter, req *http.Request) {
		uid, ok := adminUID(req)
		if !ok {
			write(w, http.StatusUnauthorized, 2, "未登录", nil)
			return
		}
		key := adminLoginKeyPF + clientIP(req)
		if !allow(req.Context(), lim, key) {
			write(w, http.StatusTooManyRequests, 3, "尝试过于频繁，请稍后再试", nil)
			return
		}
		if cfg.AdminPhone == "" {
			write(w, http.StatusServiceUnavailable, 9, "后台口令登录未配置", nil)
			return
		}
		adminID, err := id.UserIDByPhone(req.Context(), strings.TrimSpace(cfg.AdminPhone))
		if err != nil || adminID != uid {
			recordAdminDenied(req, rec, uid, "admin:password:change")
			write(w, http.StatusForbidden, 3, "仅主管理员可修改后台密码", nil)
			return
		}
		var body reqBody
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			write(w, http.StatusBadRequest, 1, "参数错误", nil)
			return
		}
		if len(body.NewPassword) < adminPasswordMinLen {
			write(w, http.StatusBadRequest, 1, fmt.Sprintf("新密码至少 %d 位", adminPasswordMinLen), nil)
			return
		}
		if len(body.NewPassword) > 128 {
			write(w, http.StatusBadRequest, 1, "新密码过长", nil)
			return
		}
		if body.NewPassword == body.OldPassword {
			write(w, http.StatusBadRequest, 1, "新密码不能与当前密码相同", nil)
			return
		}
		current := currentAdminPasswordHash(req.Context(), cfg, reg)
		if current == "" {
			write(w, http.StatusServiceUnavailable, 9, "后台口令登录未配置", nil)
			return
		}
		if !VerifyAdminPassword(current, body.OldPassword) {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, uid, "admin:password:change")
			write(w, http.StatusUnauthorized, 2, "当前密码错误", nil)
			return
		}
		if reg == nil {
			write(w, http.StatusServiceUnavailable, 9, "配置存储不可用", nil)
			return
		}
		hash, err := HashAdminPassword(body.NewPassword)
		if err != nil {
			write(w, http.StatusBadRequest, 1, err.Error(), nil)
			return
		}
		if err := reg.Set(req.Context(), 1, settings.AdminPasswordHashKey, hash, uid); err != nil {
			recordFailed(req, uid)
			write(w, http.StatusInternalServerError, 9, "密码保存失败", nil)
			return
		}
		// 止损：改密后必须让旧 Access/Refresh 立即失效（吊销会话 + authz_ver+1）
		revoked, rerr := id.ForceLogoutAll(req.Context(), uid)
		if rerr != nil {
			slog.Error("改密后清理会话失败", "user_id", uid, "err", rerr)
			recordFailed(req, uid)
		}
		clearHits(req.Context(), lim, key)
		if rec != nil {
			_ = rec.Record(req.Context(), nil, audit.Entry{
				ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:change",
				Detail: map[string]any{"revoked_sessions": revoked, "revoke_err": errString(rerr)},
				Result: audit.ResultOK, IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
			})
		}
		write(w, http.StatusOK, 0, "ok", map[string]any{"changed": true, "relogin": true, "revoked_sessions": revoked})
	}
}

// adminPasswordResetCode 发送找回密码短信验证码（仅允许配置的主管理员手机号）。
func adminPasswordResetCode(id idcontract.Facade, cfg config.Config, rec *audit.Recorder, lim ratelimit.Limiter) http.HandlerFunc {
	type reqBody struct {
		Phone string `json:"phone"`
	}
	write := func(w http.ResponseWriter, status int, code int, msg string, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
	}
	return func(w http.ResponseWriter, req *http.Request) {
		if cfg.AdminPhone == "" {
			write(w, http.StatusServiceUnavailable, 9, "后台口令登录未配置", nil)
			return
		}
		var body reqBody
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			write(w, http.StatusBadRequest, 1, "参数错误", nil)
			return
		}
		phone := strings.TrimSpace(body.Phone)
		if phone != strings.TrimSpace(cfg.AdminPhone) {
			recordAdminDenied(req, rec, 0, "admin:password:reset:code")
			write(w, http.StatusBadRequest, 1, "账号不存在或不可重置", nil)
			return
		}
		uid, err := id.UserIDByPhone(req.Context(), phone)
		if err != nil {
			recordAdminDenied(req, rec, 0, "admin:password:reset:code")
			write(w, http.StatusBadRequest, 1, "账号不存在或不可重置", nil)
			return
		}
		smsKey := adminSMSKeyPF + phone + "|" + clientIP(req)
		if !allow(req.Context(), lim, smsKey) {
			write(w, http.StatusTooManyRequests, 3, "验证码发送过于频繁，请稍后再试", nil)
			return
		}
		// 与旧实现一致：先占用发送窗口再调用通道（失败也不允许立刻重试，避免刷爆短信）
		addHit(req.Context(), lim, smsKey)
		if err := id.SendPasswordResetCode(req.Context(), uid); err != nil {
			if rec != nil {
				_ = rec.Record(req.Context(), nil, audit.Entry{
					ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:reset:code",
					Result: audit.ResultFailed, IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
				})
			}
			write(w, http.StatusInternalServerError, 9, "验证码发送失败", nil)
			return
		}
		if rec != nil {
			_ = rec.Record(req.Context(), nil, audit.Entry{
				ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:reset:code",
				Result: audit.ResultOK, IP: clientIP(req), RequestID: obs.RequestID(req.Context()),
			})
		}
		write(w, http.StatusOK, 0, "ok", map[string]any{"sent": true})
	}
}

// adminPasswordReset 通过短信验证码重置主管理员密码（无需登录）。
func adminPasswordReset(id idcontract.Facade, cfg config.Config, reg *settings.Registry, rec *audit.Recorder, lim ratelimit.Limiter) http.HandlerFunc {
	type reqBody struct {
		Phone       string `json:"phone"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	write := func(w http.ResponseWriter, status int, code int, msg string, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": data})
	}
	return func(w http.ResponseWriter, req *http.Request) {
		if cfg.AdminPhone == "" {
			write(w, http.StatusServiceUnavailable, 9, "后台口令登录未配置", nil)
			return
		}
		ip := clientIP(req)
		key := adminLoginKeyPF + ip
		if !allow(req.Context(), lim, key) {
			write(w, http.StatusTooManyRequests, 3, "尝试过于频繁，请稍后再试", nil)
			return
		}
		var body reqBody
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			write(w, http.StatusBadRequest, 1, "参数错误", nil)
			return
		}
		phone := strings.TrimSpace(body.Phone)
		if phone != strings.TrimSpace(cfg.AdminPhone) {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, 0, "admin:password:reset")
			write(w, http.StatusBadRequest, 1, "账号不存在或不可重置", nil)
			return
		}
		uid, err := id.UserIDByPhone(req.Context(), phone)
		if err != nil {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, 0, "admin:password:reset")
			write(w, http.StatusBadRequest, 1, "账号不存在或不可重置", nil)
			return
		}
		if len(body.NewPassword) < adminPasswordMinLen {
			write(w, http.StatusBadRequest, 1, fmt.Sprintf("新密码至少 %d 位", adminPasswordMinLen), nil)
			return
		}
		if len(body.NewPassword) > 128 {
			write(w, http.StatusBadRequest, 1, "新密码过长", nil)
			return
		}
		if err := id.VerifyPasswordResetCode(req.Context(), uid, strings.TrimSpace(body.Code)); err != nil {
			addHit(req.Context(), lim, key)
			recordAdminDenied(req, rec, uid, "admin:password:reset")
			write(w, http.StatusBadRequest, 2, "验证码无效或已过期", nil)
			return
		}
		if reg == nil {
			write(w, http.StatusServiceUnavailable, 9, "配置存储不可用", nil)
			return
		}
		hash, err := HashAdminPassword(body.NewPassword)
		if err != nil {
			write(w, http.StatusBadRequest, 1, err.Error(), nil)
			return
		}
		if err := reg.Set(req.Context(), 1, settings.AdminPasswordHashKey, hash, uid); err != nil {
			if rec != nil {
				_ = rec.Record(req.Context(), nil, audit.Entry{
					ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:reset",
					Result: audit.ResultFailed, IP: ip, RequestID: obs.RequestID(req.Context()),
				})
			}
			write(w, http.StatusInternalServerError, 9, "密码保存失败", nil)
			return
		}
		// 止损：重置密码后吊销全部会话并递增 authz_ver（旧 refresh 不能继续续签）
		revoked, rerr := id.ForceLogoutAll(req.Context(), uid)
		if rerr != nil {
			slog.Error("重置密码后清理会话失败", "user_id", uid, "err", rerr)
		}
		clearHits(req.Context(), lim, key)
		if rec != nil {
			_ = rec.Record(req.Context(), nil, audit.Entry{
				ActorID: uid, ActorType: audit.ActorAdmin, Channel: "admin", Action: "admin:password:reset",
				Detail: map[string]any{"revoked_sessions": revoked, "revoke_err": errString(rerr)},
				Result: audit.ResultOK, IP: ip, RequestID: obs.RequestID(req.Context()),
			})
		}
		write(w, http.StatusOK, 0, "ok", map[string]any{"changed": true, "relogin": true, "revoked_sessions": revoked})
	}
}
