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
