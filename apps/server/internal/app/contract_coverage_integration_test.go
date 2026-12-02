//go:build integration

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"catcube/internal/kernel/module"
)

// TestIntegrationOpenAPICoversAllRoutes 契约完整性：对外路由必须在 OpenAPI 里声明路径。
//
// 既有的 TestIntegrationAdminOpenAPICoversRoutes 只遍历「带权限点的后台模块路由」，
// 因此会漏掉：C 端（mp）全部路由、以及 wire 直接注册的后台路由（登录/me/菜单）。
// 这个用例把这两块补齐：模块注册表里非 Admin 的路由必须出现在 mp.yaml，
// 后台 wire 级路由必须出现在 admin.yaml。
func TestIntegrationOpenAPICoversAllRoutes(t *testing.T) {
	h := newTestApp(t)
	mpText := readOpenAPIDoc(t, "mp.yaml")
	adminText := readOpenAPIDoc(t, "admin.yaml")

	var missingMP []string
	for _, m := range h.app.Modules {
		reg := module.NewRegistry(m.Name())
		if err := m.Register(reg); err != nil {
			t.Fatalf("模块 %s 重新注册失败: %v", m.Name(), err)
		}
		for _, rt := range reg.Routes {
			if rt.Admin || !strings.HasPrefix(rt.Path, "/api/mp/v1") {
				continue
			}
			rel := strings.TrimPrefix(rt.Path, "/api/mp/v1")
			if !strings.Contains(mpText, "\n  "+rel+":") {
				missingMP = append(missingMP, rt.Path)
			}
		}
	}
	if len(missingMP) > 0 {
		t.Fatalf("mp.yaml 缺少路由（%d）：%v", len(missingMP), missingMP)
	}

	// 后台 wire 级路由（直接挂在 mux 上，不在模块注册表）
	for _, p := range []string{
		"/auth/password", "/auth/password/change", "/auth/password/reset", "/auth/password/reset/code",
		"/auth/step-up", "/auth/step-up/code", "/menus", "/me",
	} {
		if !strings.Contains(adminText, "\n  "+p+":") {
			t.Errorf("admin.yaml 缺少后台路由: %s", p)
		}
	}
}

func readOpenAPIDoc(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(contractsDir(t, "openapi"), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
