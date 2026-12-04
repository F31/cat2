// Package app notice 应用服务：模板数据驱动的事件触达、订阅额度、同圈同日合并、站内兜底。
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"catcube/internal/kernel/db"
	"catcube/internal/kernel/eventbus"
	circlecontract "catcube/internal/modules/circle/contract"
	contentcontract "catcube/internal/modules/content/contract"
	cubecontract "catcube/internal/modules/cube/contract"
	idcontract "catcube/internal/modules/identity/contract"
	memcontract "catcube/internal/modules/membership/contract"
	"catcube/internal/modules/notice/contract"
	"catcube/internal/modules/notice/internal/domain"
	"catcube/internal/modules/notice/internal/infra"
	"catcube/pkg/ids"
)

// CircleFacade 圈成员（合并发送用；notice 依赖 circle contract，不读其表）。
type CircleFacade interface {
	Members(ctx context.Context, circleID int64) ([]int64, error)
	// 到期提醒扫描：只读投影，SQL 在 circle 自己的 infra 里。
	CirclesEndingSoon(ctx context.Context, within time.Duration, limit int) ([]circlecontract.ExpiringCircle, error)
	DemandsExpiringSoon(ctx context.Context, within time.Duration, limit int) ([]circlecontract.ExpiringDemand, error)
}

// MembershipFacade 会员到期扫描（仅到期提醒用）。
type MembershipFacade interface {
	ExpiringMembers(ctx context.Context, within time.Duration, limit int) ([]memcontract.ExpiringMember, error)
}

// CubeFacade 立方套餐到期与任务逾期扫描（仅到期提醒用）。
type CubeFacade interface {
	CubesExpiringPlan(ctx context.Context, within time.Duration, limit int) ([]cubecontract.ExpiringCubePlan, error)
	OverdueTasks(ctx context.Context, limit int) ([]cubecontract.OverdueTask, error)
}

// ContentFacade 会议/活动开始提醒扫描（仅到期提醒用）。
type ContentFacade interface {
	SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]contentcontract.SessionAttendee, error)
}

// Repo 应用层仓储能力。
type Repo interface {
	BatchInsertNotice(ctx context.Context, items []infra.Notice) (int, error)
	UpsertTemplate(ctx context.Context, id int64, t domain.Template) error
	ListTemplates(ctx context.Context) ([]domain.Template, error)
	TemplateByEvent(ctx context.Context, eventCode string) (domain.Template, error)
	UpdateTemplate(ctx context.Context, eventCode, title, content string, channels []string, closeable bool) (int64, error)
	InsertNotice(ctx context.Context, q infra.Querier, n infra.Notice) error
	ListNotices(ctx context.Context, userID int64, unreadOnly bool, limit int) ([]infra.Notice, error)
	UnreadCount(ctx context.Context, userID int64) (int, error)
	MarkRead(ctx context.Context, userID, noticeID int64) error
	Preference(ctx context.Context, userID int64, code string) (bool, error)
	SetPreference(ctx context.Context, userID int64, code string, enabled bool) error
	IncrQuota(ctx context.Context, userID int64, code string, n int) error
	ConsumeQuota(ctx context.Context, q infra.Querier, userID int64, code string) (bool, error)
	UpsertDigest(ctx context.Context, circleID int64) (int, error)
	DueDigests(ctx context.Context, limit int) ([]int64, error)
	DigestCount(ctx context.Context, circleID int64) (int, error)
	MarkDigestSent(ctx context.Context, circleID, noticeID int64) error
}

// Options 构造参数。
// SubscribeSender 订阅消息发送端口（notice 只依赖最小接口，避免绑定短信通道）。
type SubscribeSender interface {
	SendSubscribeMessage(ctx context.Context, openID, templateID string, data map[string]string) error
}

type Options struct {
	Repo       Repo
	Pool       *db.Pool
	Bus        *eventbus.Bus
	Circle     CircleFacade
	Membership MembershipFacade
	Cube       CubeFacade
	Content    ContentFacade
	Subscribe  SubscribeSender
	OpenID     func(ctx context.Context, userID int64) (string, error)
	TemplateID func(ctx context.Context, code string) (string, bool)
	// Identity 取昵称/脱敏手机号（用于"有人关注了你"这类需要说明"是谁"的通知）
	Identity idcontract.Facade
	// ReviewerIDs 按权限点取后台用户（平台审核类通知的收件人）。
	ReviewerIDs func(ctx context.Context, perm string) ([]int64, error)
}

// Service notice 应用服务。
type Service struct {
	repo       Repo
	pool       *db.Pool
	bus        *eventbus.Bus
	circle     CircleFacade
	membership MembershipFacade
	cube       CubeFacade
	content    ContentFacade
	subscribe  SubscribeSender
	openID     func(ctx context.Context, userID int64) (string, error)
	templateID func(ctx context.Context, code string) (string, bool)
	identity   idcontract.Facade
	// reviewerIDs 平台审核类通知的收件人来源（按权限点查后台用户）。
	reviewerIDs func(ctx context.Context, perm string) ([]int64, error)

	mu        sync.RWMutex
	templates map[string]domain.Template
}

func New(o Options) *Service {
	s := &Service{repo: o.Repo, pool: o.Pool, bus: o.Bus, circle: o.Circle,
		membership: o.Membership, cube: o.Cube, content: o.Content,
		subscribe: o.Subscribe, openID: o.OpenID, templateID: o.TemplateID,
		reviewerIDs: o.ReviewerIDs, identity: o.Identity,
		templates: map[string]domain.Template{}}
	for _, t := range Templates {
		s.templates[t.EventCode] = t
	}
	return s
}

// Register 登记模板（幂等，后台可改文案/渠道）。
func (s *Service) Register(ctx context.Context) error {
	for _, t := range Templates {
		if err := s.repo.UpsertTemplate(ctx, int64(ids.New()), t); err != nil {
			return err
		}
	}
	return nil
}

// Topics 订阅的全部业务事件 Topic。
func Topics() []string {
	out := make([]string, 0, len(Templates))
	for _, t := range Templates {
		out = append(out, t.EventCode)
	}
	return out
}

// handleCircleFanout 圈子结束/解散：向全部成员写站内信（按个人偏好过滤）。
// handleCertSubmitted 认证提交通知：
//   - reviewer_type=2（个人组织认证）→ 通知目标企业账号（org_id 即企业账号 user_id），
//     让企业管理员在"认证中心"看到待审并处理；
//   - reviewer_type=1（平台审核）→ 通知拥有 verify:cert:review 的后台用户；
//     同时给申请人发一条"已收到"，避免无反馈。
func (s *Service) handleCertSubmitted(ctx context.Context, tpl domain.Template, payload map[string]any) error {
	rt := nestedID(payload, "reviewer_type")
	title := domain.Render(tpl.TitleTpl, payload)
	content := domain.Render(tpl.ContentTpl, payload)
	insert := func(uid int64, ti, co string) error {
		if uid == 0 {
			return nil
		}
		return s.repo.InsertNotice(ctx, s.pool, infra.Notice{
			ID: int64(ids.New()), UserID: uid, TemplateCode: tpl.Code,
			Title: ti, Content: co, Ref: noticeRef(payload, ""), Channel: domain.ChannelInApp,
		})
	}

	if rt == 2 {
		orgID := nestedID(payload, "org_id")
		return insert(orgID, title, content)
	}

	// 平台审核：通知审核人 + 回执给申请人
	var firstErr error
	if s.reviewerIDs != nil {
		if ids, err := s.reviewerIDs(ctx, "verify:cert:review"); err != nil {
			firstErr = err
		} else {
			for _, uid := range ids {
				if err := insert(uid, title, content); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

// handleFollowed "有人关注了你"：收件人是被关注者，正文写清"谁关注了你"（姓名 + 脱敏手机号），
// ref 指向关注人的名片，点击即可查看（能否看到完整联系方式仍由名片页的会员/实名规则决定）。
func (s *Service) handleFollowed(ctx context.Context, tpl domain.Template, payload map[string]any) error {
	followeeID := nestedID(payload, "followee_id")
	if followeeID == 0 {
		// 关注的是企业/机构主体时，followee_id 为空，退回收件人规则
		if uid, ok := domain.Receiver(tpl.ReceiverRule, payload); ok {
			followeeID = uid
		}
	}
	followerID := nestedID(payload, "follower_id")
	if followeeID == 0 || followerID == 0 {
		return nil
	}
	if tpl.Closeable {
		enabled, err := s.repo.Preference(ctx, followeeID, tpl.Code)
		if err != nil {
			return err
		}
		if !enabled {
			return nil
		}
	}
	name, phone := "", ""
	if s.identity != nil {
		if brief, err := s.identity.UserBrief(ctx, followerID); err == nil {
			name = brief.Nickname
			phone = brief.PhoneMasked
		}
	}
	if name == "" {
		name = "一位用户"
	}
	content := fmt.Sprintf("%s 关注了你，点击查看名片。", name)
	if phone != "" {
		content = fmt.Sprintf("%s（%s）关注了你，点击查看名片。", name, phone)
	}
	return s.repo.InsertNotice(ctx, s.pool, infra.Notice{
		ID: int64(ids.New()), UserID: followeeID, TemplateCode: tpl.Code,
		Title: domain.Render(tpl.TitleTpl, payload), Content: content,
		Ref:     fmt.Sprintf("user:%d", followerID),
		Channel: domain.ChannelInApp,
	})
}

func (s *Service) handleCircleFanout(ctx context.Context, tpl domain.Template, payload map[string]any) error {
	circleID := nestedID(payload, "circle_id")
	if circleID == 0 || s.circle == nil {
		return nil
	}
	members, err := s.circle.Members(ctx, circleID)
	if err != nil {
		return err
	}
	title := domain.Render(tpl.TitleTpl, payload)
	content := domain.Render(tpl.ContentTpl, payload)
	for _, uid := range members {
		if tpl.Closeable {
			enabled, err := s.repo.Preference(ctx, uid, tpl.Code)
			if err != nil {
				return err
			}
			if !enabled {
				continue
			}
		}
		if err := s.repo.InsertNotice(ctx, s.pool, infra.Notice{
			ID: int64(ids.New()), UserID: uid, TemplateCode: tpl.Code,
			Title: title, Content: content, Ref: noticeRef(payload, ""), Channel: domain.ChannelInApp,
		}); err != nil {
			slog.Warn("notice 圈子成员通知失败", "circle", circleID, "user", uid, "err", err)
		}
	}
	return nil
}

// Handle 事件触达：查模板 → 接收人 → 偏好 → 渠道（订阅额度不足降级站内）→ 合并或写站内。
func (s *Service) Handle(ctx context.Context, e eventbus.Event) error {
	tpl, ok := s.template(ctx, e.Topic)
	if !ok {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(e.Payload, &payload); err != nil {
		return nil
	}
	// 圈子结束/解散需要触达全部成员，而不是模板里的单个 owner/user。
	if e.Topic == "circle.CircleEnded.v1" || e.Topic == "circle.CircleDissolved.v1" {
		return s.handleCircleFanout(ctx, tpl, payload)
	}
	// 认证提交需要触达"审核方"：企业审核发给目标企业账号，平台审核发给申请人确认。
	if e.Topic == "verify.CertificationSubmitted.v1" {
		return s.handleCertSubmitted(ctx, tpl, payload)
	}
	// "有人关注了你"：带上关注人姓名 + 脱敏手机号，并指向其名片，方便直接点开查看
	if e.Topic == "social.Followed.v1" {
		return s.handleFollowed(ctx, tpl, payload)
	}
	userID, ok := domain.Receiver(tpl.ReceiverRule, payload)
	if !ok || userID == 0 {
		return nil
	}
	// 偏好：可关闭且已关闭 → 跳过（资金/审核类不可关闭）
	if tpl.Closeable {
		enabled, err := s.repo.Preference(ctx, userID, tpl.Code)
		if err != nil {
			return err
		}
		if !enabled {
			return nil
		}
	}
	title := domain.Render(tpl.TitleTpl, payload)
	content := domain.Render(tpl.ContentTpl, payload)

	// 同圈同日合并：仅累计，由日结 Job 汇总发送
	if tpl.MergeRule == domain.MergeSameCircleDay {
		if circleID := nestedID(payload, "circle_id"); circleID != 0 {
			_, err := s.repo.UpsertDigest(ctx, circleID)
			return err
		}
	}

	channel := domain.ChannelInApp
	if hasChannel(tpl.Channels, domain.ChannelSubscribe) {
		if ok, err := s.repo.ConsumeQuota(ctx, s.pool, userID, tpl.Code); err == nil && ok {
			channel = domain.ChannelSubscribe
		}
	}
	if hasChannel(tpl.Channels, domain.ChannelSMS) && channel == domain.ChannelSubscribe {
		channel = domain.ChannelSMS // 资金类优先短信（额度已消耗）
	}
	if channel == domain.ChannelSubscribe && !s.sendSubscribe(ctx, userID, tpl.Code, title, content) {
		// 上游未真正受理时退还本应用侧额度，避免本地计数与微信授权额度漂移。
		_ = s.repo.IncrQuota(ctx, userID, tpl.Code, 1)
		channel = domain.ChannelInApp // 模板未配置/发送失败：回退站内信，不丢通知
	}
	// 单聊/群聊已经由消息 Tab 承载，不再复制到“系统消息”列表；订阅消息仍可触达。
	if e.Topic == "msg.MessageSent.v1" {
		return nil
	}
	return s.repo.InsertNotice(ctx, s.pool, infra.Notice{
		ID: int64(ids.New()), UserID: userID, TemplateCode: tpl.Code,
		Title: title, Content: content, Ref: noticeRef(payload, e.ID), Channel: channel,
	})
}

// RunReminders 生成到期/开始前提醒（每小时 Job；按对象+用户+档位去重）。
// 说明：提醒读取各业务模块的到期表，仅写通知中心，不反向修改业务状态。
func (s *Service) RunReminders(ctx context.Context) error {
	if err := s.remindMembership(ctx); err != nil {
		slog.Warn("notice 会员到期提醒失败", "err", err)
	}
	if err := s.remindCubePlans(ctx); err != nil {
		slog.Warn("notice 猫立方到期提醒失败", "err", err)
	}
	if err := s.remindCircles(ctx); err != nil {
		slog.Warn("notice 圈子到期提醒失败", "err", err)
	}
	if err := s.remindDemands(ctx); err != nil {
		slog.Warn("notice 需求到期提醒失败", "err", err)
	}
	if err := s.remindSessions(ctx); err != nil {
		slog.Warn("notice 活动会议提醒失败", "err", err)
	}
	if err := s.remindTasks(ctx); err != nil {
		slog.Warn("notice 任务逾期提醒失败", "err", err)
	}
	return nil
}

func (s *Service) remindMembership(ctx context.Context) error {
	if s.membership == nil {
		return nil
	}
	list, err := s.membership.ExpiringMembers(ctx, 7*24*time.Hour, 500)
	if err != nil {
		return err
	}
	for _, m := range list {
		days := daysLeft(m.ExpiresAt)
		bucket := "7d"
		if days <= 1 {
			bucket = "1d"
		}
		_ = s.sendReminder(ctx, "membership", m.UserID, m.UserID, bucket, "membership.MemberExpiring.v1", map[string]any{
			"user_id": strconv.FormatInt(m.UserID, 10), "expires_at": m.ExpiresAt.Format("2006-01-02"), "days": strconv.Itoa(days),
		})
	}
	return nil
}

func (s *Service) remindCubePlans(ctx context.Context) error {
	if s.cube == nil {
		return nil
	}
	list, err := s.cube.CubesExpiringPlan(ctx, 7*24*time.Hour, 500)
	if err != nil {
		return err
	}
	for _, c := range list {
		days := daysLeft(c.PlanExpireAt)
		bucket := "7d"
		if days <= 1 {
			bucket = "1d"
		}
		_ = s.sendReminder(ctx, "cube_plan", c.ID, c.LeaderID, bucket, "cube.PlanExpiring.v1", map[string]any{
			"leader_id": strconv.FormatInt(c.LeaderID, 10), "name": c.Name,
			"expires_at": c.PlanExpireAt.Format("2006-01-02"), "days": strconv.Itoa(days),
		})
	}
	return nil
}

func (s *Service) remindCircles(ctx context.Context) error {
	if s.circle == nil {
		return nil
	}
	list, err := s.circle.CirclesEndingSoon(ctx, 7*24*time.Hour, 500)
	if err != nil {
		return err
	}
	for _, c := range list {
		_ = s.sendReminder(ctx, "circle", c.ID, c.OwnerID, "7d", "circle.EndingSoon.v1", map[string]any{
			"owner_id": strconv.FormatInt(c.OwnerID, 10), "name": c.Name,
			"expires_at": c.EndAt.Format("2006-01-02"), "days": strconv.Itoa(daysLeft(c.EndAt)),
		})
	}
	return nil
}

func (s *Service) remindDemands(ctx context.Context) error {
	if s.circle == nil {
		return nil
	}
	list, err := s.circle.DemandsExpiringSoon(ctx, 3*24*time.Hour, 500)
	if err != nil {
		return err
	}
	for _, d := range list {
		_ = s.sendReminder(ctx, "demand", d.ID, d.AuthorID, "3d", "circle.DemandExpiringSoon.v1", map[string]any{
			"author_id": strconv.FormatInt(d.AuthorID, 10), "title": d.Title,
			"expires_at": d.ExpireAt.Format("2006-01-02"), "days": strconv.Itoa(daysLeft(d.ExpireAt)),
		})
	}
	return nil
}

func (s *Service) remindSessions(ctx context.Context) error {
	if s.content == nil {
		return nil
	}
	list, err := s.content.SessionsStartingSoon(ctx, 24*time.Hour, 1000)
	if err != nil {
		return err
	}
	for _, a := range list {
		_ = s.sendReminder(ctx, "session", a.ItemID, a.UserID, "1d", "content.SessionStartingSoon.v1", map[string]any{
			"user_id": strconv.FormatInt(a.UserID, 10), "title": a.Title, "starts_at": a.StartAt.Format("2006-01-02 15:04"),
		})
	}
	return nil
}

func (s *Service) remindTasks(ctx context.Context) error {
	if s.cube == nil {
		return nil
	}
	list, err := s.cube.OverdueTasks(ctx, 500)
	if err != nil {
		return err
	}
	for _, t := range list {
		users := []int64{t.AssigneeID}
		if t.ConfirmUserID != 0 && t.ConfirmUserID != t.AssigneeID {
			users = append(users, t.ConfirmUserID)
		}
		for _, uid := range users {
			_ = s.sendReminder(ctx, "task_overdue", t.ID, uid, "overdue", "cube.TaskOverdue.v1", map[string]any{
				"user_id": strconv.FormatInt(uid, 10), "title": t.Title, "due_at": t.DueAt.Format("2006-01-02 15:04"),
			})
		}
	}
	return nil
}

func (s *Service) sendReminder(ctx context.Context, kind string, refID, userID int64, bucket, code string, payload map[string]any) error {
	var exists int
	_ = s.pool.QueryRow(ctx, `SELECT 1 FROM ntc_reminder_log WHERE kind=$1 AND ref_id=$2 AND user_id=$3 AND bucket=$4`,
		kind, refID, userID, bucket).Scan(&exists)
	if exists == 1 {
		return nil
	}
	tpl, ok := s.template(ctx, code)
	if !ok {
		return nil
	}
	n := infra.Notice{
		ID: int64(ids.New()), UserID: userID, TemplateCode: code,
		Title: domain.Render(tpl.TitleTpl, payload), Content: domain.Render(tpl.ContentTpl, payload),
		Ref: kind + ":" + strconv.FormatInt(refID, 10), Channel: domain.ChannelInApp,
	}
	if err := s.repo.InsertNotice(ctx, s.pool, n); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO ntc_reminder_log (kind,ref_id,user_id,bucket) VALUES ($1,$2,$3,$4)
		ON CONFLICT DO NOTHING`, kind, refID, userID, bucket)
	return err
}

func daysLeft(at time.Time) int {
	d := int(math.Ceil(time.Until(at).Hours() / 24))
	if d < 1 {
		d = 1
	}
	return d
}

// sendSubscribe 发送微信订阅消息；模板未配置/无 openid/上游失败均返回 false 由调用方回退站内信。
func (s *Service) sendSubscribe(ctx context.Context, userID int64, code, title, content string) bool {
	if s.subscribe == nil || s.openID == nil || s.templateID == nil {
		return false
	}
	tid, ok := s.templateID(ctx, code)
	if !ok || tid == "" {
		return false
	}
	openid, err := s.openID(ctx, userID)
	if err != nil || openid == "" {
		return false
	}
	data := map[string]string{
		"thing1": clip(title, 20),
		"thing2": clip(content, 20),
		"time3":  time.Now().Format("2006-01-02 15:04"),
	}
	if err := s.subscribe.SendSubscribeMessage(ctx, openid, tid, data); err != nil {
		slog.Warn("订阅消息发送失败，回退站内信", "template", code, "user", userID, "err", err)
		return false
	}
	return true
}

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

// RunDigest 日结：同圈同日合并为一条（本人不收）。
// noticeRef 站内信落地引用：圈子/猫立方事件指向业务对象，其余保留事件 ID。
func noticeRef(payload map[string]any, eventID string) string {
	if id := nestedID(payload, "circle_id"); id != 0 {
		return "circle:" + itoa(id)
	}
	if id := nestedID(payload, "cube_id"); id != 0 {
		return "cube:" + itoa(id)
	}
	if id := nestedID(payload, "session_id"); id != 0 {
		return "session:" + itoa(id)
	}
	return eventID
}

func (s *Service) RunDigest(ctx context.Context) error {
	idsDue, err := s.repo.DueDigests(ctx, 200)
	if err != nil {
		return err
	}
	for _, circleID := range idsDue {
		count, err := s.repo.DigestCount(ctx, circleID)
		if err != nil || count == 0 {
			continue
		}
		var members []int64
		if s.circle != nil {
			members, _ = s.circle.Members(ctx, circleID)
		}
		var first int64
		for _, uid := range members {
			n := infra.Notice{
				ID: int64(ids.New()), UserID: uid, TemplateCode: "circle.DemandPublished.v1",
				Title: "圈内动态汇总", Content: "你所在的圈子今日有 " + itoa(int64(count)) + " 条新需求",
				Ref: "circle:" + itoa(circleID), Channel: domain.ChannelInApp,
			}
			if err := s.repo.InsertNotice(ctx, s.pool, n); err != nil {
				slog.Warn("notice 日结发送失败", "circle", circleID, "user", uid, "err", err)
				continue
			}
			if first == 0 {
				first = n.ID
			}
		}
		if first != 0 {
			_ = s.repo.MarkDigestSent(ctx, circleID, first)
		}
	}
	return nil
}

// Template 对外模板视图。
type Template struct {
	Code       string   `json:"code"`
	Module     string   `json:"module"`
	TitleTpl   string   `json:"title_tpl"`
	ContentTpl string   `json:"content_tpl"`
	Channels   []string `json:"channels"`
	MergeRule  string   `json:"merge_rule,omitempty"`
	Closeable  bool     `json:"closeable"`
}

// Templates 模板列表（DB 为准；空库先登记默认模板）。
func (s *Service) Templates(ctx context.Context) ([]Template, error) {
	rows, err := s.repo.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if err := s.Register(ctx); err != nil {
			return nil, err
		}
		rows, _ = s.repo.ListTemplates(ctx)
	}
	out := make([]Template, 0, len(rows))
	for _, t := range rows {
		out = append(out, Template{Code: t.Code, Module: t.Module, TitleTpl: t.TitleTpl,
			ContentTpl: t.ContentTpl, Channels: t.Channels, MergeRule: t.MergeRule, Closeable: t.Closeable})
	}
	if len(out) == 0 {
		for _, t := range Templates {
			out = append(out, Template{Code: t.Code, Module: t.Module, TitleTpl: t.TitleTpl,
				ContentTpl: t.ContentTpl, Channels: t.Channels, MergeRule: t.MergeRule, Closeable: t.Closeable})
		}
	}
	return out, nil
}

// UpdateTemplate 后台修改模板（文案/渠道/可关闭）；DB 为准，事件处理即时生效。
func (s *Service) UpdateTemplate(ctx context.Context, code, title, content string, channels []string, closeable bool) error {
	n, err := s.repo.UpdateTemplate(ctx, code, title, content, channels, closeable)
	if err != nil {
		return err
	}
	if n == 0 {
		if err := s.Register(ctx); err != nil {
			return err
		}
		if n, err = s.repo.UpdateTemplate(ctx, code, title, content, channels, closeable); err != nil {
			return err
		}
	}
	if n == 0 {
		return domain.ErrTemplateNotFound
	}
	return nil
}

// ---- 查询与偏好 ----

func (s *Service) List(ctx context.Context, userID int64, unreadOnly bool, limit int) ([]contract.Notice, error) {
	rows, err := s.repo.ListNotices(ctx, userID, unreadOnly, limit)
	if err != nil {
		return nil, err
	}
	out := make([]contract.Notice, 0, len(rows))
	for _, n := range rows {
		out = append(out, contract.Notice{ID: n.ID, TemplateCode: n.TemplateCode, Title: n.Title,
			Content: n.Content, Ref: n.Ref, Channel: n.Channel, IsRead: n.IsRead, ReadAt: n.ReadAt, CreatedAt: n.CreatedAt})
	}
	return out, nil
}

func (s *Service) UnreadCount(ctx context.Context, userID int64) (int, error) {
	return s.repo.UnreadCount(ctx, userID)
}

func (s *Service) MarkRead(ctx context.Context, userID, noticeID int64) error {
	return s.repo.MarkRead(ctx, userID, noticeID)
}

func (s *Service) Preferences(ctx context.Context, userID int64) ([]contract.Preference, error) {
	out := make([]contract.Preference, 0, len(Templates))
	for _, t := range Templates {
		enabled := true
		if t.Closeable {
			if v, err := s.repo.Preference(ctx, userID, t.Code); err == nil {
				enabled = v
			}
		}
		out = append(out, contract.Preference{TemplateCode: t.Code, Enabled: enabled, Closeable: t.Closeable})
	}
	return out, nil
}

// Broadcast 定向公告：向指定用户站内信投递（不可关闭类；管理员代操作，审计由模块层写）。
func (s *Service) Broadcast(ctx context.Context, userIDs []int64, title, content string) (int, error) {
	if len(userIDs) == 0 || title == "" || content == "" {
		return 0, domain.ErrTemplateNotFound
	}
	if len(userIDs) > 500 {
		userIDs = userIDs[:500]
	}
	items := make([]infra.Notice, 0, len(userIDs))
	for _, uid := range userIDs {
		items = append(items, infra.Notice{
			ID: int64(ids.New()), UserID: uid, TemplateCode: "admin.announcement", Title: title, Content: content, Channel: "inapp",
		})
	}
	return s.repo.BatchInsertNotice(ctx, items)
}

func (s *Service) SetPreference(ctx context.Context, userID int64, code string, enabled bool) error {
	tpl, ok := s.template(ctx, code)
	if !ok {
		return domain.ErrTemplateNotFound
	}
	if !tpl.Closeable {
		return nil // 资金/审核类不可关闭
	}
	return s.repo.SetPreference(ctx, userID, code, enabled)
}

func (s *Service) ApplyQuota(ctx context.Context, userID int64, code string, n int) error {
	if _, ok := s.template(ctx, code); !ok {
		return domain.ErrTemplateNotFound
	}
	if n <= 0 || n > 10 {
		n = 1
	}
	return s.repo.IncrQuota(ctx, userID, code, n)
}

// ---- 内部 ----

func (s *Service) template(ctx context.Context, topic string) (domain.Template, bool) {
	if t, err := s.repo.TemplateByEvent(ctx, topic); err == nil {
		return t, true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.templates[topic]
	return t, ok
}

func hasChannel(chs []string, ch string) bool {
	for _, c := range chs {
		if c == ch {
			return true
		}
	}
	return false
}

func nestedID(payload map[string]any, field string) int64 {
	v, ok := payload[field]
	if !ok {
		return 0
	}
	switch t := v.(type) {
	case string:
		var id int64
		for _, c := range strings.TrimSpace(t) {
			if c < '0' || c > '9' {
				return 0
			}
			id = id*10 + int64(c-'0')
		}
		return id
	case float64:
		return int64(t)
	}
	return 0
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

var _ = time.Now
