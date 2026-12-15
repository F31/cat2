//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// 个人组织信息：暂不认证可多条保存、名片只排序、公开详情按已认证/未认证展示。
func TestPersonalOrgsUnverifiedFlow(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()
	uid, tok := loginUser(t, h)
	_, _ = h.do(http.MethodGet, "/api/mp/v1/cards/me", tok, nil)
	if _, err := h.app.Pool.Exec(ctx, `UPDATE prf_card SET identity_type=1, subject_type_code='person', name='组织测试用户' WHERE user_id=$1`, uid); err != nil {
		t.Fatalf("准备个人名片失败: %v", err)
	}

	// 暂不认证：两条都能直接保存
	_, env := h.do(http.MethodPost, "/api/mp/v1/personal-orgs", tok, map[string]any{
		"certify": false,
		"entries": []map[string]any{
			{"org_name": "测试组织A", "position": "产品顾问"},
			{"org_name": "测试组织B", "position": "战略顾问"},
		},
	})
	if env.Code != 0 {
		t.Fatalf("保存未认证组织信息失败: %d %+v", env.Code, env)
	}
	var saved struct {
		Items []struct {
			ID       string `json:"id"`
			OrgName  string `json:"org_name"`
			Position string `json:"position"`
			Status   int16  `json:"status"`
			Sort     int    `json:"sort_order"`
		} `json:"items"`
	}
	if err := json.Unmarshal(env.Data, &saved); err != nil {
		t.Fatalf("解析保存结果失败: %v", err)
	}
	if len(saved.Items) != 2 {
		t.Fatalf("应保存两条个人组织信息: %+v", saved.Items)
	}
	for _, it := range saved.Items {
		if it.Status != 3 {
			t.Fatalf("暂不认证应为未认证状态: %+v", it)
		}
	}
	// 最多 10 条
	many := make([]map[string]any, 0, 11)
	for i := 0; i < 11; i++ {
		many = append(many, map[string]any{"org_name": fmt.Sprintf("组织%d", i), "position": "顾问"})
	}
	_, env = h.do(http.MethodPost, "/api/mp/v1/personal-orgs", tok, map[string]any{"certify": false, "entries": many})
	if env.Code == 0 {
		t.Fatalf("超过 10 条应被拒绝")
	}

	// 名片编辑只排序：倒序保存
	ids := []string{saved.Items[1].ID, saved.Items[0].ID}
	_, env = h.do(http.MethodPut, "/api/mp/v1/personal-orgs/order", tok, map[string]any{"ids": ids})
	if env.Code != 0 {
		t.Fatalf("保存排序失败: %d %+v", env.Code, env)
	}
	_, env = h.do(http.MethodGet, "/api/mp/v1/personal-orgs", tok, nil)
	var listed struct {
		Items []struct {
			OrgName string `json:"org_name"`
		} `json:"items"`
	}
	_ = json.Unmarshal(env.Data, &listed)
	if len(listed.Items) != 2 || listed.Items[0].OrgName != "测试组织B" {
		t.Fatalf("排序未生效: %+v", listed.Items)
	}

	// 对外名片详情返回组织与职务（含未认证）
	_, env = h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/aggregate/detail?ref=user:%d", uid), tok, nil)
	var detail struct {
		PersonalOrgs []struct {
			OrgName string `json:"org_name"`
			Status  int16  `json:"status"`
		} `json:"personal_orgs"`
	}
	if err := json.Unmarshal(env.Data, &detail); err != nil {
		t.Fatalf("解析名片详情失败: %v", err)
	}
	if len(detail.PersonalOrgs) != 2 || detail.PersonalOrgs[0].OrgName != "测试组织B" {
		t.Fatalf("名片详情组织信息不正确: %+v", detail.PersonalOrgs)
	}
}
