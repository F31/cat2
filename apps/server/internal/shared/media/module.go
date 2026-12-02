// Package media 共享业务域模块：统一上传、缩略图、引用计数与孤儿清理。
package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"catcube/internal/kernel/adminauth"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/ratelimit"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/settings"
	"catcube/internal/ports"
	"catcube/internal/shared/blobstore"
	"catcube/internal/shared/media/contract"
	"catcube/pkg/ids"
)

// 允许的文件类型与大小（PRD 8.9.2）。默认值可由后台「系统设置 → 媒体上传」覆盖。
const (
	defaultMaxSizeBytes     = 5 << 20 // 5MB
	defaultMaxDimension     = 10000
	defaultMaxPixels        = 40_000_000
	defaultUploadPerMinute  = 30
	defaultURLPerMinute     = 120
	defaultUserURLTTLSecond = 600
)

const (
	settingMaxBytes        = "media.upload.max_bytes"
	settingMaxDimension    = "media.upload.max_dimension"
	settingMaxPixels       = "media.upload.max_pixels"
	settingUploadPerMinute = "media.upload.rate_per_minute"
	settingURLPerMinute    = "media.url.rate_per_minute"
	settingURLTTLSeconds   = "media.url.ttl_seconds"
)

// 允许的文件类型与大小（PRD 8.9.2）。
var allowedMime = map[string]bool{"image/jpeg": true, "image/jpg": true, "image/png": true}

// Module media 模块。
type Module struct {
	pool     *db.Pool
	storage  ports.Storage
	authUser func(ctx context.Context, token string) (int64, error)
	// signKey 小程序侧图片读取链接的签名密钥（<Image> 无法带 Authorization 头，改用短时签名 URL）。
	signKey []byte
	// counter 单账号上传/取签名 URL 的窗口计数（默认进程内；装配根注入 Redis 后跨副本共享）。
	counter ratelimit.WindowCounter
	// settings 后台可热更新的上传/访问限制；为 nil 时使用默认值。
	settings *settings.Registry
	// configCache 避免签名 URL/上传每次请求都查配置库。
	configMu    sync.Mutex
	configCache map[string]cachedInt
	// privateReadGuard 私有材料（owner_ref = user:<id>）的后台读取守卫，
	// 由装配根注入（通常判定"认证审核权限或超管"）；为 nil 时对私有材料 fail-closed。
	privateReadGuard func(ctx context.Context, uid int64) bool
}

// SetWindowCounter 注入窗口计数（装配根配置 Redis 后调用），未注入时用进程内计数。
func (m *Module) SetWindowCounter(c ratelimit.WindowCounter) {
	if c != nil {
		m.counter = c
	}
}

// SetPrivateReadGuard 注入私有材料读取守卫（装配根调用）。
func (m *Module) SetPrivateReadGuard(fn func(ctx context.Context, uid int64) bool) {
	m.privateReadGuard = fn
}

// adminReadable 判断后台操作者是否可读取该文件：
// 未绑定归属或绑定到非 user 主体（封面/头像/组织素材）→ 放行；
// 绑定到 user:<id>（证件、资质等私有材料）→ 需私有读取守卫通过（未注入时拒绝）。
func (m *Module) adminReadable(ctx context.Context, fileID int64) bool {
	var ownerRef *string
	if err := m.pool.QueryRow(ctx, `SELECT owner_ref->>'ref' FROM med_file WHERE id=$1`, fileID).Scan(&ownerRef); err != nil {
		return false
	}
	if ownerRef == nil || !strings.HasPrefix(*ownerRef, "user:") {
		return true
	}
	if m.privateReadGuard == nil {
		return false
	}
	uid, ok := adminauth.UserIDFrom(ctx)
	if !ok || uid <= 0 {
		return false
	}
	return m.privateReadGuard(ctx, uid)
}

type cachedInt struct {
	value   int64
	expires time.Time
}

// New 构造媒体模块；authUser 由装配根注入，避免共享层直接依赖高阶 identity 模块。
func New(pool *db.Pool, storage ports.Storage, authUser func(ctx context.Context, token string) (int64, error), signKey []byte, settingsReg *settings.Registry) *Module {
	return &Module{pool: pool, storage: storage, authUser: authUser, signKey: signKey,
		counter:  ratelimit.NewMemoryCounter(),
		settings: settingsReg, configCache: make(map[string]cachedInt)}
}

func (m *Module) Name() string        { return "media" }
func (m *Module) Rank() module.Rank   { return module.RankShared }
func (m *Module) DependsOn() []string { return nil }

// intSetting 读取后台配置；未配置、读取失败或非正数时回退默认值。缓存 30 秒。
func (m *Module) intSetting(ctx context.Context, key string, def int64) int64 {
	if m.settings == nil {
		return def
	}
	now := time.Now()
	m.configMu.Lock()
	if c, ok := m.configCache[key]; ok && now.Before(c.expires) {
		m.configMu.Unlock()
		return c.value
	}
	m.configMu.Unlock()
	v, err := m.settings.Int(ctx, 1, key)
	if err != nil || v <= 0 {
		v = def
	}
	m.configMu.Lock()
	m.configCache[key] = cachedInt{value: v, expires: now.Add(30 * time.Second)}
	m.configMu.Unlock()
	return v
}

func (m *Module) maxSizeBytes(ctx context.Context) int64 {
	return m.intSetting(ctx, settingMaxBytes, defaultMaxSizeBytes)
}

func (m *Module) mediaURLTTL(ctx context.Context) time.Duration {
	return time.Duration(m.intSetting(ctx, settingURLTTLSeconds, defaultUserURLTTLSecond)) * time.Second
}

// Register 注册上传接口与孤儿清理任务。
func (m *Module) Register(r *module.Registry) error {
	r.Settings = append(r.Settings,
		settings.Schema{Key: settingMaxBytes, Type: settings.TypeInt, Default: strconv.Itoa(defaultMaxSizeBytes),
			Description: "单文件上传上限（字节）"},
		settings.Schema{Key: settingMaxDimension, Type: settings.TypeInt, Default: strconv.Itoa(defaultMaxDimension),
			Description: "图片单边最大像素"},
		settings.Schema{Key: settingMaxPixels, Type: settings.TypeInt, Default: strconv.Itoa(defaultMaxPixels),
			Description: "图片总像素上限（宽×高）"},
		settings.Schema{Key: settingUploadPerMinute, Type: settings.TypeInt, Default: strconv.Itoa(defaultUploadPerMinute),
			Description: "单账号每分钟上传次数"},
		settings.Schema{Key: settingURLPerMinute, Type: settings.TypeInt, Default: strconv.Itoa(defaultURLPerMinute),
			Description: "单账号每分钟获取媒体签名 URL 次数"},
		settings.Schema{Key: settingURLTTLSeconds, Type: settings.TypeInt, Default: strconv.Itoa(defaultUserURLTTLSecond),
			Description: "媒体签名 URL 有效期（秒）"},
	)
	r.Settings = append(r.Settings, blobstore.Schemas()...)
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/media/uploads", Handler: m.auth(m.handleUpload)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/media/upload", Handler: m.auth(m.handleUserUpload)},
		// 公开只读限制：客户端上传前预校验，避免与后台配置漂移。
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/media/limits", Handler: m.handleMediaLimits},
		// 小程序展示：先取短时签名 URL，再由 <Image> 直接加载（<Image> 不支持自定义请求头）
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/media/{id}", Handler: m.auth(m.handleUserURL)},
		// 批量换取签名 URL：列表/详情一次签名多张图，避免逐图请求
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/media/urls", Handler: m.auth(m.handleUserURLs)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/media/{id}/raw", Handler: m.handleUserRaw},
		// 后台：组织资质等材料上传与访问（运营管理）
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/media/uploads", Handler: m.handleAdminUpload, Admin: true, Perm: rbac.PermMediaWrite},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/media/upload", Handler: m.handleAdminMultipartUpload, Admin: true, Perm: rbac.PermMediaWrite},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/media/{id}", Handler: m.handleAdminURL, Admin: true, Perm: rbac.PermMediaRead},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/media/{id}/raw", Handler: m.handleAdminRaw, Admin: true, Perm: rbac.PermMediaRead},
		// 后台：统一存储配置状态、连接测试与用量
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/storage/status", Handler: m.handleStorageStatus, Admin: true, Perm: "ops:settings:read"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/storage/usage", Handler: m.handleStorageUsage, Admin: true, Perm: "ops:settings:read"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/storage/test", Handler: m.handleStorageTest, Admin: true, Perm: "ops:settings:read"},
	)
	// 孤儿文件定时清理（引用计数归零且超保留期 → 删对象 + 删行）
	r.Jobs = append(r.Jobs, module.JobDef{Name: "media.purge_orphans", Interval: 6 * time.Hour, Run: m.PurgeOrphans})
	return nil
}

// PurgeOrphans 清理孤儿文件（status=0 且超 7 天保留期）：先删对象存储，再删元数据。
func (m *Module) PurgeOrphans(ctx context.Context) error {
	rows, err := m.pool.Query(ctx, `
		SELECT id, bucket, object_key FROM med_file
		WHERE status=0 AND created_at < now() - interval '7 days' ORDER BY created_at LIMIT 200`)
	if err != nil {
		return err
	}
	type orphan struct {
		id     int64
		bucket string
		key    string
	}
	var list []orphan
	for rows.Next() {
		var o orphan
		if err := rows.Scan(&o.id, &o.bucket, &o.key); err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	for _, o := range list {
		if m.storage != nil {
			if err := m.storage.Delete(ctx, o.bucket, o.key); err != nil {
				continue // 对象删除失败保留元数据待下次重试
			}
		}
		if _, err := m.pool.Exec(ctx, `DELETE FROM med_blob WHERE file_id=$1`, o.id); err != nil {
			return err
		}
		if _, err := m.pool.Exec(ctx, `DELETE FROM med_file WHERE id=$1 AND status=0`, o.id); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) Migrations() string { return migrations }

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

// Upload 申请受限直传凭证（表单直传，policy 内约束 content-length-range）。
// 存储不支持表单直传时明确报错，让调用方走服务端上传——不再下发无法约束大小的 PUT 预签名地址。
func (m *Module) Upload(ctx context.Context, mime string, sizeBytes int64, purpose string) (contract.UploadTicket, error) {
	if !allowedMime[mime] {
		return contract.UploadTicket{}, fmt.Errorf("media: 仅允许 JPG/JPEG/PNG")
	}
	maxSize := m.maxSizeBytes(ctx)
	if sizeBytes > maxSize {
		return contract.UploadTicket{}, fmt.Errorf("media: 文件大小超出限制")
	}
	provider, ok := m.storage.(ports.PostPolicyProvider)
	if !ok {
		return contract.UploadTicket{}, fmt.Errorf("media: 当前存储不支持直传，请使用服务端上传接口")
	}
	id := ids.New()
	objectKey := fmt.Sprintf("%s/%d", purpose, id)
	if _, err := m.pool.Exec(ctx,
		`INSERT INTO med_file (id, bucket, object_key, mime, size_bytes, ref_count, status, created_at)
		 VALUES ($1,'default',$2,$3,$4,0,1,now())`, int64(id), objectKey, mime, sizeBytes); err != nil {
		return contract.UploadTicket{}, err
	}
	policy, err := provider.PostPolicy(ctx, "default", objectKey, mime, maxSize, 15*time.Minute)
	if err != nil {
		return contract.UploadTicket{}, err
	}
	return contract.UploadTicket{
		FileID: int64(id), UploadURL: policy.URL, Fields: policy.Fields,
		ExpiresAt: time.Now().Add(15 * time.Minute),
	}, nil
}

// URL 访问地址（spec 见 specs.go：缩略图/封面走 CDN 处理参数）。
func (m *Module) URL(ctx context.Context, fileID int64, spec string) (string, error) {
	sp, err := ResolveSpec(spec)
	if err != nil {
		return "", err
	}
	var bucket, key string
	if err := m.pool.QueryRow(ctx, `SELECT bucket, object_key FROM med_file WHERE id=$1`, fileID).Scan(&bucket, &key); err != nil {
		return "", err
	}
	if mon, ok := m.storage.(ports.StorageMonitor); ok && mon.IsLocal(ctx) {
		return m.localMediaURL(ctx, fileID), nil
	}
	return m.storage.URL(ctx, bucket, key, sp.ProviderOps)
}

// localMediaURL 本地目录走本站 file_id 签名路由，避免暴露磁盘路径。
func (m *Module) localMediaURL(ctx context.Context, fileID int64) string {
	exp := time.Now().Add(m.mediaURLTTL(ctx)).Unix()
	path := fmt.Sprintf("/api/mp/v1/media/%d/raw?exp=%d&sig=%s", fileID, exp, m.signMediaURL(fileID, exp))
	var base string
	if p, ok := m.storage.(interface{ PublicBase(context.Context) string }); ok {
		base = strings.TrimRight(p.PublicBase(ctx), "/")
	}
	return base + path
}

// verifyDirectUpload 直传兜底校验：预签名 PUT 只签了 Content-Type，约束不到 Content-Length，
// 客户端可以往存储里塞超大对象。绑定（首次被业务引用）时若能读到对象元信息就核一次；
// 读不到（本地开发、尚未上传、远端不支持 HEAD）不阻断，交给后续读取流程。
func (m *Module) verifyDirectUpload(ctx context.Context, fileID int64) error {
	st, ok := m.storage.(ports.ObjectStatter)
	if !ok {
		return nil
	}
	var bucket, key string
	if err := m.pool.QueryRow(ctx, `SELECT bucket, object_key FROM med_file WHERE id=$1`, fileID).
		Scan(&bucket, &key); err != nil {
		return err
	}
	info, err := st.StatObject(ctx, bucket, key)
	if err != nil {
		return nil
	}
	if limit := m.maxSizeBytes(ctx); info.Size > limit {
		return fmt.Errorf("media: 文件超过大小上限（%d > %d 字节）", info.Size, limit)
	}
	if ct := strings.ToLower(strings.TrimSpace(strings.Split(info.ContentType, ";")[0])); ct != "" && !allowedMime[ct] {
		return fmt.Errorf("media: 文件类型不允许（%s）", ct)
	}
	return nil
}

// Bind 引用计数 +1（owner_ref 为 jsonb：以 {"ref":"type:id"} 结构存储，兼容 EntityRef）。
func (m *Module) Bind(ctx context.Context, fileID int64, ownerRef string) error {
	// 直传（预签名 PUT）无法在签名里约束 Content-Length，绑定前若有能力就核一次实际大小与类型。
	if err := m.verifyDirectUpload(ctx, fileID); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"ref": ownerRef})
	if err != nil {
		return err
	}
	tag, err := m.pool.Exec(ctx,
		`UPDATE med_file SET ref_count=ref_count+1, status=1, owner_ref=$2::jsonb
		 WHERE id=$1 AND (owner_ref IS NULL OR owner_ref->>'ref'=$3)`, fileID, raw, ownerRef)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("media: 文件不属于当前主体")
	}
	return nil
}

// Own 设置私有材料归属，不改变引用计数。
func (m *Module) Own(ctx context.Context, fileID int64, ownerRef string) error {
	raw, err := json.Marshal(map[string]string{"ref": ownerRef})
	if err != nil {
		return err
	}
	tag, err := m.pool.Exec(ctx,
		`UPDATE med_file SET owner_ref=$2::jsonb
		 WHERE id=$1 AND (owner_ref IS NULL OR owner_ref->>'ref'=$3)`, fileID, raw, ownerRef)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("media: 文件不属于当前主体")
	}
	return nil
}

// Unbind 引用计数 -1，归零置孤儿待清理；只允许原绑定主体解绑。
func (m *Module) Unbind(ctx context.Context, fileID int64, ownerRef string) error {
	_, err := m.pool.Exec(ctx,
		`UPDATE med_file SET ref_count=ref_count-1,
			status=CASE WHEN ref_count-1<=0 THEN 0 ELSE status END
		 WHERE id=$1 AND ref_count>0 AND (owner_ref IS NULL OR owner_ref->>'ref'=$2)`, fileID, ownerRef)
	return err
}

// PurgeUnreferenced 立即删除无引用对象；有引用时保持原状。
func (m *Module) PurgeUnreferenced(ctx context.Context, fileID int64) error {
	var bucket, key string
	var refCount int
	if err := m.pool.QueryRow(ctx, `SELECT bucket,object_key,ref_count FROM med_file WHERE id=$1`, fileID).
		Scan(&bucket, &key, &refCount); err != nil {
		return nil // 已不存在
	}
	if refCount > 0 {
		return nil // 仍被引用，交给孤儿清理
	}
	if m.storage != nil {
		if err := m.storage.Delete(ctx, bucket, key); err != nil {
			return err
		}
	}
	_, _ = m.pool.Exec(ctx, `DELETE FROM med_blob WHERE file_id=$1`, fileID)
	_, err := m.pool.Exec(ctx, `DELETE FROM med_file WHERE id=$1 AND ref_count<=0`, fileID)
	return err
}

// handleUpload 申请预签名直传（契约：JSON body {filename, content_type, size}）。
func (m *Module) handleUpload(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil ||
		body.Filename == "" || body.ContentType == "" || body.Size <= 0 {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	ticket, err := m.Upload(req.Context(), body.ContentType, body.Size, "user")
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, err.Error())
		return
	}
	writeMediaData(w, map[string]any{
		"file_id":    strconv.FormatInt(ticket.FileID, 10),
		"upload_url": ticket.UploadURL,
		"expires_in": int(time.Until(ticket.ExpiresAt).Seconds()),
	})
}

// UploadBytes 本地落库上传（无对象存储时的资质材料兜底）。
func (m *Module) UploadBytes(ctx context.Context, _ string, mime string, data []byte) (int64, error) {
	if !allowedMime[mime] {
		return 0, fmt.Errorf("media: 仅允许 JPG/JPEG/PNG")
	}
	if len(data) == 0 || int64(len(data)) > m.maxSizeBytes(ctx) {
		return 0, fmt.Errorf("media: 文件大小超出限制")
	}
	// 以文件头为准，拒绝伪造 Content-Type；检测成功则用真实 MIME 覆盖声明值。
	detected := http.DetectContentType(data)
	if detected != "image/jpeg" && detected != "image/png" {
		return 0, fmt.Errorf("media: 文件内容不是有效图片")
	}
	mime = detected
	// 只读头部配置，避免解压整图；限制单边与总像素，防止压缩炸弹/超大图。
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, fmt.Errorf("media: 图片元数据无效")
	}
	maxDim := m.intSetting(ctx, settingMaxDimension, defaultMaxDimension)
	maxPixels := m.intSetting(ctx, settingMaxPixels, defaultMaxPixels)
	if int64(cfg.Width) > maxDim || int64(cfg.Height) > maxDim ||
		int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return 0, fmt.Errorf("media: 图片尺寸过大")
	}
	id := ids.New()
	objectKey := fmt.Sprintf("org/%d", id)
	if _, err := m.pool.Exec(ctx,
		`INSERT INTO med_file (id, bucket, object_key, mime, size_bytes, ref_count, status, created_at)
		 VALUES ($1,'default',$2,$3,$4,0,1,now())`, int64(id), objectKey, mime, len(data)); err != nil {
		return 0, err
	}
	if _, err := m.pool.Exec(ctx, `INSERT INTO med_blob (file_id, data) VALUES ($1,$2)`, int64(id), data); err != nil {
		return 0, err
	}
	return int64(id), nil
}

// Raw 读取本地落库文件。
func (m *Module) Raw(ctx context.Context, fileID int64) (string, []byte, error) {
	var mime string
	var data []byte
	if err := m.pool.QueryRow(ctx, `
		SELECT f.mime, b.data FROM med_file f JOIN med_blob b ON b.file_id=f.id WHERE f.id=$1`, fileID).
		Scan(&mime, &data); err != nil {
		return "", nil, err
	}
	return mime, data, nil
}

// BlobExists 是否有本地落库文件。
func (m *Module) BlobExists(ctx context.Context, fileID int64) bool {
	var n int
	err := m.pool.QueryRow(ctx, `SELECT count(1) FROM med_blob WHERE file_id=$1`, fileID).Scan(&n)
	return err == nil && n > 0
}

// 小程序图片 URL 有效期由后台配置；过期由前端重新申请。

func (m *Module) signMediaURL(fileID, exp int64) string {
	mac := hmac.New(sha256.New, m.signKey)
	_, _ = fmt.Fprintf(mac, "%d|%d", fileID, exp)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *Module) verifyMediaURL(fileID, exp int64, sig string) bool {
	if sig == "" || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(m.signMediaURL(fileID, exp)))
}

// handleUserURL 取图片短时访问地址（登录态接口；返回可被 <Image> 直接加载的签名 URL）。
func (m *Module) handleUserURL(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	if !m.allowURL(req.Context(), mediaUserID(req)) {
		writeMediaErr(w, http.StatusTooManyRequests, 429, "请求过于频繁")
		return
	}
	var ownerRef *string
	if err := m.pool.QueryRow(req.Context(), `SELECT owner_ref->>'ref' FROM med_file WHERE id=$1`, id).Scan(&ownerRef); err != nil {
		writeMediaErr(w, http.StatusNotFound, 404, "文件不存在")
		return
	}
	// 已绑定到 user:<id> 的私有文件（资质、证件材料等）只允许本人取 URL。
	if ownerRef != nil && strings.HasPrefix(*ownerRef, "user:") {
		ownerID, _ := strconv.ParseInt(strings.TrimPrefix(*ownerRef, "user:"), 10, 64)
		if ownerID == 0 || ownerID != mediaUserID(req) {
			slog.Warn("media private access denied", "viewer", mediaUserID(req), "owner", ownerID, "file_id", id)
			writeMediaErr(w, http.StatusForbidden, 403, "无权访问该文件")
			return
		}
		slog.Info("media private access", "viewer", mediaUserID(req), "file_id", id)
	}
	ttl := m.mediaURLTTL(req.Context())
	exp := time.Now().Add(ttl).Unix()
	writeMediaData(w, map[string]any{
		"url":        fmt.Sprintf("/media/%d/raw?exp=%d&sig=%s", id, exp, m.signMediaURL(id, exp)),
		"expires_in": int(ttl.Seconds()),
	})
}

// handleUserURLs 批量换取图片短时访问地址（POST /media/urls）。
// 详情/列表一次签名多张图，避免逐图各发一次请求（详情 6 张图原本 6 次往返）。
// 私有文件（owner_ref 以 user: 开头）仍只返回给本人；无权限的 id 直接跳过，不报错。
func (m *Module) handleUserURLs(w http.ResponseWriter, req *http.Request) {
	var body struct {
		FileIDs []string `json:"file_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	if len(body.FileIDs) > 30 {
		writeMediaErr(w, http.StatusBadRequest, 1, "单次最多 30 张")
		return
	}
	uid := mediaUserID(req)
	if !m.allowURL(req.Context(), uid) {
		writeMediaErr(w, http.StatusTooManyRequests, 429, "请求过于频繁")
		return
	}
	ids := make([]int64, 0, len(body.FileIDs))
	seen := make(map[int64]bool, len(body.FileIDs))
	for _, raw := range body.FileIDs {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	// 一次查询取归属，避免逐张回表
	allowed := make(map[int64]bool, len(ids))
	if len(ids) > 0 {
		rows, err := m.pool.Query(req.Context(),
			`SELECT id, COALESCE(owner_ref->>'ref','') FROM med_file WHERE id = ANY($1)`, ids)
		if err != nil {
			writeMediaErr(w, http.StatusInternalServerError, 9, "服务错误")
			return
		}
		for rows.Next() {
			var id int64
			var ref string
			if rows.Scan(&id, &ref) != nil {
				continue
			}
			if strings.HasPrefix(ref, "user:") {
				ownerID, _ := strconv.ParseInt(strings.TrimPrefix(ref, "user:"), 10, 64)
				allowed[id] = ownerID != 0 && ownerID == uid
			} else {
				allowed[id] = true
			}
		}
		rows.Close()
	}
	ttl := m.mediaURLTTL(req.Context())
	exp := time.Now().Add(ttl).Unix()
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if !allowed[id] {
			continue
		}
		items = append(items, map[string]any{
			"file_id":    strconv.FormatInt(id, 10),
			"url":        fmt.Sprintf("/media/%d/raw?exp=%d&sig=%s", id, exp, m.signMediaURL(id, exp)),
			"expires_in": int(ttl.Seconds()),
		})
	}
	writeMediaData(w, map[string]any{"items": items})
}

// handleUserRaw 校验签名后输出图片字节（无 Bearer：供 <Image> 直接加载）。
func (m *Module) handleUserRaw(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	exp, perr := strconv.ParseInt(req.URL.Query().Get("exp"), 10, 64)
	if err != nil || id == 0 || perr != nil || !m.verifyMediaURL(id, exp, req.URL.Query().Get("sig")) {
		writeMediaErr(w, http.StatusForbidden, 403, "链接已失效")
		return
	}
	mime, data, err := m.readFile(req.Context(), id)
	if err != nil {
		writeMediaErr(w, http.StatusNotFound, 404, "文件不存在")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = io.Copy(w, bytes.NewReader(data))
}

// readFile 读文件：优先本地落库（med_blob），否则回源对象存储。
func (m *Module) readFile(ctx context.Context, fileID int64) (string, []byte, error) {
	if mime, data, err := m.Raw(ctx, fileID); err == nil {
		return mime, data, nil
	}
	var mime, bucket, key string
	if err := m.pool.QueryRow(ctx, `SELECT mime, bucket, object_key FROM med_file WHERE id=$1`, fileID).
		Scan(&mime, &bucket, &key); err != nil {
		return "", nil, err
	}
	if m.storage == nil {
		return "", nil, fmt.Errorf("media: 文件不存在")
	}
	rc, err := m.storage.Open(ctx, bucket, key)
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()
	maxBytes := m.maxSizeBytes(ctx)
	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(data)) > maxBytes {
		return "", nil, fmt.Errorf("media: 文件过大")
	}
	return mime, data, nil
}

func (m *Module) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		h := req.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			writeMediaErr(w, http.StatusUnauthorized, 2, "未登录")
			return
		}
		if m.authUser == nil {
			writeMediaErr(w, http.StatusUnauthorized, 2, "未登录")
			return
		}
		uid, err := m.authUser(req.Context(), strings.TrimPrefix(h, "Bearer "))
		if err != nil || uid <= 0 {
			writeMediaErr(w, http.StatusUnauthorized, 2, "登录已失效")
			return
		}
		next(w, req.WithContext(context.WithValue(req.Context(), mediaUserKey{}, uid)))
	}
}

type mediaUserKey struct{}

func mediaUserID(req *http.Request) int64 {
	v, _ := req.Context().Value(mediaUserKey{}).(int64)
	return v
}

// urlWindow 已移除：窗口计数改由 ratelimit.WindowCounter 提供（可跨副本）。

// allowUpload 单账号每分钟上传次数由后台配置；计数在共享计数器里（配置 Redis 后跨副本）。
func (m *Module) allowUpload(ctx context.Context, uid int64) bool {
	limit := m.intSetting(ctx, settingUploadPerMinute, defaultUploadPerMinute)
	return m.hitWindow(ctx, "media:upload:"+strconv.FormatInt(uid, 10), limit)
}

// allowURL 单账号每分钟签名 URL 次数由后台配置，降低批量枚举风险。
func (m *Module) allowURL(ctx context.Context, uid int64) bool {
	limit := m.intSetting(ctx, settingURLPerMinute, defaultURLPerMinute)
	return m.hitWindow(ctx, "media:url:"+strconv.FormatInt(uid, 10), limit)
}

// hitWindow 计数并判定是否放行：计数故障放行（限流不应阻断上传）。
func (m *Module) hitWindow(ctx context.Context, key string, limit int64) bool {
	if limit <= 0 || m.counter == nil {
		return true
	}
	n, err := m.counter.Hit(ctx, key, time.Minute)
	if err != nil {
		slog.Warn("媒体限流计数失败，放行", "key", key, "err", err)
		return true
	}
	return n <= limit
}

func (m *Module) handleMediaLimits(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	writeMediaData(w, map[string]any{
		"max_bytes":     m.maxSizeBytes(ctx),
		"max_dimension": m.intSetting(ctx, settingMaxDimension, defaultMaxDimension),
		"max_pixels":    m.intSetting(ctx, settingMaxPixels, defaultMaxPixels),
	})
}

func (m *Module) handleUserUpload(w http.ResponseWriter, req *http.Request) {
	if !m.allowUpload(req.Context(), mediaUserID(req)) {
		writeMediaErr(w, http.StatusTooManyRequests, 429, "上传过于频繁")
		return
	}
	maxBytes := m.maxSizeBytes(req.Context())
	if err := req.ParseMultipartForm(maxBytes + (1 << 20)); err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, "上传参数错误")
		return
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, "缺少文件")
		return
	}
	defer file.Close()
	mime := header.Header.Get("Content-Type")
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		writeMediaErr(w, http.StatusBadRequest, 1, "文件大小超出限制")
		return
	}
	id, err := m.UploadBytes(req.Context(), header.Filename, mime, data)
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, err.Error())
		return
	}
	writeMediaData(w, map[string]any{"file_id": strconv.FormatInt(id, 10)})
}

func (m *Module) handleAdminMultipartUpload(w http.ResponseWriter, req *http.Request) {
	maxBytes := m.maxSizeBytes(req.Context())
	if err := req.ParseMultipartForm(maxBytes + (1 << 20)); err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, "上传参数错误")
		return
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, "缺少文件")
		return
	}
	defer file.Close()
	mime := header.Header.Get("Content-Type")
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		writeMediaErr(w, http.StatusBadRequest, 1, "文件大小超出限制")
		return
	}
	id, err := m.UploadBytes(req.Context(), header.Filename, mime, data)
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, err.Error())
		return
	}
	writeMediaData(w, map[string]any{"file_id": strconv.FormatInt(id, 10)})
}

func (m *Module) handleAdminRaw(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	// 私有材料（绑定 user:<id> 的证件/资质）需额外的认证审核权限，避免任意后台角色按 ID 遍历
	if !m.adminReadable(req.Context(), id) {
		writeMediaErr(w, http.StatusForbidden, 3, "无权访问该文件")
		return
	}
	mime, data, err := m.Raw(req.Context(), id)
	if err != nil {
		writeMediaErr(w, http.StatusNotFound, 9, "文件不存在")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = io.Copy(w, bytes.NewReader(data))
}

func (m *Module) handleAdminUpload(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil ||
		body.Filename == "" || body.ContentType == "" || body.Size <= 0 {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	ticket, err := m.Upload(req.Context(), body.ContentType, body.Size, "org")
	if err != nil {
		writeMediaErr(w, http.StatusBadRequest, 1, err.Error())
		return
	}
	writeMediaData(w, map[string]any{
		"file_id": strconv.FormatInt(ticket.FileID, 10), "upload_url": ticket.UploadURL,
		"expires_in": int(time.Until(ticket.ExpiresAt).Seconds()),
	})
}

func (m *Module) handleAdminURL(w http.ResponseWriter, req *http.Request) {
	id, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeMediaErr(w, http.StatusBadRequest, 1, "参数错误")
		return
	}
	if !m.adminReadable(req.Context(), id) {
		writeMediaErr(w, http.StatusForbidden, 3, "无权访问该文件")
		return
	}
	if m.BlobExists(req.Context(), id) {
		writeMediaData(w, map[string]any{"url": fmt.Sprintf("/api/admin/v1/media/%d/raw", id)})
		return
	}
	url, err := m.URL(req.Context(), id, "orig")
	if err != nil {
		writeMediaErr(w, http.StatusNotFound, 9, "文件不存在")
		return
	}
	writeMediaData(w, map[string]any{"url": url})
}

type localUsageProvider interface {
	LocalUsage(ctx context.Context) (bytes, objects int64, ok bool)
}

type publicBaseProvider interface {
	PublicBase(ctx context.Context) string
}

func (m *Module) handleStorageStatus(w http.ResponseWriter, req *http.Request) {
	mon, ok := m.storage.(ports.StorageMonitor)
	if !ok {
		writeMediaErr(w, http.StatusNotImplemented, 9, "当前存储不支持状态检测")
		return
	}
	writeMediaData(w, m.storagePayload(req.Context(), mon.Status(req.Context())))
}

func (m *Module) handleStorageTest(w http.ResponseWriter, req *http.Request) {
	mon, ok := m.storage.(ports.StorageMonitor)
	if !ok {
		writeMediaErr(w, http.StatusNotImplemented, 9, "当前存储不支持连接测试")
		return
	}
	writeMediaData(w, m.storagePayload(req.Context(), mon.Test(req.Context())))
}

func (m *Module) handleStorageUsage(w http.ResponseWriter, req *http.Request) {
	var totalBytes, activeBytes int64
	var totalCount, activeCount int64
	_ = m.pool.QueryRow(req.Context(), `
		SELECT COALESCE(sum(size_bytes),0), count(*),
		       COALESCE(sum(size_bytes) FILTER (WHERE status=1),0),
		       count(*) FILTER (WHERE status=1)
		FROM med_file`).Scan(&totalBytes, &totalCount, &activeBytes, &activeCount)
	payload := map[string]any{
		"platform_bytes": totalBytes, "platform_files": totalCount,
		"active_bytes": activeBytes, "active_files": activeCount,
	}
	if up, ok := m.storage.(localUsageProvider); ok {
		if b, n, ok := up.LocalUsage(req.Context()); ok {
			payload["local_bytes"] = b
			payload["local_files"] = n
		}
	}
	writeMediaData(w, payload)
}

func (m *Module) storagePayload(ctx context.Context, st ports.StorageStatus) map[string]any {
	out := map[string]any{
		"provider": st.Provider, "bucket": st.Bucket, "region": st.Region, "root": st.Root,
		"connected": st.Connected, "configured": st.Configured, "message": st.Message,
		"latency_ms": st.LatencyMS, "checked_at": st.CheckedAt,
	}
	if p, ok := m.storage.(publicBaseProvider); ok {
		out["public_base_url"] = p.PublicBase(ctx)
	}
	return out
}

func writeMediaData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeMediaErr(w http.ResponseWriter, status, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}

var _ contract.Facade = (*Module)(nil)
