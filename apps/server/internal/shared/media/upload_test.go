package media

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"catcube/internal/ports"
)

// noPostStorage 只实现基础 Storage，不提供 PostPolicy（模拟本地目录存储）。
type noPostStorage struct{}

func (noPostStorage) PresignUpload(context.Context, string, string, string, time.Duration) (string, error) {
	return "https://example.com/put", nil
}
func (noPostStorage) URL(context.Context, string, string, string) (string, error) { return "", nil }
func (noPostStorage) Put(context.Context, string, string, io.Reader) error        { return nil }
func (noPostStorage) Open(context.Context, string, string) (io.ReadCloser, error) { return nil, nil }
func (noPostStorage) Delete(context.Context, string, string) error                { return nil }

var _ ports.Storage = noPostStorage{}

// TestUploadRejectsStorageWithoutPostPolicy 存储不支持受限表单直传时必须明确报错，
// 而不是退回"无大小约束"的 PUT 预签名地址（S-11）。
func TestUploadRejectsStorageWithoutPostPolicy(t *testing.T) {
	m := &Module{storage: noPostStorage{}}
	_, err := m.Upload(context.Background(), "image/png", 1024, "user")
	if err == nil {
		t.Fatal("应拒绝不支持的存储")
	}
	if !strings.Contains(err.Error(), "不支持直传") {
		t.Fatalf("错误信息应提示走服务端上传，实际: %v", err)
	}
}

// TestUploadValidatesMime 先拦 MIME，再判断存储能力（不因存储能力掩盖参数错误）。
func TestUploadValidatesMime(t *testing.T) {
	m := &Module{storage: noPostStorage{}}
	if _, err := m.Upload(context.Background(), "text/html", 1024, "user"); err == nil {
		t.Fatal("非图片类型应拒绝")
	} else if !strings.Contains(err.Error(), "仅允许") {
		t.Fatalf("MIME 错误应优先返回，实际: %v", err)
	}
}
