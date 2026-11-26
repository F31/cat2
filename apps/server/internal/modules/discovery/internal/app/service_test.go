package app

import (
	"testing"

	"catcube/internal/modules/discovery/internal/domain"
	"catcube/internal/modules/discovery/internal/infra"
)

func TestDiversifyPoolKeepsPeopleAndOrgs(t *testing.T) {
	var list []infra.Doc
	for i := 0; i < 150; i++ {
		list = append(list, infra.Doc{Ref: "content.project:" + itoa(int64(i)), Type: "content.project", Owner: "user:1"})
	}
	for i := 0; i < 20; i++ {
		list = append(list, infra.Doc{Ref: "user:" + itoa(int64(100+i)), Type: domain.TypeUser})
		list = append(list, infra.Doc{Ref: "org:" + itoa(int64(200+i)), Type: domain.TypeOrg})
	}
	out := diversifyPool(list, 200)
	var users, orgs, contents int
	for _, d := range out {
		switch docCategory(d.Type) {
		case "user":
			users++
		case "org":
			orgs++
		case "content":
			contents++
		}
	}
	if users != 20 || orgs != 20 {
		t.Fatalf("人/企业候选被内容挤掉：users=%d orgs=%d", users, orgs)
	}
	if contents > 120 {
		t.Fatalf("内容超过配额：%d", contents)
	}
	if len(out) > 200 {
		t.Fatalf("候选超过上限：%d", len(out))
	}
}
