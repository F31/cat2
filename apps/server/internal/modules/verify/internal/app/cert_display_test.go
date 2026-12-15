package app

import (
	"testing"

	"catcube/internal/modules/verify/contract"
)

// 所有认证类型都必须有展示定义；名片/广场按同一份定义渲染，不针对具体账号写死。
func TestCertDisplayCoversAllTypes(t *testing.T) {
	types := []int16{
		contract.CertRealname, contract.CertPersonal, contract.CertPersonEnterprise,
		contract.CertEnterprise, contract.CertInstitution, contract.CertOrgRelation,
	}
	for _, ct := range types {
		if certLabel(ct) == "" {
			t.Fatalf("认证类型 %d 缺少展示名称", ct)
		}
	}
	// 个人认证/个人组织认证必须展示其内容字段（字段来自认证记录 extra）
	want := map[int16][]string{
		contract.CertPersonal:         {"identity_label", "industry", "intro"},
		contract.CertPersonEnterprise: {"position", "proof"},
	}
	for ct, keys := range want {
		got := map[string]bool{}
		for _, f := range certDisplay[ct].fields {
			if f.key != "" {
				got[f.key] = true
			}
		}
		for _, k := range keys {
			if !got[k] {
				t.Fatalf("认证类型 %d 缺少展示字段 %s", ct, k)
			}
		}
	}
}
