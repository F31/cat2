//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"catcube/pkg/ids"
)

// TestV26Acceptance 覆盖 V2.6 验收清单中可服务端验证的规则（A1~A10）。
// 运行：CATCUBE_TEST_DATABASE_URL=... go test -tags=integration ./internal/app -run TestV26Acceptance -v
func TestV26Acceptance(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()

	uA, _ := loginUser(t, h)    // 被关注/被查看对象
	uB, tokB := loginUser(t, h) // 待入驻用户
	_, adminTok := loginAdmin(t, h)

	// 辅助：提交入驻并通过审核
	onboardAndApprove := func(uid int64, tok string) {
		t.Helper()
		status, env := h.do(http.MethodPost, "/api/mp/v1/onboarding", tok, map[string]any{
			"identity_type": 1, "name": "测试用户", "region_code": "310000",
			"industry_codes": []string{"A01"}, "need_codes": []string{"N1"},
			"identity_tag": "投资人", "intro": "集成测试",
		})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("提交入驻失败: %d %+v", status, env)
		}
		_, env = h.do(http.MethodGet, "/api/admin/v1/onboardings?status=0&limit=100", adminTok, nil)
		var list struct {
			Items []struct {
				ID     int64 `json:"id,string"`
				UserID int64 `json:"user_id,string"`
			} `json:"items"`
		}
		_ = json.Unmarshal(env.Data, &list)
		var id int64
		for _, it := range list.Items {
			if it.UserID == uid {
				id = it.ID
			}
		}
		if id == 0 {
			t.Fatalf("未找到待审入驻记录: uid=%d", uid)
		}
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/onboardings/%d/decide", id), adminTok,
			map[string]any{"pass": true}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("通过入驻失败: %d %+v", status, env)
		}
	}
	// 辅助：直接落一条已通过实名（避免依赖 OCR/人工流程）
	seedRealname := func(uid int64) {
		t.Helper()
		_, err := h.app.Pool.Exec(ctx, `
			INSERT INTO vfy_certification (id, user_id, cert_type, status, reviewed_at)
			VALUES ($1,$2,1,1,now())`, int64(ids.New()), uid)
		if err != nil {
			t.Fatalf("写入实名失败: %v", err)
		}
	}

	t.Run("A1_未入驻关注被拒", func(t *testing.T) {
		status, env := h.do(http.MethodPost, "/api/mp/v1/follows", tokB, map[string]any{"target_ref": fmt.Sprintf("user:%d", uA)})
		if status != http.StatusForbidden {
			t.Fatalf("未入驻关注应 403: %d %+v", status, env)
		}
	})

	t.Run("A2_入驻必填校验", func(t *testing.T) {
		status, env := h.do(http.MethodPost, "/api/mp/v1/onboarding", tokB, map[string]any{
			"identity_type": 1, "name": "缺字段",
		})
		if status != http.StatusBadRequest || env.Code == 0 {
			t.Fatalf("缺字段应 400: %d %+v", status, env)
		}
	})

	t.Run("A3_入驻通过后可关注", func(t *testing.T) {
		onboardAndApprove(uB, tokB)
		_, env := h.do(http.MethodGet, "/api/mp/v1/onboarding/me", tokB, nil)
		var me struct {
			Status int16 `json:"status"`
		}
		_ = json.Unmarshal(env.Data, &me)
		if me.Status != 1 {
			t.Fatalf("入驻状态应为 1: %+v", me)
		}
		status, env := h.do(http.MethodPost, "/api/mp/v1/follows", tokB, map[string]any{"target_ref": fmt.Sprintf("user:%d", uA)})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("入驻后关注应成功: %d %+v", status, env)
		}
	})

	t.Run("A4_未实名发布被拒", func(t *testing.T) {
		status, env := h.do(http.MethodPost, "/api/mp/v1/contents", tokB, map[string]any{
			"kind": "project", "title": "未实名发布",
			"fields": map[string]any{"project_type": "其他", "cooperation_mode": "合作", "image_file_ids": []string{"1"}},
		})
		if status != http.StatusForbidden || env.Code == 0 {
			t.Fatalf("未实名发布应 403: %d %+v", status, env)
		}
	})

	t.Run("A5_免费用户看联系方式被拒", func(t *testing.T) {
		status, env := h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/aggregate/contact?ref=user:%d", uA), tokB, nil)
		if status != http.StatusForbidden || env.Code != 120007 {
			t.Fatalf("免费用户应 120007/403: %d %+v", status, env)
		}
	})

	var contentID int64
	t.Run("A6_发布即展示", func(t *testing.T) {
		seedRealname(uB)
		status, env := h.do(http.MethodPost, "/api/mp/v1/contents", tokB, map[string]any{
			"kind": "project", "title": "V2.6 发布即展示",
			"fields": map[string]any{"project_type": "其他", "cooperation_mode": "合作", "image_file_ids": []string{"1"}},
		})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("发布失败: %d %+v", status, env)
		}
		var created struct {
			ID int64 `json:"id,string"`
		}
		_ = json.Unmarshal(env.Data, &created)
		contentID = created.ID
		if contentID == 0 {
			t.Fatalf("发布未返回 id: %+v", env)
		}
		_, env = h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/contents/%d", contentID), tokB, nil)
		var got struct {
			Status int16 `json:"status"`
		}
		_ = json.Unmarshal(env.Data, &got)
		if got.Status != 1 {
			t.Fatalf("发布后应为展示中(1): %+v", got)
		}
	})

	t.Run("A7_收藏失效标记", func(t *testing.T) {
		if contentID == 0 {
			t.Skip("无内容")
		}
		if status, env := h.do(http.MethodPost, "/api/mp/v1/favorites", tokB, map[string]any{
			"target_ref": fmt.Sprintf("content.project:%d", contentID),
		}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("收藏失败: %d %+v", status, env)
		}
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/contents/%d/review", contentID), adminTok,
			map[string]any{"pass": false, "reason": "集成测试下架"}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("下架失败: %d %+v", status, env)
		}
		_, env := h.do(http.MethodGet, "/api/mp/v1/favorites?type=project", tokB, nil)
		var list struct {
			Items []struct {
				Invalid bool `json:"invalid"`
			} `json:"items"`
		}
		_ = json.Unmarshal(env.Data, &list)
		if len(list.Items) == 0 || !list.Items[0].Invalid {
			t.Fatalf("下架后收藏应标记失效: %+v", list.Items)
		}
	})

	t.Run("A8_第二小猫圈被拒", func(t *testing.T) {
		if status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokB, map[string]any{"name": "小猫圈一", "type": 1}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("建首个圈子失败: %d %+v", status, env)
		}
		status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokB, map[string]any{"name": "小猫圈二", "type": 1})
		if status != http.StatusTooManyRequests || env.Code != 140005 {
			t.Fatalf("第二个小猫圈应 140005: %d %+v", status, env)
		}
	})
}
