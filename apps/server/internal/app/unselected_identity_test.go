//go:build integration

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// 新注册账号未选择身份时 identity_type 保持 0（未选择），
// 入驻通过后才写入所选身份，避免注册即被当成个人身份。
func TestNewUserIdentityUnselectedUntilOnboarding(t *testing.T) {
	h := newTestApp(t)
	uid, tok := loginUser(t, h)
	_, admTok := loginAdmin(t, h)

	var me struct {
		IdentityType int16 `json:"identity_type"`
	}
	_, env := h.do(http.MethodGet, "/api/mp/v1/users/me", tok, nil)
	if err := json.Unmarshal(env.Data, &me); err != nil {
		t.Fatalf("读取 me 失败: %v", err)
	}
	if me.IdentityType != 0 {
		t.Fatalf("新注册未选身份时 identity_type 应为 0: %+v", me)
	}
	var card struct {
		IdentityType int16 `json:"identity_type"`
	}
	_, env = h.do(http.MethodGet, "/api/mp/v1/cards/me", tok, nil)
	if err := json.Unmarshal(env.Data, &card); err != nil {
		t.Fatalf("读取名片失败: %v", err)
	}
	if card.IdentityType != 0 {
		t.Fatalf("新注册未选身份时名片 identity_type 应为 0: %+v", card)
	}

	// 入驻提交（个人），后台通过
	if s, e := h.do(http.MethodPost, "/api/mp/v1/onboarding", tok, map[string]any{
		"identity_type": 1, "name": "待选身份用户", "region_code": "310000",
		"industry_codes": []string{"A01"}, "need_codes": []string{"N1"},
		"identity_tag": "测试", "intro": "测试入驻",
	}); s != http.StatusOK || e.Code != 0 {
		t.Fatalf("提交入驻失败: %d %+v", s, e)
	}
	_, env = h.do(http.MethodGet, "/api/admin/v1/onboardings?status=0&limit=100", admTok, nil)
	var list struct {
		Items []struct {
			ID     int64 `json:"id,string"`
			UserID int64 `json:"user_id,string"`
		} `json:"items"`
	}
	_ = json.Unmarshal(env.Data, &list)
	var onbID int64
	for _, it := range list.Items {
		if it.UserID == uid {
			onbID = it.ID
		}
	}
	if onbID == 0 {
		t.Fatalf("未找到待审入驻记录: uid=%d", uid)
	}
	if s, e := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/onboardings/%d/decide", onbID), admTok,
		map[string]any{"pass": true}); s != http.StatusOK || e.Code != 0 {
		t.Fatalf("通过入驻失败: %d %+v", s, e)
	}
	_, env = h.do(http.MethodGet, "/api/mp/v1/users/me", tok, nil)
	_ = json.Unmarshal(env.Data, &me)
	if me.IdentityType != 1 {
		t.Fatalf("入驻通过后 identity_type 应写回 1: %+v", me)
	}
}

// 未提交入驻时不能返回 id="0" + status=0，否则前端会误显示为「审核中」。
func TestEmptyOnboardingHasNoZeroID(t *testing.T) {
	h := newTestApp(t)
	_, tok := loginUser(t, h)
	_, env := h.do(http.MethodGet, "/api/mp/v1/onboarding/me", tok, nil)
	var data map[string]any
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("解析入驻状态失败: %v", err)
	}
	if id, ok := data["id"]; ok && fmt.Sprint(id) == "0" {
		t.Fatalf("无入驻记录时不应返回 id=0: %s", string(env.Data))
	}
}
