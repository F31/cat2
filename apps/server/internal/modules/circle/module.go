// Package circle R4 圈子模块：生命周期、加入四路、圈内发布与挂载、到猫立方里办。
package circle

import (
	"catcube/internal/kernel/authctx"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"catcube/internal/kernel/apperr"
	"catcube/internal/kernel/audit"
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/deactguard"
	"catcube/internal/kernel/eventbus"
	"catcube/internal/kernel/migrate"
	"catcube/internal/kernel/module"
	"catcube/internal/kernel/policy"
	"catcube/internal/kernel/rbac"
	"catcube/internal/kernel/sensitive"
	"catcube/internal/kernel/settings"
	"catcube/internal/modules/circle/contract"
	"catcube/internal/modules/circle/internal/app"
	"catcube/internal/modules/circle/internal/domain"
	"catcube/internal/modules/circle/internal/infra"
	contentcontract "catcube/internal/modules/content/contract"
	idcontract "catcube/internal/modules/identity/contract"
	profilecontract "catcube/internal/modules/profile/contract"
	"catcube/internal/ports"
	"catcube/internal/shared/entityref"
)

// Deps 装配依赖。
type Deps struct {
	// Audit 代操作审计写入器（可空）
	Audit     *audit.Recorder
	Pool      *db.Pool
	Bus       *eventbus.Bus
	Identity  idcontract.Facade
	Profile   profilecontract.Facade
	Policy    *policy.Engine
	Encryptor *sensitive.Encryptor
	Entities  *entityref.Registry
	Content   contentcontract.Facade
	Cube      cubefacade
	Coder     ports.MiniProgramCoder
	// Settings 运营参数（额度、挂载上限、邀请码保底有效期，可在后台改）
	Settings *settings.Registry
}

// Module circle 模块。
type Module struct {
	deps Deps
	svc  *app.Service
}

func New(deps Deps) *Module { return &Module{deps: deps} }

func (m *Module) Name() string        { return "circle" }
func (m *Module) Rank() module.Rank   { return module.RankR4 }
func (m *Module) DependsOn() []string { return []string{"identity", "profile", "content"} }

// circle 错误码（contracts/errors/README.md 14 段）。
const (
	codeParamInvalid = 1
	codeUnauthorized = 2
	codeInternal     = 9
	codeNotFound     = 140001
	codeNoPermission = 140002
	codeNotRealname  = 140003
	codeDuration     = 140004
	codeCircleLimit  = 140005
	codeInviteBad    = 140006
	codeInvalidInput = 140007
	codePostQuota    = 140008
	codeMountLimit   = 140010
	codeEnded        = 140012
	codeMemberOnly   = 140013
	// codeNotMember 退出/移出时发现不是成员。
	codeNotMember = 140014
	// codeOwnerCannotLeave 圈主退出（需解散或转让）。
	codeOwnerCannotLeave = 140015
)

func (m *Module) Register(r *module.Registry) error {
	m.svc = app.New(app.Options{
		Repo: infra.NewStore(m.deps.Pool), Pool: m.deps.Pool, Bus: m.deps.Bus,
		Policy: m.deps.Policy, Identity: m.deps.Identity, Profile: m.deps.Profile, Encryptor: m.deps.Encryptor,
		Content: m.deps.Content, Cube: m.deps.Cube, Settings: m.deps.Settings,
	})
	if m.deps.Settings != nil {
		m.deps.Settings.Register(Schemas)
	}
	r.Routes = append(r.Routes,
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles", Handler: m.auth(m.handleCreate)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/from-content", Handler: m.auth(m.handleCreateFromContent)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles", Handler: m.auth(m.handleListMine)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/discover", Handler: m.auth(m.handleDiscover)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}", Handler: m.auth(m.handleDetail)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/apply", Handler: m.auth(m.handleApply)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/invite", Handler: m.auth(m.handleInvite)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/invite/reset", Handler: m.auth(m.handleResetInvite)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/card", Handler: m.auth(m.handleCard)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/join", Handler: m.auth(m.handleJoin)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/members", Handler: m.auth(m.handleMembers)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/applications", Handler: m.auth(m.handleApplications)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/applications/{uid}/decide", Handler: m.auth(m.handleDecideApplication)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/feeds", Handler: m.auth(m.handleListFeeds)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/dissolve", Handler: m.auth(m.handleDissolve)},
		// 成员自助退出 / 圈主移出成员
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/leave", Handler: m.auth(m.handleLeave)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/members/{uid}/remove", Handler: m.auth(m.handleRemoveMember)},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/circles", Handler: m.handleAdminList, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/circles/stats", Handler: m.handleAdminStats, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodGet, Path: "/api/admin/v1/circles/{id}", Handler: m.handleAdminDetail, Admin: true, Perm: "content:moderation:decide"},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/circles/{id}/demands/{did}/remove", Handler: m.handleAdminRemoveDemand, Admin: true, Perm: rbac.PermModeration},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/circles/{id}/feeds/{fid}/remove", Handler: m.handleAdminRemoveFeed, Admin: true, Perm: rbac.PermModeration},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/circles/{id}/mounts/{mid}/remove", Handler: m.handleAdminRemoveMount, Admin: true, Perm: rbac.PermModeration},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/circles/{id}/dissolve", Handler: m.handleAdminDissolve, Admin: true, Perm: rbac.PermModeration},
		module.Route{Method: http.MethodPost, Path: "/api/admin/v1/circles/batch", Handler: m.handleBatchStatus, Admin: true, Perm: rbac.PermModeration},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/convert", Handler: m.auth(m.handleConvert)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/demands", Handler: m.auth(m.handlePublishDemand)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/demands", Handler: m.auth(m.handleListDemands)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/demands/{did}/renew", Handler: m.auth(m.handleRenewDemand)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/feeds", Handler: m.auth(m.handlePublishFeed)},
		module.Route{Method: http.MethodPut, Path: "/api/mp/v1/circles/{id}/announcement", Handler: m.auth(m.handleUpdateAnnouncement)},
		module.Route{Method: http.MethodDelete, Path: "/api/mp/v1/circles/{id}/feeds/{fid}", Handler: m.auth(m.handleDeleteFeed)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/mounts", Handler: m.auth(m.handleMount)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/{id}/mounts", Handler: m.auth(m.handleListMounts)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/mounts/pending", Handler: m.auth(m.handleListPendingMounts)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/mounts/mine", Handler: m.auth(m.handleListMyMounts)},
		module.Route{Method: http.MethodGet, Path: "/api/mp/v1/circles/mounts/applied", Handler: m.auth(m.handleListAppliedMounts)},
		module.Route{Method: http.MethodDelete, Path: "/api/mp/v1/circles/mounts/{mid}", Handler: m.auth(m.handleWithdrawMount)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/mounts/{mid}/decide", Handler: m.auth(m.handleDecideMount)},
		module.Route{Method: http.MethodPost, Path: "/api/mp/v1/circles/{id}/demands/{did}/to-cube", Handler: m.auth(m.handleToCube)},
	)
	// 订阅 cube.ProjectCreated：来源圈条目回写「已转入猫立方办」
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "cube.ProjectCreated.v1", Handler: func(ctx context.Context, e eventbus.Event) error {
			return m.svc.HandleCubeProjectCreated(ctx, e.Payload)
		},
	}, eventbus.Subscription{
		Topic: contentcontract.EventSignupCreated, Handler: func(ctx context.Context, e eventbus.Event) error {
			return m.svc.JoinFromContentSignup(ctx, e.Payload)
		},
	})
	r.EventSubs = append(r.EventSubs, eventbus.Subscription{
		Topic: "identity.UserDeactivated.v1", Handler: m.handleUserDeactivated,
	})
	r.AuditPoints = append(r.AuditPoints,
		audit.Point{Action: "circle:dissolve", Path: "/api/mp/v1/circles/{id}/dissolve", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:admin:dissolve", Path: "/api/admin/v1/circles/{id}/dissolve", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:admin:ban", Path: "/api/admin/v1/circles/batch", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:admin:archive", Path: "/api/admin/v1/circles/batch", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:admin:unban", Path: "/api/admin/v1/circles/batch", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:admin:restore", Path: "/api/admin/v1/circles/batch", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:convert", Path: "/api/mp/v1/circles/{id}/convert", Required: true, LogFailed: false, Module: "circle"},
		audit.Point{Action: "circle:demand:remove", Path: "/api/admin/v1/circles/{id}/demands/{did}/remove", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:feed:remove", Path: "/api/admin/v1/circles/{id}/feeds/{fid}/remove", Required: true, LogFailed: true, Module: "circle"},
		audit.Point{Action: "circle:mount:remove", Path: "/api/admin/v1/circles/{id}/mounts/{mid}/remove", Required: true, LogFailed: true, Module: "circle"},
	)
	r.StateMachines = append(r.StateMachines, domain.MachineCircle, domain.MachineDemand)
	r.Jobs = append(r.Jobs,
		module.JobDef{Name: "circle.end_due", Interval: time.Hour, Run: m.svc.EndDue},
		module.JobDef{Name: "circle.expire_demands", Interval: time.Hour, Run: m.svc.ExpireDemands},
	)
	if m.deps.Entities != nil {
		m.deps.Entities.Register("circle", m)
		m.deps.Entities.Register("circle.demand", m)
	}
	return nil
}

func (m *Module) Migrations() string { return migrations }

// VersionedMigrations 迁移串改动后不能重跑旧 SQL（历史迁移含非幂等数据转换）；
// 新增结构统一使用固定版本追加，不动 Migrations() 的哈希版本。
func (m *Module) VersionedMigrations() []migrate.Migration {
	return []migrate.Migration{{
		Version: 2026121801,
		Name:    "circle_announcement",
		SQL: `
ALTER TABLE cir_circle ADD COLUMN IF NOT EXISTS announcement varchar(200);
UPDATE cir_circle c SET announcement = COALESCE((
  SELECT f.text FROM cir_feed f
  WHERE f.circle_id=c.id AND f.is_announcement AND f.status=0 AND f.text IS NOT NULL AND f.text <> ''
  ORDER BY f.created_at DESC LIMIT 1
), '') WHERE c.announcement IS NULL;
`,
	}}
}

// Facade 对外契约。
func (m *Module) Facade() contract.Facade { return m }

func (m *Module) Brief(ctx context.Context, circleID int64) (contract.CircleBrief, error) {
	c, err := m.svc.Brief(ctx, circleID)
	return c, err
}
func (m *Module) RoleOf(ctx context.Context, circleID, userID int64) (int16, error) {
	return m.svc.RoleOf(ctx, circleID, userID)
}
func (m *Module) IsMember(ctx context.Context, circleID, userID int64) (bool, error) {
	return m.svc.IsMember(ctx, circleID, userID)
}
func (m *Module) ListMine(ctx context.Context, userID int64) ([]contract.CircleBrief, error) {
	return m.svc.ListMine(ctx, userID)
}
func (m *Module) Detail(ctx context.Context, viewerID, circleID int64) (contract.CircleDetail, error) {
	return m.svc.Detail(ctx, viewerID, circleID)
}
func (m *Module) Create(ctx context.Context, userID int64, in contract.CreateInput) (contract.CircleBrief, error) {
	return m.svc.Create(ctx, userID, in)
}
func (m *Module) CreateFromContent(ctx context.Context, userID, itemID int64) (contract.CircleBrief, error) {
	return m.svc.CreateFromContent(ctx, userID, itemID)
}
func (m *Module) Apply(ctx context.Context, circleID, userID int64) error {
	return m.svc.Apply(ctx, circleID, userID)
}
func (m *Module) ApproveApply(ctx context.Context, circleID, ownerID, applicantID int64) error {
	return m.svc.ApproveApply(ctx, circleID, ownerID, applicantID)
}
func (m *Module) InviteCode(ctx context.Context, circleID, userID int64) (string, time.Time, error) {
	return m.svc.InviteCode(ctx, circleID, userID)
}
func (m *Module) JoinByInvite(ctx context.Context, userID int64, code string) (contract.CircleBrief, error) {
	return m.svc.JoinByInvite(ctx, userID, code)
}
func (m *Module) Members(ctx context.Context, circleID int64) ([]int64, error) {
	return m.svc.Members(ctx, circleID)
}
func (m *Module) Dissolve(ctx context.Context, circleID, userID int64) error {
	return m.svc.Dissolve(ctx, circleID, userID)
}
func (m *Module) ConvertToPermanent(ctx context.Context, circleID, userID int64) error {
	return m.svc.ConvertToPermanent(ctx, circleID, userID)
}
func (m *Module) EndDue(ctx context.Context) error { return m.svc.EndDue(ctx) }

func (m *Module) handleUserDeactivated(ctx context.Context, e eventbus.Event) error {
	var p struct {
		UserID int64 `json:"user_id,string"`
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.UserID == 0 {
		return nil
	}
	return m.svc.EndOwnedByUser(ctx, p.UserID)
}
func (m *Module) PublishDemand(ctx context.Context, circleID, userID int64, in contract.DemandInput) (contract.Demand, error) {
	return m.svc.PublishDemand(ctx, circleID, userID, in)
}
func (m *Module) ListDemands(ctx context.Context, circleID, viewerID int64, limit int) ([]contract.Demand, error) {
	return m.svc.ListDemands(ctx, circleID, viewerID, limit)
}
func (m *Module) RenewDemand(ctx context.Context, demandID, userID int64) error {
	return m.svc.RenewDemand(ctx, demandID, userID)
}
func (m *Module) PublishFeed(ctx context.Context, circleID, userID int64, text string, imageFileIDs []int64) (int64, error) {
	return m.svc.PublishFeed(ctx, circleID, userID, text, imageFileIDs)
}
func (m *Module) ExpireDemands(ctx context.Context) error { return m.svc.ExpireDemands(ctx) }

// CirclesEndingSoon / DemandsExpiringSoon 到期提醒扫描（通知模块调用，避免其直查 cir_ 表）。
func (m *Module) CirclesEndingSoon(ctx context.Context, within time.Duration, limit int) ([]contract.ExpiringCircle, error) {
	return m.svc.CirclesEndingSoon(ctx, within, limit)
}
func (m *Module) DemandsExpiringSoon(ctx context.Context, within time.Duration, limit int) ([]contract.ExpiringDemand, error) {
	return m.svc.DemandsExpiringSoon(ctx, within, limit)
}
func (m *Module) Mount(ctx context.Context, circleID, userID int64, itemRef string) (contract.Mount, bool, error) {
	return m.svc.Mount(ctx, circleID, userID, itemRef)
}
func (m *Module) ListMounts(ctx context.Context, circleID, viewerID int64) ([]contract.Mount, error) {
	return m.svc.ListMounts(ctx, circleID, viewerID)
}
func (m *Module) ListMyMounts(ctx context.Context, itemRef string, userID int64) ([]contract.Mount, error) {
	return m.svc.ListMyMounts(ctx, itemRef, userID)
}
func (m *Module) ListAppliedMounts(ctx context.Context, userID int64) ([]contract.Mount, error) {
	return m.svc.ListAppliedMounts(ctx, userID)
}
func (m *Module) WithdrawMount(ctx context.Context, mountID, userID int64) error {
	return m.svc.WithdrawMount(ctx, mountID, userID)
}
func (m *Module) DecideMount(ctx context.Context, mountID, userID int64, approve bool) error {
	return m.svc.DecideMount(ctx, mountID, userID, approve)
}
func (m *Module) ListPendingMounts(ctx context.Context, ownerID int64) ([]contract.Mount, error) {
	return m.svc.ListPendingMounts(ctx, ownerID)
}
func (m *Module) ToCube(ctx context.Context, circleID, demandID, cubeID, userID int64) (int64, error) {
	return m.svc.ToCube(ctx, circleID, demandID, cubeID, userID)
}

func (m *Module) ContentMounted(ctx context.Context, circleID int64, itemRef string) (bool, error) {
	return m.svc.ContentMounted(ctx, circleID, itemRef)
}
func (m *Module) Discover(ctx context.Context, viewerID int64, f contract.DiscoverFilter) ([]contract.CircleDiscoverItem, string, error) {
	return m.svc.Discover(ctx, viewerID, f)
}
func (m *Module) MemberItems(ctx context.Context, circleID, viewerID int64) ([]contract.CircleMember, error) {
	return m.svc.MemberItems(ctx, circleID, viewerID)
}
func (m *Module) ListFeeds(ctx context.Context, circleID, viewerID int64, limit int) ([]contract.CircleFeed, error) {
	return m.svc.ListFeeds(ctx, circleID, viewerID, limit)
}
func (m *Module) DeleteFeed(ctx context.Context, circleID, feedID, userID int64) error {
	return m.svc.DeleteFeed(ctx, circleID, feedID, userID)
}
func (m *Module) ListApplications(ctx context.Context, circleID, ownerID int64, status int16) ([]contract.CircleApplication, error) {
	return m.svc.ListApplications(ctx, circleID, ownerID, status)
}
func (m *Module) DecideApplication(ctx context.Context, circleID, ownerID, applicantID int64, approve bool, reason string) error {
	return m.svc.DecideApplication(ctx, circleID, ownerID, applicantID, approve, reason)
}

// ProviderFor trust.ReviewSubjectProvider（circle.demand）。
func (m *Module) ProviderFor() reviewProvider { return reviewProvider{m: m} }

type reviewProvider struct{ m *Module }

func (p reviewProvider) SubjectType() string { return "circle.demand" }
func (p reviewProvider) Extract(ctx context.Context, subjectID int64) (string, []string, error) {
	return p.m.svc.ReviewText(ctx, subjectID)
}
func (p reviewProvider) OwnerOf(ctx context.Context, subjectID int64) (int64, error) {
	return p.m.svc.DemandOwner(ctx, subjectID)
}
func (p reviewProvider) ApplyVerdict(_ context.Context, _ int64, _ bool, _ string) error { return nil }

// CheckDeactivation 实现 deactguard.Guard：仍是进行中圈子的圈主时禁止注销。
// 只看"进行中"（status=0）：已结束/已解散/已封禁/已归档的圈子不需要圈主继续履行义务，
// 不该成为注销的阻碍。
func (m *Module) CheckDeactivation(ctx context.Context, q db.Querier, userID int64) error {
	var n int
	if err := q.QueryRow(ctx,
		`SELECT count(1) FROM cir_circle WHERE owner_user_id=$1 AND status=0`, userID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return deactguard.Block("您仍是进行中圈子的圈主，请先转让或解散圈子后再注销")
	}
	return nil
}

// Resolve 实现 entityref.Resolver（circle / circle.demand 展示）。
func (m *Module) Resolve(ctx context.Context, ref entityref.Ref) (entityref.Info, error) {
	switch ref.Type {
	case "circle.demand":
		d, err := infra.NewStore(m.deps.Pool).GetDemand(ctx, ref.ID)
		if err != nil {
			return entityref.Info{}, err
		}
		return entityref.Info{Title: d.Title, Status: "active", Visibility: "platform"}, nil
	case "circle":
	default:
		return entityref.Info{}, errors.New("circle: 不支持的类型")
	}
	b, err := m.svc.Brief(ctx, ref.ID)
	if err != nil {
		return entityref.Info{}, err
	}
	status := "active"
	if b.Status != contract.CircleActive {
		status = "inactive"
	}
	return entityref.Info{Title: b.Name, Status: status, Visibility: "platform"}, nil
}

// ---- HTTP ----

func (m *Module) handleCreate(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Name          string   `json:"name"`
		Intro         string   `json:"intro"`
		CoverFileID   int64    `json:"cover_file_id,string"`
		RegionCode    string   `json:"region_code"`
		IndustryCodes []string `json:"industry_codes"`
		Type          int16    `json:"type"`
		DurationDays  int      `json:"duration_days"`
		OrgID         int64    `json:"org_id,string"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	res, err := m.svc.Create(req.Context(), userIDFrom(req.Context()), contract.CreateInput{
		Name: body.Name, Intro: body.Intro, CoverFileID: body.CoverFileID, RegionCode: body.RegionCode,
		IndustryCodes: body.IndustryCodes, Type: body.Type, DurationDays: body.DurationDays, OrgID: body.OrgID,
	})
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, res)
}

func (m *Module) handleListMine(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListMine(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleDiscover 圈子发现（公开；登录后带加入/申请状态）。
func (m *Module) handleDiscover(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("cursor"))
	typ, _ := strconv.Atoi(q.Get("type"))
	items, next, err := m.svc.Discover(req.Context(), m.optionalUserID(req), contract.DiscoverFilter{
		Q: q.Get("q"), Region: q.Get("region"), Type: int16(typ), Sort: q.Get("sort"), Limit: limit, Offset: offset,
	})
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	var cursor any
	if next != "" {
		cursor = next
	}
	writeData(w, map[string]any{"items": items, "next_cursor": cursor})
}

func (m *Module) handleDetail(w http.ResponseWriter, req *http.Request) {
	id := pathID(req, "id")
	viewer := m.optionalUserID(req)
	d, err := m.svc.Detail(req.Context(), viewer, id)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, d)
}

func (m *Module) handleCreateFromContent(w http.ResponseWriter, req *http.Request) {
	var body struct {
		ContentRef string `json:"content_ref"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.ContentRef == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	parts := strings.SplitN(body.ContentRef, ":", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "content.") {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	cb, err := m.svc.CreateFromContent(req.Context(), userIDFrom(req.Context()), id)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, cb)
}

func (m *Module) handleApply(w http.ResponseWriter, req *http.Request) {
	if err := m.svc.Apply(req.Context(), pathID(req, "id"), userIDFrom(req.Context())); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"applied": true})
}

func (m *Module) handleInvite(w http.ResponseWriter, req *http.Request) {
	code, expire, err := m.svc.InviteCode(req.Context(), pathID(req, "id"), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"code": code, "expire_at": expire})
}

func (m *Module) handleJoin(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Code == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	res, err := m.svc.JoinByInvite(req.Context(), userIDFrom(req.Context()), body.Code)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, res)
}

func (m *Module) handleMembers(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.MemberItems(req.Context(), pathID(req, "id"), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleApplications 圈主查看入圈申请（status=0/1/2；缺省待审）。
func (m *Module) handleApplications(w http.ResponseWriter, req *http.Request) {
	status := contract.ApplyPending
	if v, err := strconv.Atoi(req.URL.Query().Get("status")); err == nil {
		status = int16(v)
	}
	items, err := m.svc.ListApplications(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), status)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

// handleDecideApplication 圈主通过/拒绝入圈申请。
func (m *Module) handleDecideApplication(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Approve bool   `json:"approve"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	err := m.svc.DecideApplication(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), pathID(req, "uid"), body.Approve, body.Reason)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"approved": body.Approve})
}

// handleListFeeds 圈内动态/公告（成员可见）。
func (m *Module) handleListFeeds(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.ListFeeds(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), limit)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleDissolve(w http.ResponseWriter, req *http.Request) {
	if err := m.svc.Dissolve(req.Context(), pathID(req, "id"), userIDFrom(req.Context())); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"dissolved": true})
}

// handleLeave 成员本人退出圈子。
func (m *Module) handleLeave(w http.ResponseWriter, req *http.Request) {
	if err := m.svc.Leave(req.Context(), pathID(req, "id"), userIDFrom(req.Context())); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"left": true})
}

// handleRemoveMember 圈主把成员移出圈子。
func (m *Module) handleRemoveMember(w http.ResponseWriter, req *http.Request) {
	uid, err := strconv.ParseInt(req.PathValue("uid"), 10, 64)
	if err != nil || uid == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	if err := m.svc.RemoveMember(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), uid); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"removed": true})
}

// handleAdminDissolve 平台代操作：解散圈子（before/after 快照入审计）。
// handleAdminDetail 平台圈子详情：关于、成员、动态、需求、挂载（最近 50 条）。
func (m *Module) handleAdminDetail(w http.ResponseWriter, req *http.Request) {
	id := pathID(req, "id")
	st := infra.NewStore(m.deps.Pool)
	cr, err := st.CircleDetail(req.Context(), id)
	if err != nil {
		writeErr(w, 140001, "圈子不存在")
		return
	}
	ownerName := m.svc.DisplayName(req.Context(), cr.OwnerID)
	c := map[string]any{"id": strconv.FormatInt(id, 10), "name": cr.Name, "intro": cr.Intro, "type": cr.Type,
		"status": cr.Status, "owner_user_id": strconv.FormatInt(cr.OwnerID, 10), "member_count": cr.Members,
		"region_code": cr.Region, "created_at": cr.Created.Unix()}
	if cr.EndAt != nil {
		c["end_at"] = cr.EndAt.Unix()
	}

	rows, _ := st.CircleMembers(req.Context(), id)
	memberItems := []map[string]any{}
	for _, r := range rows {
		nick := m.svc.DisplayName(req.Context(), r.UserID)
		memberItems = append(memberItems, map[string]any{"user_id": strconv.FormatInt(r.UserID, 10),
			"nickname": nick, "joined_via": r.Via, "joined_at": r.Joined.Unix()})
	}
	demands := m.adminDemands(req.Context(), id)
	feeds := m.adminFeeds(req.Context(), id)
	mounts := m.adminMounts(req.Context(), id)
	writeData(w, map[string]any{"circle": c, "owner_name": ownerName, "members": memberItems,
		"demands": demands, "feeds": feeds, "mounts": mounts})
}

func (m *Module) adminDemands(ctx context.Context, circleID int64) []map[string]any {
	rows, _ := infra.NewStore(m.deps.Pool).AdminDemands(ctx, circleID)
	out := []map[string]any{}
	for _, r := range rows {
		nick := m.svc.DisplayName(ctx, r.AuthorID)
		out = append(out, map[string]any{"id": strconv.FormatInt(r.ID, 10), "author_id": strconv.FormatInt(r.AuthorID, 10),
			"author_name": nick, "title": r.Title, "content": r.Content, "status": r.Status, "created_at": r.Created.Unix()})
	}
	return out
}

func (m *Module) adminFeeds(ctx context.Context, circleID int64) []map[string]any {
	rows, _ := infra.NewStore(m.deps.Pool).AdminFeeds(ctx, circleID)
	out := []map[string]any{}
	for _, r := range rows {
		nick := m.svc.DisplayName(ctx, r.AuthorID)
		out = append(out, map[string]any{"id": strconv.FormatInt(r.ID, 10), "author_id": strconv.FormatInt(r.AuthorID, 10),
			"author_name": nick, "text": r.Text, "status": r.Status, "created_at": r.Created.Unix()})
	}
	return out
}

func (m *Module) adminMounts(ctx context.Context, circleID int64) []map[string]any {
	rows, _ := infra.NewStore(m.deps.Pool).AdminMounts(ctx, circleID)
	// 标题经 content.Briefs 批量补（不再跨模块查内容表）
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if id := refContentID(r.Ref); id != 0 {
			ids = append(ids, id)
		}
	}
	briefs := map[int64]contentcontract.Brief{}
	if m.deps.Content != nil && len(ids) > 0 {
		if got, err := m.deps.Content.Briefs(ctx, ids); err == nil {
			briefs = got
		}
	}
	out := []map[string]any{}
	for _, r := range rows {
		title := r.Title
		if b, ok := briefs[refContentID(r.Ref)]; ok {
			title = b.Title
		}
		out = append(out, map[string]any{"id": strconv.FormatInt(r.ID, 10), "item_ref": r.Ref, "item_title": title,
			"mount_type": r.MountType, "approval_status": r.Approval, "status": r.Status, "created_at": r.Created.Unix()})
	}
	return out
}

// refContentID 从 item_ref（content.project:123）取内容 ID。
func refContentID(ref string) int64 {
	sep := strings.LastIndex(ref, ":")
	if sep < 0 {
		return 0
	}
	id, err := strconv.ParseInt(ref[sep+1:], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// handleAdminStats 数据概览：新增圈数（常设/临时）、周期活跃圈、成员趋势。
func (m *Module) handleAdminStats(w http.ResponseWriter, req *http.Request) {
	days, _ := strconv.Atoi(req.URL.Query().Get("days"))
	if days <= 0 || days > 90 {
		days = 30
	}
	st, _ := infra.NewStore(m.deps.Pool).AdminStats(req.Context(), days)
	rate := 0.0
	if st.DemandTotal > 0 {
		rate = float64(st.DemandValid) * 100 / float64(st.DemandTotal)
	}
	trend := []map[string]any{}
	for _, p := range st.Trend {
		trend = append(trend, map[string]any{"date": p.Date, "new_members": p.Count})
	}
	writeData(w, map[string]any{"days": days, "new_total": st.Total, "new_permanent": st.Permanent,
		"new_temporary": st.Temporary, "active_circles": st.Active, "members_total": st.MembersTotal,
		"demands_total": st.DemandTotal, "demand_valid_rate": rate, "member_trend": trend})
}

func (m *Module) handleAdminRemoveDemand(w http.ResponseWriter, req *http.Request) {
	m.removeCircleContent(w, req, "did", "circle:demand:remove", "cir_demand")
}
func (m *Module) handleAdminRemoveFeed(w http.ResponseWriter, req *http.Request) {
	m.removeCircleContent(w, req, "fid", "circle:feed:remove", "cir_feed")
}
func (m *Module) handleAdminRemoveMount(w http.ResponseWriter, req *http.Request) {
	m.removeCircleContent(w, req, "mid", "circle:mount:remove", "cir_mount")
}

// removeCircleContent 平台内容处置：软删（status=2）并写审计。
func (m *Module) removeCircleContent(w http.ResponseWriter, req *http.Request, param, action, table string) {
	circleID := pathID(req, "id")
	itemID := pathID(req, param)
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	if strings.TrimSpace(body.Reason) == "" {
		writeErr(w, codeParamInvalid, "必须填写原因")
		return
	}
	ok, err := infra.NewStore(m.deps.Pool).RemoveContent(req.Context(), table, itemID, circleID)
	if err != nil || !ok {
		writeErr(w, 140001, "内容不存在")
		return
	}
	if table == "cir_feed" {
		_ = infra.NewStore(m.deps.Pool).DecFeedCount(req.Context(), circleID)
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin", Action: action,
			TargetRef: fmt.Sprintf(`{"type":"%s","id":"%d"}`, table, itemID),
			Detail:    map[string]any{"circle_id": strconv.FormatInt(circleID, 10), "reason": body.Reason},
			Result:    audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"removed": true})
}

// handleAdminList 平台圈子列表（名称模糊检索；id 一律以字符串返回）。
func (m *Module) handleAdminList(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := strings.TrimSpace(req.URL.Query().Get("q"))
	status := -1
	if v, err := strconv.Atoi(req.URL.Query().Get("status")); err == nil {
		status = v
	}
	rows, err := infra.NewStore(m.deps.Pool).AdminCircles(req.Context(), q, limit, status)
	if err != nil {
		writeErr(w, 9, "服务错误")
		return
	}
	items := make([]map[string]any, 0, limit)
	for _, r := range rows {
		items = append(items, map[string]any{
			"id": strconv.FormatInt(r.ID, 10), "name": r.Name, "type": r.Type, "status": r.Status,
			"prev_status": r.Prev, "owner_user_id": strconv.FormatInt(r.OwnerID, 10), "member_count": r.Members,
			"region_code": r.Region, "created_at": r.Created.Unix(),
		})
	}
	writeData(w, map[string]any{"items": items})
}

// handleBatchStatus 平台批量封禁/归档/解封/恢复（≤100；必填原因；逐圈审计与结果）。
func (m *Module) handleBatchStatus(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
		Reason string   `json:"reason"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil || len(body.IDs) == 0 || len(body.IDs) > 100 || strings.TrimSpace(body.Reason) == "" {
		writeErr(w, codeParamInvalid, "参数错误（1-100 个圈子且必须给原因）")
		return
	}
	action := body.Action
	switch action {
	case "ban", "archive", "unban", "restore":
	default:
		writeErr(w, codeParamInvalid, "不支持的动作")
		return
	}
	type item struct {
		ID     string `json:"id"`
		OK     bool   `json:"ok"`
		Before int16  `json:"before,omitempty"`
		After  int16  `json:"after,omitempty"`
		Error  string `json:"error,omitempty"`
	}
	items := make([]item, 0, len(body.IDs))
	succeeded, failed := 0, 0
	for _, raw := range body.IDs {
		id, _ := strconv.ParseInt(raw, 10, 64)
		if id == 0 {
			items = append(items, item{ID: raw, Error: "非法圈子ID"})
			failed++
			continue
		}
		before, after, err := m.svc.AdminSetStatus(req.Context(), id, action)
		if err != nil {
			items = append(items, item{ID: raw, Error: err.Error()})
			failed++
			m.auditCircleBatch(req, action, id, before, 0, body.Reason, false)
			continue
		}
		m.auditCircleBatch(req, action, id, before, after, body.Reason, true)
		items = append(items, item{ID: raw, OK: true, Before: before, After: after})
		succeeded++
	}
	writeData(w, map[string]any{"items": items, "succeeded": succeeded, "failed": failed})
}

// auditCircleBatch 批量处置逐圈审计（前后状态 + 批量原因）。
func (m *Module) auditCircleBatch(req *http.Request, action string, id int64, before, after int16, reason string, ok bool) {
	if m.deps.Audit == nil {
		return
	}
	res := audit.ResultOK
	if !ok {
		res = audit.ResultFailed
	}
	_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
		ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin",
		Action: "circle:admin:" + action, TargetRef: fmt.Sprintf(`{"id":"%d","type":"circle"}`, id),
		Detail: audit.Change{Before: map[string]any{"status": before}, After: map[string]any{"status": after}}.Snapshot(reason),
		Result: res, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
	})
}

// handleResetInvite 圈主重置邀请（旧链接/二维码立即失效）。
func (m *Module) handleResetInvite(w http.ResponseWriter, req *http.Request) {
	n, err := m.svc.ResetInvites(req.Context(), pathID(req, "id"), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"invalidated": n})
}

// handleCard 圈名片数据：圈信息 + 小程序码（前端 Canvas 负责排版与保存）。
func (m *Module) handleCard(w http.ResponseWriter, req *http.Request) {
	id := pathID(req, "id")
	d, code, err := m.svc.CardContext(req.Context(), id, userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	ownerName := m.svc.DisplayName(req.Context(), d.OwnerUserID)
	if ownerName == "" {
		ownerName = "圈主"
	}
	var qr []byte
	if m.deps.Coder != nil {
		qr, err = m.deps.Coder.MiniProgramCode(req.Context(), "pages/circle/index", "c="+code)
		if err != nil {
			writeErr(w, codeInternal, "小程序码生成失败")
			return
		}
	}
	writeData(w, map[string]any{
		"circle_id": d.ID, "name": d.Name, "intro": d.Intro, "member_count": d.MemberCount,
		"owner_name": ownerName, "invite_code": code,
		"qr_png_base64": base64.StdEncoding.EncodeToString(qr),
	})
}

func (m *Module) handleAdminDissolve(w http.ResponseWriter, req *http.Request) {
	id := pathID(req, "id")
	var body struct {
		Reason string `json:"reason"`
	}
	if id == 0 || json.NewDecoder(req.Body).Decode(&body) != nil || body.Reason == "" {
		writeErr(w, 1, "参数错误（必须给原因）")
		return
	}
	before, err := infra.NewStore(m.deps.Pool).CircleStatus(req.Context(), id)
	if err != nil {
		writeErr(w, 4, "圈子不存在")
		return
	}
	if err := m.svc.AdminDissolve(req.Context(), id); err != nil {
		writeCircleErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorAdmin, Channel: "admin", Action: "circle:admin:dissolve",
			TargetRef: fmt.Sprintf(`{"id":"%d","type":"circle"}`, id),
			Detail:    audit.Change{Before: map[string]any{"status": before}, After: map[string]any{"status": 2}}.Snapshot(body.Reason),
			Result:    audit.ResultOK, IP: audit.ClientIP(req),
		})
	}
	writeData(w, map[string]any{"dissolved": true})
}

func (m *Module) handleConvert(w http.ResponseWriter, req *http.Request) {
	id := pathID(req, "id")
	uid := userIDFrom(req.Context())
	if err := m.svc.ConvertToPermanent(req.Context(), id, uid); err != nil {
		writeCircleErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: uid, ActorType: audit.ActorUser, Channel: "mp", Action: "circle:convert",
			TargetRef: fmt.Sprintf(`{"type":"circle","id":"%d"}`, id),
			Detail:    audit.Change{Before: map[string]any{"type": "temporary"}, After: map[string]any{"type": "permanent"}}.Snapshot("转常设圈"),
			Result:    audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"converted": true})
}

func (m *Module) handlePublishDemand(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Title         string   `json:"title"`
		Content       string   `json:"content"`
		DemandType    string   `json:"demand_type"`
		RegionCode    string   `json:"region_code"`
		IndustryCodes []string `json:"industry_codes"`
		Days          int      `json:"days"`
		Scope         int16    `json:"scope"`
		ContactPhone  string   `json:"contact_phone"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	d, err := m.svc.PublishDemand(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), contract.DemandInput{
		Title: body.Title, Content: body.Content, DemandType: body.DemandType, RegionCode: body.RegionCode,
		IndustryCodes: body.IndustryCodes, Days: body.Days, Scope: body.Scope, ContactPhone: body.ContactPhone,
	})
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, d)
}

func (m *Module) handleListDemands(w http.ResponseWriter, req *http.Request) {
	limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
	items, err := m.svc.ListDemands(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), limit)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleRenewDemand(w http.ResponseWriter, req *http.Request) {
	if err := m.svc.RenewDemand(req.Context(), pathID(req, "did"), userIDFrom(req.Context())); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"renewed": true})
}

func (m *Module) handlePublishFeed(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Text         string  `json:"text"`
		ImageFileIDs []int64 `json:"image_file_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	id, err := m.svc.PublishFeed(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), body.Text, body.ImageFileIDs)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"id": strconv.FormatInt(id, 10)})
}

// handleUpdateAnnouncement 圈主编辑圈公告；不产生动态/通知，也不占发布额度。
func (m *Module) handleUpdateAnnouncement(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	text, err := m.svc.UpdateAnnouncement(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), body.Text)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"announcement": text})
}

func (m *Module) handleDeleteFeed(w http.ResponseWriter, req *http.Request) {
	if err := m.svc.DeleteFeed(req.Context(), pathID(req, "id"), pathID(req, "fid"), userIDFrom(req.Context())); err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"deleted": true})
}

// ---- 挂载与到猫立方里办（§6.6/6.7）----

func (m *Module) handleMount(w http.ResponseWriter, req *http.Request) {
	var body struct {
		ItemRef string `json:"item_ref"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.ItemRef == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	mt, direct, err := m.svc.Mount(req.Context(), pathID(req, "id"), userIDFrom(req.Context()), body.ItemRef)
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorUser, Channel: "mp",
			Action: "circle:mount:request", TargetRef: body.ItemRef,
			Detail: map[string]any{"circle_id": strconv.FormatInt(pathID(req, "id"), 10), "direct": direct, "mount_id": mt.ID},
			Result: audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"mount": mt, "direct": direct})
}

func (m *Module) handleListMounts(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListMounts(req.Context(), pathID(req, "id"), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleListPendingMounts(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListPendingMounts(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleListMyMounts(w http.ResponseWriter, req *http.Request) {
	itemRef := strings.TrimSpace(req.URL.Query().Get("item_ref"))
	if itemRef == "" {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	items, err := m.svc.ListMyMounts(req.Context(), itemRef, userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleListAppliedMounts(w http.ResponseWriter, req *http.Request) {
	items, err := m.svc.ListAppliedMounts(req.Context(), userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"items": items})
}

func (m *Module) handleWithdrawMount(w http.ResponseWriter, req *http.Request) {
	mid := pathID(req, "mid")
	uid := userIDFrom(req.Context())
	if err := m.svc.WithdrawMount(req.Context(), mid, uid); err != nil {
		writeCircleErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: uid, ActorType: audit.ActorUser, Channel: "mp", Action: "circle:mount:withdraw",
			TargetRef: fmt.Sprintf(`{"type":"circle.mount","id":"%d"}`, mid),
			Result:    audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"withdrawn": true})
}

func (m *Module) handleDecideMount(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Approve bool `json:"approve"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	if err := m.svc.DecideMount(req.Context(), pathID(req, "mid"), userIDFrom(req.Context()), body.Approve); err != nil {
		writeCircleErr(w, err)
		return
	}
	if m.deps.Audit != nil {
		action := "circle:mount:reject"
		if body.Approve {
			action = "circle:mount:approve"
		}
		_ = m.deps.Audit.Record(req.Context(), nil, audit.Entry{
			ActorID: userIDFrom(req.Context()), ActorType: audit.ActorUser, Channel: "mp", Action: action,
			TargetRef: fmt.Sprintf(`{"type":"circle.mount","id":"%d"}`, pathID(req, "mid")),
			Result:    audit.ResultOK, IP: audit.ClientIP(req), RequestID: audit.RequestIDOf(req.Context()),
		})
	}
	writeData(w, map[string]any{"approved": body.Approve})
}

func (m *Module) handleToCube(w http.ResponseWriter, req *http.Request) {
	var body struct {
		CubeID int64 `json:"cube_id,string"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.CubeID == 0 {
		writeErr(w, codeParamInvalid, "参数错误")
		return
	}
	projectID, err := m.svc.ToCube(req.Context(), pathID(req, "id"), pathID(req, "did"), body.CubeID, userIDFrom(req.Context()))
	if err != nil {
		writeCircleErr(w, err)
		return
	}
	writeData(w, map[string]any{"project_id": strconv.FormatInt(projectID, 10)})
}

// ---- 辅助 ----

func (m *Module) optionalUserID(req *http.Request) int64 {
	token := authctx.Bearer(req)
	if token == "" {
		return 0
	}
	uid, ver, err := m.deps.Identity.Authenticate(req.Context(), token)
	if err != nil {
		return 0
	}
	b, err := m.deps.Identity.UserBrief(req.Context(), uid)
	if err != nil || b.AuthzVer != ver || (b.Status != 0 && b.Status != 1) {
		return 0
	}
	return uid
}

func (m *Module) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		token := authctx.Bearer(req)
		if token == "" {
			writeErr(w, codeUnauthorized, "未登录")
			return
		}
		uid, ver, err := m.deps.Identity.Authenticate(req.Context(), token)
		if err != nil {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		brief, err := m.deps.Identity.UserBrief(req.Context(), uid)
		if err != nil || brief.AuthzVer != ver || (brief.Status != 0 && brief.Status != 1) {
			writeErr(w, codeUnauthorized, "登录已失效")
			return
		}
		next(w, req.WithContext(authctx.WithUserID(req.Context(), uid)))
	}
}

func userIDFrom(ctx context.Context) int64 { return authctx.UserID(ctx) }

func pathID(req *http.Request, name string) int64 {
	id, _ := strconv.ParseInt(req.PathValue(name), 10, 64)
	return id
}

func writeCircleErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		apperr.Write(w, apperr.NotFound(codeNotFound, "圈子不存在或不可见"))
	case errors.Is(err, domain.ErrNotRealname):
		apperr.Write(w, apperr.BadRequest(codeNotRealname, "请先完成实名认证"))
	case errors.Is(err, domain.ErrNoPermission):
		apperr.Write(w, apperr.Forbidden(codeNoPermission, "无权操作该圈子"))
	case errors.Is(err, domain.ErrEnded):
		apperr.Write(w, apperr.Forbidden(codeNoPermission, "圈子已结束"))
	case errors.Is(err, domain.ErrDuration):
		apperr.Write(w, apperr.BadRequest(codeDuration, "圈子时长不合法"))
	case errors.Is(err, domain.ErrMemberOnly):
		apperr.Write(w, apperr.Forbidden(codeMemberOnly, "普通用户仅支持 30 天内临时圈，请开通 VIP"))
	case errors.Is(err, domain.ErrCircleLimit):
		apperr.Write(w, apperr.TooManyRequests(codeCircleLimit, "建圈数量已达上限"))
	case errors.Is(err, domain.ErrInviteInvalid):
		apperr.Write(w, apperr.BadRequest(codeInviteBad, "邀请码无效或已失效"))
	case errors.Is(err, domain.ErrPostQuota):
		apperr.Write(w, apperr.TooManyRequests(codePostQuota, "今日发布额度已满"))
	case errors.Is(err, domain.ErrAnnouncementOwnerOnly):
		apperr.Write(w, apperr.Forbidden(codeNoPermission, "仅圈主可编辑圈公告"))
	case errors.Is(err, domain.ErrAnnouncementTooLong):
		apperr.Write(w, apperr.BadRequest(codeInvalidInput, "公告最多 100 字"))
	case errors.Is(err, domain.ErrMountLimit):
		apperr.Write(w, apperr.TooManyRequests(codeMountLimit, "该圈挂载已满"))
	case errors.Is(err, domain.ErrRegionRequired), errors.Is(err, domain.ErrIndustryRequired):
		apperr.Write(w, apperr.BadRequest(codeInvalidInput, err.Error()))
	case errors.Is(err, domain.ErrFeedTooLong):
		apperr.Write(w, apperr.BadRequest(codeInvalidInput, "动态内容最多50字"))
	case errors.Is(err, domain.ErrInvalidInput):
		apperr.Write(w, apperr.BadRequest(codeInvalidInput, "参数错误"))
	case errors.Is(err, domain.ErrNotMember):
		apperr.Write(w, apperr.BadRequest(codeNotMember, "不是该圈成员"))
	case errors.Is(err, domain.ErrOwnerCannotLeave):
		apperr.Write(w, apperr.Forbidden(codeOwnerCannotLeave, "圈主不能退出圈子，请解散圈子或先转让"))
	case errors.Is(err, domain.ErrNotOnboard):
		apperr.Write(w, apperr.Forbidden(codeNoPermission, "请先完成入驻审核后再加入圈子"))
	default:
		apperr.Write(w, apperr.Internal(err))
	}
}

func httpStatus(code int) int {
	switch code {
	case codeUnauthorized:
		return http.StatusUnauthorized
	case codeNoPermission:
		return http.StatusForbidden
	case codeNotFound:
		return http.StatusNotFound
	case codeCircleLimit, codePostQuota:
		return http.StatusTooManyRequests
	case codeParamInvalid, codeNotRealname, codeDuration, codeInviteBad, codeInvalidInput:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func writeData(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeErr(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus(code))
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}

type cubefacade = app.CubeFacade

var _ contract.Facade = (*Module)(nil)
var _ entityref.Resolver = (*Module)(nil)
var _ = fmt.Sprintf
