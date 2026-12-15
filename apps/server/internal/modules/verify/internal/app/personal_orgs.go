package app

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"catcube/internal/kernel/db"
	"catcube/internal/modules/verify/contract"
	"catcube/internal/modules/verify/internal/infra"
	"catcube/internal/shared/entityref"
	"catcube/pkg/ids"
)

const maxPersonalOrgs = 10

var (
	ErrPersonalOrgLimit   = errors.New("verify: 个人组织信息最多 10 条")
	ErrPersonalOrgInvalid = errors.New("verify: 请填写组织名称和职位")
	ErrPersonalOrgCertify = errors.New("verify: 去认证需选择组织、填写职位并上传任职证明")
	ErrPersonalOrgMissing = errors.New("verify: 个人组织信息不存在")
)

// PersonalOrgsOf 个人组织信息（全部状态 + 排序）。
func (s *Service) PersonalOrgsOf(ctx context.Context, userID int64) ([]contract.PersonalOrgEntry, error) {
	rows, err := s.repo.CertsOfType(ctx, userID, contract.CertPersonEnterprise)
	if err != nil {
		return nil, err
	}
	return s.buildPersonalOrgEntries(ctx, rows), nil
}

// PersonalOrgsOfMany 批量取个人组织信息（调用方按公开口径过滤状态）。
func (s *Service) PersonalOrgsOfMany(ctx context.Context, userIDs []int64) (map[int64][]contract.PersonalOrgEntry, error) {
	rows, err := s.repo.CertsOfTypeMany(ctx, userIDs, contract.CertPersonEnterprise)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]contract.PersonalOrgEntry, len(rows))
	for uid, certs := range rows {
		out[uid] = s.buildPersonalOrgEntries(ctx, certs)
	}
	return out, nil
}

func (s *Service) buildPersonalOrgEntries(ctx context.Context, certs []infra.Cert) []contract.PersonalOrgEntry {
	out := make([]contract.PersonalOrgEntry, 0, len(certs))
	for _, c := range certs {
		out = append(out, s.personalOrgEntry(ctx, c))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		if !out[i].SubmittedAt.Equal(out[j].SubmittedAt) {
			return out[i].SubmittedAt.Before(out[j].SubmittedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Service) personalOrgEntry(ctx context.Context, c infra.Cert) contract.PersonalOrgEntry {
	orgName := strings.TrimSpace(c.Extra["org_name"])
	if c.TargetOrgID > 0 && s.entities != nil {
		if info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "org", ID: c.TargetOrgID}); err == nil && strings.TrimSpace(info.Title) != "" {
			orgName = strings.TrimSpace(info.Title)
		}
	}
	position := strings.TrimSpace(c.Extra["position"])
	if position == "" {
		position = strings.TrimSpace(c.Extra["job_title"])
	}
	if position == "" {
		position = strings.TrimSpace(c.Extra["role"])
	}
	order := 1 << 30
	if v := strings.TrimSpace(c.Extra["sort"]); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			order = n
		}
	}
	return contract.PersonalOrgEntry{
		ID: c.ID, OrgID: c.TargetOrgID, OrgName: orgName, Position: position,
		Status: c.Status, RejectReason: c.RejectReason,
		MaterialFileIDs: contract.FileIDList(c.MaterialIDs),
		SortOrder:       order, SubmittedAt: c.SubmitterAt, ReviewedAt: c.ReviewedAt,
	}
}

// buildPersonalOrgRecord 校验一条条目并构造待写入记录。
// certify=true：必须选择已入驻且通过企业/机构认证的组织，上传任职证明，进入组织管理员审核。
// certify=false（暂不认证）：只填组织名称 + 职位，直接保存为未认证状态。
func (s *Service) buildPersonalOrgRecord(ctx context.Context, userID int64, in contract.PersonalOrgInput, certify bool) (infra.Cert, error) {
	in.OrgName = strings.TrimSpace(in.OrgName)
	in.Position = strings.TrimSpace(in.Position)
	if in.Position == "" || utf8.RuneCountInString(in.Position) > 64 {
		return infra.Cert{}, ErrPersonalOrgInvalid
	}
	if certify {
		if in.OrgID == 0 || len(in.MaterialFileIDs) == 0 || len(in.MaterialFileIDs) > s.maxMaterials() {
			return infra.Cert{}, ErrPersonalOrgCertify
		}
		if ok, err := s.IsRealname(ctx, userID); err != nil || !ok {
			return infra.Cert{}, ErrRealnameRequired
		}
		if err := s.requireOrgReady(ctx, in.OrgID); err != nil {
			return infra.Cert{}, err
		}
		if !s.onboarded(ctx, in.OrgID) {
			return infra.Cert{}, ErrOrgNotReady
		}
		orgName := in.OrgName
		if s.entities != nil {
			if info, err := s.entities.Resolve(ctx, entityref.Ref{Type: "org", ID: in.OrgID}); err == nil && strings.TrimSpace(info.Title) != "" {
				orgName = strings.TrimSpace(info.Title)
			}
		}
		if orgName == "" || utf8.RuneCountInString(orgName) > 128 {
			return infra.Cert{}, ErrPersonalOrgInvalid
		}
		return infra.Cert{
			UserID: userID, CertType: contract.CertPersonEnterprise, TargetOrgID: in.OrgID,
			MaterialIDs: []int64(in.MaterialFileIDs), Status: contract.CertPending,
			Extra: map[string]string{"org_name": orgName, "position": in.Position},
		}, nil
	}
	if in.OrgName == "" || utf8.RuneCountInString(in.OrgName) > 128 {
		return infra.Cert{}, ErrPersonalOrgInvalid
	}
	return infra.Cert{
		UserID: userID, CertType: contract.CertPersonEnterprise, Status: contract.CertUnverified,
		Extra: map[string]string{"org_name": in.OrgName, "position": in.Position},
	}, nil
}

type personalOrgPlan struct {
	keep  *infra.Cert
	oldID int64
	id    int64
	cert  infra.Cert
}

// SavePersonalOrgs 保存个人组织信息：已认证/审核中条目保留，其余条目按本次页面模式重建。
func (s *Service) SavePersonalOrgs(ctx context.Context, userID int64, in contract.SavePersonalOrgsInput) ([]contract.PersonalOrgEntry, error) {
	if len(in.Entries) > maxPersonalOrgs {
		return nil, ErrPersonalOrgLimit
	}
	current, err := s.repo.CertsOfType(ctx, userID, contract.CertPersonEnterprise)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]infra.Cert, len(current))
	for _, c := range current {
		byID[c.ID] = c
	}
	referenced := make(map[int64]bool, len(in.Entries))
	plan := make([]personalOrgPlan, 0, len(current)+len(in.Entries))
	for _, e := range in.Entries {
		if e.ID != 0 {
			cur, ok := byID[e.ID]
			if !ok {
				return nil, ErrPersonalOrgMissing
			}
			referenced[e.ID] = true
			if cur.Status == contract.CertPending || cur.Status == contract.CertApproved {
				c := cur
				plan = append(plan, personalOrgPlan{keep: &c, id: c.ID})
				continue
			}
			rec, cerr := s.buildPersonalOrgRecord(ctx, userID, e, in.Certify)
			if cerr != nil {
				return nil, cerr
			}
			plan = append(plan, personalOrgPlan{oldID: cur.ID, cert: rec})
			continue
		}
		rec, cerr := s.buildPersonalOrgRecord(ctx, userID, e, in.Certify)
		if cerr != nil {
			return nil, cerr
		}
		plan = append(plan, personalOrgPlan{cert: rec})
	}
	// 已认证/审核中的条目不能被本次提交删除或改写，未出现在表单中的追加在末尾。
	for _, c := range current {
		if referenced[c.ID] {
			continue
		}
		if c.Status == contract.CertPending || c.Status == contract.CertApproved {
			cp := c
			plan = append(plan, personalOrgPlan{keep: &cp, id: cp.ID})
		}
	}
	if len(plan) > maxPersonalOrgs {
		return nil, ErrPersonalOrgLimit
	}

	var certifyNew []infra.Cert
	if err := s.pool.InTx(ctx, func(tx db.Tx) error {
		// 删除未在本次表单中的驳回/未认证旧条目
		for _, c := range current {
			if referenced[c.ID] || c.Status == contract.CertPending || c.Status == contract.CertApproved {
				continue
			}
			if err := s.repo.DeleteCert(ctx, tx, c.ID); err != nil {
				return err
			}
		}
		for i := range plan {
			p := &plan[i]
			if p.keep != nil {
				p.id = p.keep.ID
				continue
			}
			if p.oldID != 0 {
				if err := s.repo.DeleteCert(ctx, tx, p.oldID); err != nil {
					return err
				}
			}
			rec := p.cert
			rec.ID = int64(ids.New())
			p.id = rec.ID
			extraRaw, _ := json.Marshal(rec.Extra)
			reviewerType := contract.ReviewerPlatform
			if rec.Status == contract.CertPending {
				reviewerType = contract.ReviewerOrg
			}
			if err := s.repo.InsertPending(ctx, tx, rec, reviewerType, extraRaw); err != nil {
				return err
			}
			if rec.Status == contract.CertPending {
				certifyNew = append(certifyNew, rec)
				if s.bus != nil {
					if err := s.bus.Publish(ctx, tx, contract.NewCertificationSubmitted(ids.New().String(),
						contract.CertificationPayload{UserID: userID, CertType: contract.CertPersonEnterprise, OrgID: rec.TargetOrgID, ReviewerType: contract.ReviewerOrg})); err != nil {
						return err
					}
				}
			}
		}
		for i, p := range plan {
			if p.id == 0 {
				continue
			}
			if err := s.repo.SetCertExtraKey(ctx, tx, p.id, "sort", strconv.Itoa(i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if s.media != nil {
		for _, rec := range certifyNew {
			for _, mid := range rec.MaterialIDs {
				_ = s.media.Own(ctx, mid, "user:"+strconv.FormatInt(userID, 10))
			}
		}
	}
	return s.PersonalOrgsOf(ctx, userID)
}

// SetPersonalOrgOrder 保存个人组织信息展示顺序（只排序，不改组织/职位文字）。
func (s *Service) SetPersonalOrgOrder(ctx context.Context, userID int64, ids []int64) error {
	current, err := s.repo.CertsOfType(ctx, userID, contract.CertPersonEnterprise)
	if err != nil {
		return err
	}
	byID := make(map[int64]bool, len(current))
	for _, c := range current {
		byID[c.ID] = true
	}
	seen := make(map[int64]bool, len(ids))
	order := make([]int64, 0, len(current))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		if !byID[id] {
			return ErrPersonalOrgMissing
		}
		seen[id] = true
		order = append(order, id)
	}
	for _, c := range current {
		if !seen[c.ID] {
			order = append(order, c.ID)
		}
	}
	return s.pool.InTx(ctx, func(tx db.Tx) error {
		for i, id := range order {
			if err := s.repo.SetCertExtraKey(ctx, tx, id, "sort", strconv.Itoa(i)); err != nil {
				return err
			}
		}
		return nil
	})
}
