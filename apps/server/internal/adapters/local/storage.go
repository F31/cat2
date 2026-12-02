// Package local 本地目录存储适配器：用于后台选择“本地目录”时的生产/内测部署。
// 对象按 <root>/<bucket>/<key> 落盘；公网访问由 media 模块的签名路由提供。
package local

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"catcube/internal/ports"
)

// Store 本地目录存储。
type Store struct {
	root string
}

func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("local storage: 目录不能为空")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("local storage: 创建目录失败: %w", err)
	}
	return &Store{root: abs}, nil
}

func (s *Store) Root() string { return s.root }

func (s *Store) path(bucket, key string) (string, error) {
	cleanBucket := filepath.Clean(strings.TrimSpace(bucket))
	if cleanBucket == "." || cleanBucket == "" || strings.Contains(cleanBucket, "..") || filepath.IsAbs(cleanBucket) {
		cleanBucket = "default"
	}
	cleanKey := filepath.Clean(filepath.FromSlash(strings.TrimLeft(key, "/")))
	if cleanKey == "." || strings.HasPrefix(cleanKey, "..") || filepath.IsAbs(cleanKey) {
		return "", fmt.Errorf("local storage: 非法对象键")
	}
	p := filepath.Join(s.root, cleanBucket, cleanKey)
	rel, err := filepath.Rel(s.root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("local storage: 路径越界")
	}
	return p, nil
}

func (s *Store) PresignUpload(context.Context, string, string, string, time.Duration) (string, error) {
	return "", fmt.Errorf("local storage: 本地目录请使用服务端上传接口")
}

// StatObject 读取本地对象元信息（直传兜底校验用）。
func (s *Store) StatObject(_ context.Context, bucket, key string) (ports.ObjectInfo, error) {
	p, err := s.path(bucket, key)
	if err != nil {
		return ports.ObjectInfo{}, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return ports.ObjectInfo{}, err
	}
	return ports.ObjectInfo{Size: st.Size(), ContentType: mime.TypeByExtension(filepath.Ext(p))}, nil
}

var _ ports.ObjectStatter = (*Store)(nil)

func (s *Store) URL(_ context.Context, _ string, _ string, _ string) (string, error) {
	// 本地对象必须经 media 的 file_id 签名路由访问，media.URL 会特殊处理。
	return "", nil
}

func (s *Store) Put(_ context.Context, bucket, key string, r io.Reader) error {
	p, err := s.path(bucket, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}

func (s *Store) Open(_ context.Context, bucket, key string) (io.ReadCloser, error) {
	p, err := s.path(bucket, key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (s *Store) Delete(_ context.Context, bucket, key string) error {
	p, err := s.path(bucket, key)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Usage 统计本地目录对象数与字节数（不跟随符号链接）。
func (s *Store) Usage() (bytes int64, objects int64, err error) {
	err = filepath.WalkDir(s.root, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		bytes += info.Size()
		objects++
		return nil
	})
	return bytes, objects, err
}
