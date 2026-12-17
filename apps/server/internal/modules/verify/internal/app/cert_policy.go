package app

import "catcube/internal/modules/verify/contract"

// certPolicy 描述不同认证类型在审核/撤销流程中的差异。
// 审核流程保持通用，类型差异查表处理，避免在 RevokeCert/ReviewCert 中反复枚举类型。
type certPolicy struct {
	badgeCode         string
	badgeSubject      string // user / org
	orgAdminOnApprove bool
	orgAdminOnRevoke  bool
	upsertAffiliation bool
	snapshotOrgName   bool
	payloadOrgType    string // 企业 / 机构
	allowOrgReviewer  bool
}

func policyFor(certType int16) certPolicy {
	base := certPolicy{badgeCode: contract.BadgeVerified, badgeSubject: "user"}
	switch certType {
	case contract.CertRealname:
		base.badgeCode = contract.BadgeRealname
	case contract.CertEnterprise:
		base.badgeSubject = "org"
		base.orgAdminOnApprove = true
		base.orgAdminOnRevoke = true
		base.snapshotOrgName = true
		base.payloadOrgType = "企业"
	case contract.CertInstitution:
		base.badgeSubject = "org"
		base.orgAdminOnApprove = true
		base.orgAdminOnRevoke = true
		base.snapshotOrgName = true
		base.payloadOrgType = "机构"
	case contract.CertPersonEnterprise:
		base.upsertAffiliation = true
		base.allowOrgReviewer = true
	}
	return base
}
