package rbac

import "testing"

// TestModuleVisibleGovernancePrefix L-2：只持有 governance:* 的主体也必须看到
// 用户/组织/身份变更等菜单（这些菜单的模块名是 identity/profile/trust，权限前缀却是 governance）。
func TestModuleVisibleGovernancePrefix(t *testing.T) {
	permSet := map[string]bool{"governance:user:read": true}
	for _, m := range []string{"identity", "trust", "profile", "ops"} {
		if !ModuleVisible(m, permSet) {
			t.Fatalf("持有 governance:user:read 应能看到 %s 菜单", m)
		}
	}
	if ModuleVisible("trade", permSet) {
		t.Fatal("不应因 governance 权限看到 trade 菜单")
	}
}

// TestModuleVisibleVerifyPrefix 认证审核权限覆盖 verify 与 content（认证标识挂在内容分组下）。
func TestModuleVisibleVerifyPrefix(t *testing.T) {
	permSet := map[string]bool{"verify:cert:review": true}
	if !ModuleVisible("verify", permSet) {
		t.Fatal("verify:cert:review 应能看到 verify 菜单")
	}
	if ModuleVisible("identity", permSet) {
		t.Fatal("不应因 verify 权限看到用户管理菜单")
	}
}

// TestModuleVisibleUnknownModule 未登记的模块退化为同名前缀匹配。
func TestModuleVisibleUnknownModule(t *testing.T) {
	if !ModuleVisible("custom", map[string]bool{"custom:read": true}) {
		t.Fatal("未登记模块应退化为同名前缀")
	}
	if ModuleVisible("custom", map[string]bool{"content:read": true}) {
		t.Fatal("无相关权限时不应可见")
	}
}

// TestModuleVisibleChannelForOps 渠道运营权限在 ops 分组下也应有入口。
func TestModuleVisibleChannelForOps(t *testing.T) {
	if !ModuleVisible("ops", map[string]bool{"channel:operator:review": true}) {
		t.Fatal("渠道权限应能看到 ops 菜单（渠道设置在运营分组）")
	}
}
