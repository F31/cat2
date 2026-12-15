// Package contract verify 领域事件（附录 C）。
package contract

import (
	"encoding/json"
	"time"

	"catcube/internal/kernel/eventbus"
)

// 事件 Topic（载荷不含姓名/证件号等敏感字段）。
const (
	// EventCertificationSubmitted 用户提交认证（待审核）；notice 据此通知对应审核方。
	EventCertificationSubmitted = "verify.CertificationSubmitted.v1"
	EventCertificationApproved  = "verify.CertificationApproved.v1"
	EventCertificationRejected  = "verify.CertificationRejected.v1"
	EventAffiliationVerified    = "verify.AffiliationVerified.v1"
	EventOrgAdminChanged        = "verify.OrgAdminChanged.v1"
)

// AffiliationPayload 归属核验结果。
type AffiliationPayload struct {
	AffiliationID int64 `json:"affiliation_id,string"`
	UserID        int64 `json:"user_id,string"`
	OrgID         int64 `json:"org_id,string"`
	Status        int16 `json:"status"`
}

// OrgAdminPayload 组织管理员变更。
type OrgAdminPayload struct {
	OrgID  int64  `json:"org_id,string"`
	UserID int64  `json:"user_id,string"`
	Action string `json:"action"` // affiliation_applied / invited / confirmed / removed
}

// NewAffiliationVerified 归属核验事件。
func NewAffiliationVerified(id string, p AffiliationPayload) eventbus.Event {
	payload, _ := json.Marshal(p)
	return eventbus.Event{ID: id, Topic: EventAffiliationVerified, OccurredAt: time.Now().UTC(), SpaceID: 1, Payload: payload}
}

// NewOrgAdminChanged 组织管理员变更事件。
func NewOrgAdminChanged(id string, p OrgAdminPayload) eventbus.Event {
	payload, _ := json.Marshal(p)
	return eventbus.Event{ID: id, Topic: EventOrgAdminChanged, OccurredAt: time.Now().UTC(), SpaceID: 1, Payload: payload}
}

// CertificationPayload 认证结论载荷。
type CertificationPayload struct {
	UserID    int64  `json:"user_id,string"`
	CertType  int16  `json:"cert_type"`
	OrgID     int64  `json:"org_id,string,omitempty"`
	BadgeCode string `json:"badge_code,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// ReviewerType 谁该审（1 平台 / 2 归属企业），Notice 据此选择收件人。
	ReviewerType int16 `json:"reviewer_type,omitempty"`
	// 企业/机构认证通过时带出组织名称与类型（供 profile 自动完成组织入驻）。
	OrgName string `json:"org_name,omitempty"`
	OrgType string `json:"org_type,omitempty"`
}

// NewCertificationApproved 构造通过事件。
func NewCertificationApproved(id string, p CertificationPayload) eventbus.Event {
	return newEvent(id, EventCertificationApproved, p)
}

// NewCertificationSubmitted 构造"提交认证"事件（待审）。
func NewCertificationSubmitted(id string, p CertificationPayload) eventbus.Event {
	return newEvent(id, EventCertificationSubmitted, p)
}

// NewCertificationRejected 构造驳回事件。
func NewCertificationRejected(id string, p CertificationPayload) eventbus.Event {
	return newEvent(id, EventCertificationRejected, p)
}

func newEvent(id, topic string, p CertificationPayload) eventbus.Event {
	payload, _ := json.Marshal(p)
	return eventbus.Event{ID: id, Topic: topic, OccurredAt: time.Now().UTC(), SpaceID: 1, Payload: payload}
}
