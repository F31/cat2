package app

import "catcube/internal/modules/verify/contract"

// certOrgSource 认证展示字段中组织名称的来源。
type certOrgSource int

const (
	certOrgNone   certOrgSource = iota
	certOrgTarget               // 认证关联/目标组织（type 3 所属组织 / type 6 关联组织）
	certOrgSelf                 // 认证主体账号本身的组织名片（type 4 企业 / type 5 机构）
	certOrgAnchor               // extra.anchor_org_id 指向的主体组织（type 6）
)

// certFieldDef 认证展示字段定义：
//   - key 非空：取 vfy_certification.extra[key] 的值；
//   - org 非空且额外字段为空：回退为解析到的组织名称；
//   - key 为空：只展示组织名称。
type certFieldDef struct {
	label string
	key   string
	org   certOrgSource
}

// certDisplayDef 认证类型的展示定义。名片/广场展示统一由此驱动，
// 新增认证类型或调整展示内容时只需修改这里，不在页面里写死某个人或某类认证。
type certDisplayDef struct {
	label  string
	fields []certFieldDef
}

var certDisplay = map[int16]certDisplayDef{
	contract.CertRealname: {
		label: "实名认证",
	},
	contract.CertPersonal: {
		label: "个人认证",
		fields: []certFieldDef{
			{label: "身份", key: "identity_label"},
			{label: "行业", key: "industry"},
			{label: "简介", key: "intro"},
		},
	},
	contract.CertPersonEnterprise: {
		label: "个人组织认证",
		fields: []certFieldDef{
			{org: certOrgTarget},
			{label: "职务", key: "position"},
			{label: "任职说明", key: "proof"},
		},
	},
	contract.CertEnterprise: {
		label: "企业认证",
		fields: []certFieldDef{
			{key: "company_name", org: certOrgSelf},
			{label: "统一社会信用代码", key: "credit_code"},
			{label: "法定代表人", key: "legal_person"},
		},
	},
	contract.CertInstitution: {
		label: "机构认证",
		fields: []certFieldDef{
			{key: "org_name", org: certOrgSelf},
			{label: "机构类型", key: "org_type"},
			{label: "登记证号", key: "reg_no"},
			{label: "负责人", key: "legal_person"},
		},
	},
	contract.CertOrgRelation: {
		label: "组织关系认证",
		fields: []certFieldDef{
			{label: "主体组织", org: certOrgAnchor},
			{label: "关联组织", org: certOrgTarget},
			{label: "关系", key: "relation_label"},
			{label: "有效期", key: "valid_until"},
		},
	},
}

// certLabel 认证类型 → 展示名称。
func certLabel(t int16) string {
	return certDisplay[t].label
}
