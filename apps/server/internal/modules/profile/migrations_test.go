package profile

import (
	"strings"
	"testing"
)

// 入驻必须由用户主动选择身份并提交资料；迁移中不得自动把存量名片回填为“已入驻”。
func TestMigrationsDoNotAutoApproveOnboarding(t *testing.T) {
	if strings.Contains(migrations, "INSERT INTO prf_onboarding") {
		t.Fatal("profile 迁移不得自动创建已通过的入驻记录（会造成未选择身份却被入驻）")
	}
}
