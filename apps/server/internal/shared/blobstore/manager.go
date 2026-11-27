// Package blobstore 统一存储路由：后台可切换本地目录 / 阿里云 OSS / 腾讯云 COS。
// 配置项保存在 sys_settings，运行中按短 TTL 重新加载，无需重启。
package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"catcube/internal/adapters/cos"
	"catcube/internal/adapters/local"
	"catcube/internal/adapters/oss"
	"catcube/internal/kernel/settings"
	"catcube/internal/ports"
)

const (
	KeyProvider     = "storage.provider" // local/oss/cos
	KeyLocalPath    = "storage.local.path"
	KeyPublicBase   = "storage.public_base_url"
	KeyOSSEndpoint  = "storage.oss.endpoint"
	KeyOSSBucket    = "storage.oss.bucket"
	KeyOSSAK        = "storage.oss.ak"
	KeyOSSSK        = "storage.oss.sk"
	KeyOSSCDNHost   = "storage.oss.cdn_host"
	KeyCOSSecretID  = "storage.cos.secret_id"
	KeyCOSSecretKey = "storage.cos.secret_key"
	KeyCOSBucket    = "storage.cos.bucket"
	KeyCOSRegion    = "storage.cos.region"
	KeyCOSDomain    = "storage.cos.domain"
)

const defaultLocalPath = "/data/oss"

// Options 环境变量兜底（后台未配置时使用；生产默认 oss，开发默认 local）。
type Options struct {
	DefaultProvider string
	LocalPath       string
	OSSEndpoint     string
	OSSBucket       string
	OSS_AK          string
	OSS_SK          string
	OSSCDNHost      string
	COSSecretID     string
	COSSecretKey    string
	COSBucket       string
	COSRegion       string
	COSDomain       string
	PublicBase      string
}

type config struct {
	provider   string
	localPath  string
	publicBase string
	oss        ossConfig
	cos        cosConfig
}

type ossConfig struct {
	endpoint, bucket, ak, sk, cdnHost string
}

type cosConfig struct {
	secretID, secretKey, bucket, region, domain string
}

type cached struct {
	cfg     config
	expires time.Time
}

// Manager 统一存储路由，实现 ports.Storage 与 ports.StorageMonitor。
type Manager struct {
	settings *settings.Registry
	env      Options
	mu       sync.Mutex
	cache    *cached
}

func New(reg *settings.Registry, env Options) *Manager {
	if strings.TrimSpace(env.DefaultProvider) == "" {
		env.DefaultProvider = "local"
	}
	return &Manager{settings: reg, env: env}
}

// Schemas 后台配置项声明。
func Schemas() []settings.Schema {
	return []settings.Schema{
		{Key: KeyProvider, Type: settings.TypeString, Default: "", Description: "存储方式：local=本地目录，oss=阿里云 OSS，cos=腾讯云 COS"},
		{Key: KeyLocalPath, Type: settings.TypeString, Default: "", Description: "本地目录绝对路径（local 时必填）"},
		{Key: KeyPublicBase, Type: settings.TypeString, Default: "", Description: "本地目录对外访问前缀，例如 https://bjmpf.com（可选）"},
		{Key: KeyOSSEndpoint, Type: settings.TypeString, Default: "", Description: "阿里云 OSS Endpoint，例如 https://oss-cn-hangzhou.aliyuncs.com"},
		{Key: KeyOSSBucket, Type: settings.TypeString, Default: "", Description: "阿里云 OSS Bucket"},
		{Key: KeyOSSAK, Type: settings.TypeString, Default: "", Description: "阿里云 OSS AccessKey ID", Sensitive: true},
		{Key: KeyOSSSK, Type: settings.TypeString, Default: "", Description: "阿里云 OSS AccessKey Secret", Sensitive: true},
		{Key: KeyOSSCDNHost, Type: settings.TypeString, Default: "", Description: "阿里云 OSS CDN 域名（可选）"},
		{Key: KeyCOSSecretID, Type: settings.TypeString, Default: "", Description: "腾讯云 COS SecretId", Sensitive: true},
		{Key: KeyCOSSecretKey, Type: settings.TypeString, Default: "", Description: "腾讯云 COS SecretKey", Sensitive: true},
		{Key: KeyCOSBucket, Type: settings.TypeString, Default: "", Description: "腾讯云 COS Bucket，例如 catcube-1250000000"},
		{Key: KeyCOSRegion, Type: settings.TypeString, Default: "", Description: "腾讯云 COS Region，例如 ap-guangzhou"},
		{Key: KeyCOSDomain, Type: settings.TypeString, Default: "", Description: "腾讯云 COS 自定义/CDN 域名（可选）"},
	}
}

func (m *Manager) get(ctx context.Context, key string) string {
	if m.settings == nil {
		return ""
	}
	v, err := m.settings.Get(ctx, 1, key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

func (m *Manager) load(ctx context.Context, force bool) (config, error) {
	now := time.Now()
	m.mu.Lock()
	if !force && m.cache != nil && now.Before(m.cache.expires) {
		c := m.cache.cfg
		m.mu.Unlock()
		return c, nil
	}
	m.mu.Unlock()

	provider := strings.ToLower(m.get(ctx, KeyProvider))
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(m.env.DefaultProvider))
	}
	if provider == "" {
		provider = "local"
	}
	c := config{
		provider:   provider,
		localPath:  firstNonEmpty(m.get(ctx, KeyLocalPath), m.env.LocalPath, defaultLocalPath),
		publicBase: firstNonEmpty(m.get(ctx, KeyPublicBase), m.env.PublicBase),
		oss: ossConfig{
			endpoint: firstNonEmpty(m.get(ctx, KeyOSSEndpoint), m.env.OSSEndpoint),
			bucket:   firstNonEmpty(m.get(ctx, KeyOSSBucket), m.env.OSSBucket),
			ak:       firstNonEmpty(m.get(ctx, KeyOSSAK), m.env.OSS_AK),
			sk:       firstNonEmpty(m.get(ctx, KeyOSSSK), m.env.OSS_SK),
			cdnHost:  firstNonEmpty(m.get(ctx, KeyOSSCDNHost), m.env.OSSCDNHost),
		},
		cos: cosConfig{
			secretID:  firstNonEmpty(m.get(ctx, KeyCOSSecretID), m.env.COSSecretID),
			secretKey: firstNonEmpty(m.get(ctx, KeyCOSSecretKey), m.env.COSSecretKey),
			bucket:    firstNonEmpty(m.get(ctx, KeyCOSBucket), m.env.COSBucket),
			region:    firstNonEmpty(m.get(ctx, KeyCOSRegion), m.env.COSRegion),
			domain:    firstNonEmpty(m.get(ctx, KeyCOSDomain), m.env.COSDomain),
		},
	}
	switch provider {
	case "local":
		if c.localPath == "" {
			return c, fmt.Errorf("storage: 本地目录未配置")
		}
	case "oss":
		if c.oss.endpoint == "" || c.oss.bucket == "" || c.oss.ak == "" || c.oss.sk == "" {
			return c, fmt.Errorf("storage: 阿里云 OSS 配置不完整")
		}
	case "cos":
		if c.cos.secretID == "" || c.cos.secretKey == "" || c.cos.bucket == "" || c.cos.region == "" {
			return c, fmt.Errorf("storage: 腾讯云 COS 配置不完整")
		}
	default:
		return c, fmt.Errorf("storage: 不支持的存储方式 %q", provider)
	}
	m.mu.Lock()
	m.cache = &cached{cfg: c, expires: now.Add(5 * time.Second)}
	m.mu.Unlock()
	return c, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func (m *Manager) adapter(c config) (ports.Storage, error) {
	switch c.provider {
	case "local":
		return local.New(c.localPath)
	case "oss":
		return oss.NewClient(c.oss.endpoint, c.oss.bucket, c.oss.cdnHost, c.oss.ak, c.oss.sk), nil
	case "cos":
		return cos.New(c.cos.bucket, c.cos.region, c.cos.domain, c.cos.secretID, c.cos.secretKey), nil
	default:
		return nil, fmt.Errorf("storage: 不支持的存储方式 %q", c.provider)
	}
}

func (m *Manager) current(ctx context.Context) (ports.Storage, error) {
	c, err := m.load(ctx, false)
	if err != nil {
		return nil, err
	}
	return m.adapter(c)
}

func (m *Manager) PresignUpload(ctx context.Context, bucket, objectKey, mime string, ttl time.Duration) (string, error) {
	s, err := m.current(ctx)
	if err != nil {
		return "", err
	}
	return s.PresignUpload(ctx, bucket, objectKey, mime, ttl)
}

func (m *Manager) URL(ctx context.Context, bucket, objectKey, spec string) (string, error) {
	s, err := m.current(ctx)
	if err != nil {
		return "", err
	}
	return s.URL(ctx, bucket, objectKey, spec)
}

func (m *Manager) Put(ctx context.Context, bucket, objectKey string, r io.Reader) error {
	s, err := m.current(ctx)
	if err != nil {
		return err
	}
	return s.Put(ctx, bucket, objectKey, r)
}

func (m *Manager) Open(ctx context.Context, bucket, objectKey string) (io.ReadCloser, error) {
	s, err := m.current(ctx)
	if err != nil {
		return nil, err
	}
	return s.Open(ctx, bucket, objectKey)
}

func (m *Manager) Delete(ctx context.Context, bucket, objectKey string) error {
	s, err := m.current(ctx)
	if err != nil {
		return err
	}
	return s.Delete(ctx, bucket, objectKey)
}

func (m *Manager) IsLocal(ctx context.Context) bool {
	c, err := m.load(ctx, false)
	return err == nil && c.provider == "local"
}

func (m *Manager) statusBase(c config) ports.StorageStatus {
	st := ports.StorageStatus{Provider: c.provider, Configured: true, CheckedAt: time.Now()}
	switch c.provider {
	case "local":
		st.Root = c.localPath
	case "oss":
		st.Bucket = c.oss.bucket
	case "cos":
		st.Bucket = c.cos.bucket
		st.Region = c.cos.region
	}
	return st
}

// Status 只检查配置与本地目录；远端连接请调用 Test。
func (m *Manager) Status(ctx context.Context) ports.StorageStatus {
	c, err := m.load(ctx, false)
	if err != nil {
		return ports.StorageStatus{Provider: c.provider, Configured: false, Message: err.Error(), CheckedAt: time.Now()}
	}
	st := m.statusBase(c)
	if c.provider != "local" {
		st.Message = "配置已加载，点击测试连接检查远端可用性"
		return st
	}
	if err := os.MkdirAll(c.localPath, 0o755); err != nil {
		st.Message = "本地目录不可用: " + err.Error()
		return st
	}
	f, err := os.CreateTemp(c.localPath, ".storage-check-")
	if err != nil {
		st.Message = "本地目录不可写: " + err.Error()
		return st
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	st.Connected = true
	st.Message = "本地目录可读写"
	return st
}

// Test 执行一次真实写入+删除，验证凭证与桶权限。
func (m *Manager) Test(ctx context.Context) ports.StorageStatus {
	c, err := m.load(ctx, true)
	if err != nil {
		return ports.StorageStatus{Provider: c.provider, Configured: false, Message: err.Error(), CheckedAt: time.Now()}
	}
	st := m.statusBase(c)
	start := time.Now()
	s, err := m.adapter(c)
	if err == nil {
		key := ".healthcheck/" + fmt.Sprintf("%d", time.Now().UnixNano())
		err = s.Put(ctx, "default", key, strings.NewReader("catcube-storage-check"))
		if err == nil {
			err = s.Delete(ctx, "default", key)
		}
	}
	st.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		st.Connected = false
		st.Message = err.Error()
		slog.Warn("存储连接测试失败", "provider", c.provider, "err", err)
		return st
	}
	st.Connected = true
	st.Message = "连接正常，读写成功"
	return st
}

// LocalUsage 读取当前本地目录用量（非 local 返回 nil）。
func (m *Manager) LocalUsage(ctx context.Context) (bytes, objects int64, ok bool) {
	c, err := m.load(ctx, false)
	if err != nil || c.provider != "local" {
		return 0, 0, false
	}
	ls, err := local.New(c.localPath)
	if err != nil {
		return 0, 0, false
	}
	b, n, err := ls.Usage()
	if err != nil {
		return 0, 0, false
	}
	return b, n, true
}

// PublicBase 本地存储的对外前缀。
func (m *Manager) PublicBase(ctx context.Context) string {
	c, err := m.load(ctx, false)
	if err != nil {
		return ""
	}
	return c.publicBase
}

// ResolveLocalKey 只用于确认本地路径存在（诊断）。
func (m *Manager) ResolveLocalKey(ctx context.Context, key string) (string, error) {
	c, err := m.load(ctx, false)
	if err != nil {
		return "", err
	}
	if c.provider != "local" {
		return "", errors.New("storage: 非本地存储")
	}
	return filepath.Join(c.localPath, filepath.FromSlash(strings.TrimLeft(key, "/"))), nil
}
