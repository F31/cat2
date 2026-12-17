//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"catcube/pkg/ids"
)

func TestIntegrationCircleAnnouncement(t *testing.T) {
	h := newTestApp(t)
	uid, tok := loginPhone(t, h, randPhone())
	_, otherTok := loginPhone(t, h, randPhone())
	ctx := context.Background()
	cid := int64(ids.New())
	if _, err := h.app.Pool.Exec(ctx, `INSERT INTO cir_circle (id, name, owner_user_id, type) VALUES ($1,$2,$3,1)`, cid, "公告测试圈", uid); err != nil {
		t.Fatalf("insert circle: %v", err)
	}
	url := fmt.Sprintf("/api/mp/v1/circles/%d/announcement", cid)
	if s, e := h.do(http.MethodPut, url, tok, map[string]any{"text": "自定义公告"}); s != http.StatusOK || e.Code != 0 {
		t.Fatalf("owner save: %d %+v", s, e)
	}
	if s, e := h.do(http.MethodPut, url, otherTok, map[string]any{"text": "越权"}); s != http.StatusForbidden || e.Code != 140002 || e.Message != "仅圈主可编辑圈公告" {
		t.Fatalf("non-owner save: %d %+v", s, e)
	}
	if s, e := h.do(http.MethodPut, url, tok, map[string]any{"text": strings.Repeat("字", 101)}); s != http.StatusBadRequest || e.Code != 140007 || e.Message != "公告最多 100 字" {
		t.Fatalf("too long: %d %+v", s, e)
	}
	if s, e := h.do(http.MethodPut, url, tok, map[string]any{"text": ""}); s != http.StatusOK || e.Code != 0 {
		t.Fatalf("clear: %d %+v", s, e)
	}
	_, env := h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/circles/%d", cid), tok, nil)
	var d struct {
		Announcement string `json:"announcement"`
	}
	_ = json.Unmarshal(env.Data, &d)
	if d.Announcement != "" {
		t.Fatalf("cleared announcement: %q", d.Announcement)
	}
	// 圈主在本圈发动态走普通动态额度；公告编辑不占该额度。
	feedsURL := fmt.Sprintf("/api/mp/v1/circles/%d/feeds", cid)
	for i := 0; i < 3; i++ {
		if s, e := h.do(http.MethodPost, feedsURL, tok, map[string]any{"text": fmt.Sprintf("圈内动态%d", i)}); s != http.StatusOK || e.Code != 0 {
			t.Fatalf("owner feed %d: %d %+v", i, s, e)
		}
	}
	if s, e := h.do(http.MethodPost, feedsURL, tok, map[string]any{"text": "第四条动态"}); s != http.StatusTooManyRequests || e.Code != 140008 {
		t.Fatalf("owner feed quota should be consumed: %d %+v", s, e)
	}
}
