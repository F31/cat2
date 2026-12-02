package local

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestLocalStorePutOpenDeleteUsage(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Put(ctx, "default", "a/b.txt", strings.NewReader("hello")); err != nil {
		t.Fatal(err)
	}
	rc, err := s.Open(ctx, "default", "a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "hello" {
		t.Fatalf("内容错误: %q", b)
	}
	bytes, objects, err := s.Usage()
	if err != nil || bytes != 5 || objects != 1 {
		t.Fatalf("用量错误: bytes=%d objects=%d err=%v", bytes, objects, err)
	}
	if err := s.Delete(ctx, "default", "a/b.txt"); err != nil {
		t.Fatal(err)
	}
}

// TestStatObject 直传兜底校验：本地目录也要能读到对象大小与类型。
func TestStatObject(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Put(ctx, "default", "img/a.png", strings.NewReader("0123456789")); err != nil {
		t.Fatal(err)
	}
	info, err := s.StatObject(ctx, "default", "img/a.png")
	if err != nil {
		t.Fatalf("StatObject: %v", err)
	}
	if info.Size != 10 {
		t.Fatalf("Size = %d，期望 10", info.Size)
	}
	if info.ContentType == "" {
		t.Fatal("应按扩展名推断出 Content-Type")
	}
	if _, err := s.StatObject(ctx, "default", "img/missing.png"); err == nil {
		t.Fatal("不存在的对象应返回错误")
	}
}
