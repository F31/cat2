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

// 个人名片身份信息统一来自认证：个人认证（身份）+ 个人组织认证（组织/职务），
// 不再公开名片手填的公司/职务/协会/身份标签。
func TestPersonalIdentityFromCertifications(t *testing.T) {
	h := newTestApp(t)
	ctx := context.Background()
	uid, tok := loginUser(t, h)
	orgID, orgTok := loginUser(t, h)

	// 确保默认名片已创建（注册事件异步入库）
	_, _ = h.do(http.MethodGet, "/api/mp/v1/cards/me", tok, nil)
	_, _ = h.do(http.MethodGet, "/api/mp/v1/cards/me", orgTok, nil)
	if _, err := h.app.Pool.Exec(ctx, `UPDATE prf_card SET identity_type=2, subject_type_code='organ', name='测试认证组织' WHERE user_id=$1`, orgID); err != nil {
		t.Fatalf("准备组织名片失败: %v", err)
	}
	if _, err := h.app.Pool.Exec(ctx, `UPDATE prf_card SET identity_type=1, subject_type_code='person', name='测试个人', company='手填公司', job_title='手填职务', association='手填协会', identity_tag='手填身份' WHERE user_id=$1`, uid); err != nil {
		t.Fatalf("准备个人名片失败: %v", err)
	}
	for _, c := range []struct {
		certType int16
		target   int64
		extra    string
	}{
		{2, 0, `{"identity_label":"测试身份"}`},
		{3, orgID, `{"position":"测试职务"}`},
	} {
		if _, err := h.app.Pool.Exec(ctx, `
			INSERT INTO vfy_certification (id, user_id, cert_type, target_org_id, extra, status, reviewed_at)
			VALUES ($1,$2,$3,$4,$5::jsonb,1,now())`,
			int64(ids.New()), uid, c.certType, c.target, c.extra); err != nil {
			t.Fatalf("写入认证失败: %v", err)
		}
	}

	_, env := h.do(http.MethodGet, fmt.Sprintf("/api/mp/v1/aggregate/detail?ref=user:%d", uid), tok, nil)
	var out struct {
		Card *struct {
			Company     string `json:"company"`
			JobTitle    string `json:"job_title"`
			Association string `json:"association"`
			IdentityTag string `json:"identity_tag"`
		} `json:"card"`
		PersonalIdentity *struct {
			IdentityLabel string `json:"identity_label"`
			OrgName       string `json:"org_name"`
			Position      string `json:"position"`
		} `json:"personal_identity"`
	}
	if err := json.Unmarshal(env.Data, &out); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	if out.Card == nil || out.Card.Company != "" || out.Card.JobTitle != "" || out.Card.Association != "" || out.Card.IdentityTag != "" {
		t.Fatalf("公开名片不应再返回手填身份字段: %+v", out.Card)
	}
	if out.PersonalIdentity == nil ||
		out.PersonalIdentity.IdentityLabel != "测试身份" ||
		out.PersonalIdentity.OrgName != "测试认证组织" ||
		out.PersonalIdentity.Position != "测试职务" {
		t.Fatalf("个人身份信息应来自认证: %+v", out.PersonalIdentity)
	}
}
