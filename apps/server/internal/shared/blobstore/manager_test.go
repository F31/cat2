package blobstore

import (
	"context"
	"testing"

	"catcube/internal/kernel/settings"
)

func TestLocalManagerStatusAndTest(t *testing.T) {
	reg := settings.NewRegistry(nil)
	reg.Register(Schemas())
	m := New(reg, Options{DefaultProvider: "local", LocalPath: t.TempDir()})
	st := m.Status(context.Background())
	if !st.Connected || st.Provider != "local" {
		t.Fatalf("本地状态异常: %+v", st)
	}
	st = m.Test(context.Background())
	if !st.Connected {
		t.Fatalf("本地连接测试失败: %+v", st)
	}
	if !m.IsLocal(context.Background()) {
		t.Fatal("IsLocal 应为 true")
	}
}
