package authctx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"catcube/internal/kernel/adminauth"
)

func TestBearer(t *testing.T) {
	cases := []struct{ header, want string }{
		{"", ""},
		{"Bearer abc", "abc"},
		{"Bearer  abc  ", "abc"},
		{"bearer abc", ""}, // 大小写不符
		{"Token abc", ""},  // 前缀不符
		{"Bearer", ""},     // 缺令牌
		{"Bearer ", ""},    // 空令牌
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		if got := Bearer(req); got != c.want {
			t.Fatalf("Bearer(%q) = %q，期望 %q", c.header, got, c.want)
		}
	}
}

func TestWithUserIDRoundTrip(t *testing.T) {
	ctx := WithUserID(context.Background(), 42)
	if got := UserID(ctx); got != 42 {
		t.Fatalf("UserID = %d，期望 42", got)
	}
	if got := UserID(context.Background()); got != 0 {
		t.Fatalf("空上下文应为 0，实际 %d", got)
	}
}

// TestUserIDAdminFallback 后台管理员身份（adminauth 注入）也应能被模块读到：
// 部分路由在模块内同时承载前台会话与后台管理员身份。
func TestUserIDAdminFallback(t *testing.T) {
	ctx := adminauth.WithUserID(context.Background(), 7)
	if got := UserID(ctx); got != 7 {
		t.Fatalf("应回退读取管理员身份，实际 %d", got)
	}
	// 前台身份优先
	ctx = WithUserID(ctx, 9)
	if got := UserID(ctx); got != 9 {
		t.Fatalf("前台身份应优先，实际 %d", got)
	}
}

// TestUserIDZeroFallsBackToAdmin 显式注入 0（游客）时，若上下文里还有管理员身份则回退到它。
// 这是各模块旧实现的既有行为，这里显式固化，避免后续改动无意改变。
func TestUserIDZeroFallsBackToAdmin(t *testing.T) {
	ctx := WithUserID(adminauth.WithUserID(context.Background(), 7), 0)
	if got := UserID(ctx); got != 7 {
		t.Fatalf("当前实现下 0 会回退到管理员身份（既有行为），实际 %d", got)
	}
}
