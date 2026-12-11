//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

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
		if status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokB, map[string]any{"name": "小猫圈一", "type": 1, "region_code": "310000", "industry_codes": []string{"A01"}}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("建首个圈子失败: %d %+v", status, env)
		}
		status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokB, map[string]any{"name": "小猫圈二", "type": 1, "region_code": "310000", "industry_codes": []string{"A01"}})
		if status != http.StatusTooManyRequests || env.Code != 140005 {
			t.Fatalf("第二个小猫圈应 140005: %d %+v", status, env)
		}
	})

	t.Run("A9_会员到期后立方只读", func(t *testing.T) {
		uC, tokC := loginUser(t, h)
		seedRealname(uA)
		onboardAndApprove(uC, tokC)
		seedRealname(uC)
		// 直接落会员（VIP），避免依赖支付回调
		if _, err := h.app.Pool.Exec(ctx, `
			INSERT INTO mbr_member (user_id, level, status, expires_at)
			VALUES ($1,1,1, now() + interval '1 year')
			ON CONFLICT (user_id) DO UPDATE SET level=1, status=1, expires_at=now() + interval '1 year'`, uC); err != nil {
			t.Fatalf("写入会员失败: %v", err)
		}

		status, env := h.do(http.MethodPost, "/api/mp/v1/cubes", tokC, map[string]any{
			"name": "到期只读测试方", "honey_user_id": fmt.Sprintf("%d", uA),
			"region_code": "310000", "industry_codes": []string{"A01"},
		})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("建立方失败: %d %+v", status, env)
		}
		var cube struct {
			ID int64 `json:"id,string"`
		}
		_ = json.Unmarshal(env.Data, &cube)
		if cube.ID == 0 {
			t.Fatalf("未返回立方 id: %+v", env)
		}
		// 会员有效期内可建项目
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/cubes/%d/projects", cube.ID), tokC,
			map[string]any{"type": 1, "name": "有效期项目"}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("有效期内建项目失败: %d %+v", status, env)
		}
		// 会员到期
		if _, err := h.app.Pool.Exec(ctx, `UPDATE mbr_member SET expires_at = now() - interval '1 day' WHERE user_id=$1`, uC); err != nil {
			t.Fatalf("过期会员失败: %v", err)
		}
		status, env = h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/cubes/%d/projects", cube.ID), tokC,
			map[string]any{"type": 1, "name": "到期后项目"})
		if status != http.StatusForbidden {
			t.Fatalf("到期后写入应 403: %d %+v", status, env)
		}
	})

	t.Run("A10_报名取消释放名额", func(t *testing.T) {
		start := time.Now().Add(48 * time.Hour).Format(time.RFC3339)
		end := time.Now().Add(50 * time.Hour).Format(time.RFC3339)
		status, env := h.do(http.MethodPost, "/api/mp/v1/contents", tokB, map[string]any{
			"kind": "meeting", "title": "V2.6 名额测试会",
			"fields": map[string]any{
				"theme": "名额测试", "host": "测试主办", "start_at": start, "end_at": end,
				"location": "线上", "signup_method": "站内报名", "participant_limit": 1,
			},
		})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("发布会议失败: %d %+v", status, env)
		}
		var item struct {
			ID int64 `json:"id,string"`
		}
		_ = json.Unmarshal(env.Data, &item)
		if item.ID == 0 {
			t.Fatalf("无会议 id: %+v", env)
		}
		url := fmt.Sprintf("/api/mp/v1/contents/%d/signup", item.ID)
		if status, env := h.do(http.MethodPost, url, tokB, nil); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("报名失败: %d %+v", status, env)
		}
		// 名额已满
		uD, tokD := loginUser(t, h)
		_ = uD
		if status, env := h.do(http.MethodPost, url, tokD, nil); status == http.StatusOK && env.Code == 0 {
			t.Fatalf("满员后仍可报名: %+v", env)
		}
		// 取消释放
		if status, env := h.do(http.MethodDelete, url, tokB, nil); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("取消报名失败: %d %+v", status, env)
		}
		if status, env := h.do(http.MethodPost, url, tokD, nil); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("释放名额后报名失败: %d %+v", status, env)
		}
	})

	t.Run("A11_编辑与删除不回到审核中", func(t *testing.T) {
		// 用独立用户，避免与前面的发布用例共用当日配额
		uE, tokE := loginUser(t, h)
		onboardAndApprove(uE, tokE)
		seedRealname(uE)
		start := time.Now().Add(72 * time.Hour).Format(time.RFC3339)
		end := time.Now().Add(74 * time.Hour).Format(time.RFC3339)
		status, env := h.do(http.MethodPost, "/api/mp/v1/contents", tokE, map[string]any{
			"kind": "meeting", "title": "编辑删除两态验证",
			"fields": map[string]any{
				"theme": "两态验证", "host": "测试主办", "start_at": start, "end_at": end,
				"location": "线上", "signup_method": "站内报名",
			},
		})
		if status != http.StatusOK || env.Code != 0 {
			t.Fatalf("发布失败: %d %+v", status, env)
		}
		var created struct {
			ID int64 `json:"id,string"`
		}
		_ = json.Unmarshal(env.Data, &created)
		if created.ID == 0 {
			t.Fatalf("无 id: %+v", env)
		}
		// 编辑已展示内容：必须仍为展示中
		if status, env := h.do(http.MethodPut, fmt.Sprintf("/api/mp/v1/contents/%d", created.ID), tokE, map[string]any{
			"kind": "meeting", "title": "编辑删除两态验证（改）",
			"fields": map[string]any{
				"theme": "两态验证", "host": "测试主办", "start_at": start, "end_at": end,
				"location": "线上", "signup_method": "站内报名",
			},
		}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("编辑失败: %d %+v", status, env)
		}
		_, env = h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/contents/%d", created.ID), tokE, nil)
		var afterEdit struct {
			Status int16 `json:"status"`
		}
		_ = json.Unmarshal(env.Data, &afterEdit)
		if afterEdit.Status != 1 {
			t.Fatalf("编辑后应仍为展示中(1): %+v", afterEdit)
		}
		// 本人删除：立即下架
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/mp/v1/contents/%d/close", created.ID), tokE, nil); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("删除失败: %d %+v", status, env)
		}
		_, env = h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/contents/%d", created.ID), tokE, nil)
		var afterDelete struct {
			Status int16 `json:"status"`
		}
		_ = json.Unmarshal(env.Data, &afterDelete)
		if afterDelete.Status != 2 {
			t.Fatalf("删除后应为已下架(2): %+v", afterDelete)
		}
	})

	t.Run("A12_管理员撤销入驻", func(t *testing.T) {
		uF, tokF := loginUser(t, h)
		onboardAndApprove(uF, tokF)
		// 模拟历史遗留：再插一条更早的“已通过”记录，撤销应把该用户所有已通过记录一并驳回
		if _, err := h.app.Pool.Exec(ctx, `
			INSERT INTO prf_onboarding (id, user_id, identity_type, name, status, created_at)
			VALUES ($1,$2,1,'历史入驻',1,now() - interval '1 day')`, int64(ids.New()), uF); err != nil {
			t.Fatalf("插入历史入驻失败: %v", err)
		}
		// 找到该用户已通过的入驻记录
		_, env := h.do(http.MethodGet, "/api/admin/v1/onboardings?status=1&limit=100", adminTok, nil)
		var list struct {
			Items []struct {
				ID     int64 `json:"id,string"`
				UserID int64 `json:"user_id,string"`
			} `json:"items"`
		}
		_ = json.Unmarshal(env.Data, &list)
		var id int64
		for _, it := range list.Items {
			if it.UserID == uF {
				id = it.ID
			}
		}
		if id == 0 {
			t.Fatalf("未找到已通过入驻记录: uid=%d", uF)
		}
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/onboardings/%d/revoke", id), adminTok,
			map[string]any{"reason": "集成测试撤销"}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("撤销入驻失败: %d %+v", status, env)
		}
		_, env = h.do(http.MethodGet, "/api/mp/v1/onboarding/me", tokF, nil)
		var me struct {
			Status int16 `json:"status"`
		}
		_ = json.Unmarshal(env.Data, &me)
		if me.Status != 2 {
			t.Fatalf("撤销后状态应为驳回(2): %+v", me)
		}
		// 撤销后关注应回到“需先入驻”
		if status, _ := h.do(http.MethodPost, "/api/mp/v1/follows", tokF, map[string]any{"target_ref": fmt.Sprintf("user:%d", uA)}); status != http.StatusForbidden {
			t.Fatalf("撤销后关注应 403: %d", status)
		}
	})

	t.Run("A13_撤销已通过认证", func(t *testing.T) {
		uG, _ := loginUser(t, h)
		seedRealname(uG)
		_, env := h.do(http.MethodGet, "/api/admin/v1/certs?type=1&status=1&limit=200", adminTok, nil)
		var list struct {
			Items []struct {
				ID     int64 `json:"id,string"`
				UserID int64 `json:"user_id,string"`
			} `json:"items"`
		}
		_ = json.Unmarshal(env.Data, &list)
		var certID string
		for _, it := range list.Items {
			if it.UserID == uG {
				certID = fmt.Sprintf("%d", it.ID)
			}
		}
		if certID == "" {
			t.Fatalf("未找到已通过实名认证: uid=%d", uG)
		}
		// 原因必填
		if status, _ := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/certs/%s/revoke", certID), adminTok,
			map[string]any{"reason": ""}); status != http.StatusBadRequest {
			t.Fatalf("空原因应 400: %d", status)
		}
		if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/certs/%s/revoke", certID), adminTok,
			map[string]any{"reason": "集成测试撤销认证"}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("撤销认证失败: %d %+v", status, env)
		}
		// 撤销后不再出现在“已通过”列表
		_, env = h.do(http.MethodGet, "/api/admin/v1/certs?type=1&status=1&limit=200", adminTok, nil)
		_ = json.Unmarshal(env.Data, &list)
		for _, it := range list.Items {
			if it.ID != 0 && fmt.Sprintf("%d", it.ID) == certID {
				t.Fatalf("撤销后仍出现在已通过列表")
			}
		}
	})

	t.Run("A14_建圈区域与行业服务端必填", func(t *testing.T) {
		uH, tokH := loginUser(t, h)
		onboardAndApprove(uH, tokH)
		seedRealname(uH)
		// 缺区域
		if status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokH, map[string]any{
			"name": "缺区域圈", "type": 1, "industry_codes": []string{"A01"},
		}); status != http.StatusBadRequest || env.Code != 140007 {
			t.Fatalf("缺区域应 140007/400: %d %+v", status, env)
		}
		// 缺行业
		if status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokH, map[string]any{
			"name": "缺行业圈", "type": 1, "region_code": "310000",
		}); status != http.StatusBadRequest || env.Code != 140007 {
			t.Fatalf("缺行业应 140007/400: %d %+v", status, env)
		}
		// 齐全可建
		if status, env := h.do(http.MethodPost, "/api/mp/v1/circles", tokH, map[string]any{
			"name": "齐全圈", "type": 1, "region_code": "310000", "industry_codes": []string{"A01"},
		}); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("齐全应成功: %d %+v", status, env)
		}
	})

	t.Run("A15_审核中禁止重复提交入驻", func(t *testing.T) {
		_, tokI := loginUser(t, h)
		body := map[string]any{
			"identity_type": 1, "name": "重复提交", "region_code": "310000",
			"industry_codes": []string{"A01"}, "need_codes": []string{"N1"},
			"identity_tag": "投资人", "intro": "第一次",
		}
		if status, env := h.do(http.MethodPost, "/api/mp/v1/onboarding", tokI, body); status != http.StatusOK || env.Code != 0 {
			t.Fatalf("首次提交失败: %d %+v", status, env)
		}
		status, env := h.do(http.MethodPost, "/api/mp/v1/onboarding", tokI, body)
		if status != http.StatusBadRequest {
			t.Fatalf("审核中重复提交应 400: %d %+v", status, env)
		}
	})
}
