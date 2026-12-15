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

// 企业/机构认证审核通过后，应自动完成组织入驻，避免“认证已通过，小程序仍显示未入驻”。
func TestEnterpriseCertApprovalAutoOnboards(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()
	uid, tok := loginUser(t, h)
	setCard(t, h, tok, "北京佳盈技术有限公司", "310000", []string{"A01"}, nil, nil)

	// 直接造一条待审企业认证（type 4）
	certID := int64(ids.New())
	if _, err := h.app.Pool.Exec(ctx, `
		INSERT INTO vfy_certification (id, user_id, cert_type, status, reviewer_type, submitted_at, created_at, updated_at)
		VALUES ($1,$2,4,0,1,now(),now(),now())`, certID, uid); err != nil {
		t.Fatalf("seed cert: %v", err)
	}
	_, adminTok := loginAdmin(t, h)
	if status, env := h.do(http.MethodPost, fmt.Sprintf("/api/admin/v1/certs/%d/review", certID), adminTok,
		map[string]any{"pass": true}); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("企业认证审核失败: %d %+v", status, env)
	}
	relayAll(t, h)

	_, env := h.do(http.MethodGet, "/api/mp/v1/onboarding/me", tok, nil)
	var ob struct {
		ID       int64  `json:"id,string"`
		Status   int16  `json:"status"`
		Identity int16  `json:"identity_type"`
		OrgName  string `json:"org_name"`
		OrgType  string `json:"org_type_code"`
	}
	_ = json.Unmarshal(env.Data, &ob)
	if ob.Status != 1 || ob.Identity != 2 || ob.OrgName != "北京佳盈技术有限公司" {
		t.Fatalf("企业认证通过后应自动入驻（组织）: %+v", env)
	}
	if ob.OrgType == "" {
		t.Fatalf("自动入驻应带组织类型: %+v", ob)
	}
	_ = time.Now()
}
