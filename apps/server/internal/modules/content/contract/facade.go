// Package contract content 对外契约：四类内容发布、查询、下架。
package contract

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	dictcontract "catcube/internal/shared/dict/contract"
)

// 内容类型（ContentKind）。
const (
	KindProject = "project"
	KindProduct = "product"
	KindMeeting = "meeting"
	KindEvent   = "event"
)

// 内容状态（状态机 #2：审核中→展示中→已下架）。
const (
	StatusReviewing int16 = 0 // 审核中
	StatusPublished int16 = 1 // 展示中
	StatusTakenDown int16 = 2 // 已下架
)

// OwnerRef 发布人引用。
type OwnerRef struct {
	Type string `json:"type"` // user/org
	ID   int64  `json:"id,string"`
}

// CardMeta 列表卡片投影（批量查询用）：只含列表渲染必需的两项。
type CardMeta struct {
	OwnerID     int64 `json:"owner_id,string"`
	CoverFileID int64 `json:"cover_file_id,string,omitempty"`
}

// Brief 内容摘要（跨模块只读引用用：标题/类型/发布人）。
type Brief struct {
	ID      int64  `json:"id,string"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	OwnerID int64  `json:"owner_id,string"`
}

// Item 内容信封 + 类型字段。
type Item struct {
	ID          int64               `json:"id,string"`
	Kind        string              `json:"kind"`
	OwnerRef    OwnerRef            `json:"owner_ref"`
	OwnerName   string              `json:"owner_name,omitempty"`
	OwnerPhone  string              `json:"owner_phone,omitempty"`
	Title       string              `json:"title"`
	Summary     string              `json:"summary,omitempty"`
	CoverFileID int64               `json:"cover_file_id,string,omitempty"`
	RegionCode  string              `json:"region_code,omitempty"`
	TagSet      dictcontract.TagSet `json:"tagset"`
	Status      int16               `json:"status"`
	// HasContact 是否配置了合作联系电话（明文不下发，会员经 /aggregate/contact 揭示）。
	HasContact    bool           `json:"has_contact,omitempty"`
	PendingAction string         `json:"pending_action,omitempty"`
	RejectReason  string         `json:"reject_reason,omitempty"`
	PublishedAt   *time.Time     `json:"published_at,omitempty"`
	CreatedAt     *time.Time     `json:"created_at,omitempty"`
	Fields        map[string]any `json:"fields"`
	MemberGate    []string       `json:"member_gate,omitempty"` // 因非会员被隐藏的字段
	UnlockReason  string         `json:"unlock_reason,omitempty"`
}

// PublishInput 发布入参（创建草稿；Fields 按 kind 字段 schema 校验）。
type PublishInput struct {
	Kind        string              `json:"kind"`
	Title       string              `json:"title"`
	CoverFileID int64               `json:"cover_file_id"`
	RegionCode  string              `json:"region_code"`
	TagSet      dictcontract.TagSet `json:"tagset"`
	OrgRef      int64               `json:"org_ref"`
	Fields      map[string]any      `json:"fields"`
}

// UnmarshalJSON 兼容小程序把 file_id 序列化为字符串、后台/测试传数字两种形式。
func (in *PublishInput) UnmarshalJSON(raw []byte) error {
	var body struct {
		Kind        string              `json:"kind"`
		Title       string              `json:"title"`
		CoverFileID json.RawMessage     `json:"cover_file_id"`
		RegionCode  string              `json:"region_code"`
		TagSet      dictcontract.TagSet `json:"tagset"`
		OrgRef      int64               `json:"org_ref"`
		Fields      map[string]any      `json:"fields"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	in.Kind, in.Title, in.RegionCode, in.TagSet, in.OrgRef, in.Fields = body.Kind, body.Title, body.RegionCode, body.TagSet, body.OrgRef, body.Fields
	in.CoverFileID = 0
	if v := strings.TrimSpace(string(body.CoverFileID)); v != "" && v != "null" {
		v = strings.Trim(v, `"`)
		if v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return err
			}
			in.CoverFileID = id
		}
	}
	return nil
}

// SignupState 当前用户报名状态（活动/会议）。
type SignupState struct {
	SignedUp bool `json:"signed_up"`
	Count    int  `json:"count"`
	Limit    int  `json:"limit"`
}

// SignupItem 我的活动：报名记录 + 内容摘要。
type SignupItem struct {
	Item       Item      `json:"item"`
	SignedUpAt time.Time `json:"signed_up_at"`
}

// SignupUser 报名名单行（主办方查看）。
type SignupUser struct {
	UserID       int64     `json:"user_id,string"`
	Nickname     string    `json:"nickname,omitempty"`
	AvatarFileID int64     `json:"avatar_file_id,string,omitempty"`
	SignedUpAt   time.Time `json:"signed_up_at"`
}

// Facade content 对外接口。
type Facade interface {
	// SessionsStartingSoon 即将开始的会议/活动及其报名人（通知扫描用；避免跨模块直查 cnt_ 表）。
	SessionsStartingSoon(ctx context.Context, within time.Duration, limit int) ([]SessionAttendee, error)
	// Briefs 批量取内容摘要（标题/类型/发布人），供其他模块列表展示，避免直查 cnt_item。
	Briefs(ctx context.Context, ids []int64) (map[int64]Brief, error)
	Publish(ctx context.Context, userID int64, in PublishInput) (Item, error)
	// Update 本人修改内容（审核中/展示中）；已展示的修改会回到审核中。
	Update(ctx context.Context, userID, itemID int64, in PublishInput) (Item, error)
	Submit(ctx context.Context, userID, itemID int64) (Item, error)
	Get(ctx context.Context, viewerID, itemID int64) (Item, error)
	// ContactPhone 读取内容的合作联系电话（解密后返回；仅供会员揭示流程调用并需审计）。
	ContactPhone(ctx context.Context, itemID int64) (string, error)
	// CardMetasOf 批量取列表卡片投影（发布人 / 封面）。
	// 仅返回展示中的内容；缺失的 id 不出现在结果中（调用方按"取不到"处理）。
	// 用于 BFF 首屏/列表聚合，避免逐条 Get 造成 N+1。
	CardMetasOf(ctx context.Context, itemIDs []int64) (map[int64]CardMeta, error)
	ListByOwner(ctx context.Context, ownerID int64, kind string) ([]Item, error)
	Close(ctx context.Context, userID, itemID int64) (Item, error)
	// CreateFromCube 由猫立方引入的项目创建平台草稿（只带标题+正文；字段可在平台补全）。
	CreateFromCube(ctx context.Context, ownerID int64, title, body string) (int64, error)
	// Signup 报名活动/会议；重复报名幂等。
	Signup(ctx context.Context, userID, itemID int64) (SignupState, error)
	// CancelSignup 取消报名；未报名幂等。
	CancelSignup(ctx context.Context, userID, itemID int64) (SignupState, error)
	// SignupState 查询当前用户报名状态。
	SignupState(ctx context.Context, userID, itemID int64) (SignupState, error)
	// ListSignups 我的活动（当前用户已报名的活动/会议）。
	ListSignups(ctx context.Context, userID int64) ([]SignupItem, error)
	// ListSignupUsers 主办方查看报名名单。
	ListSignupUsers(ctx context.Context, ownerID, itemID int64) ([]SignupUser, error)
}

// SessionAttendee 即将开始的会议/活动 × 报名人（通知模块扫描用）。
type SessionAttendee struct {
	ItemID  int64     `json:"item_id,string"`
	Title   string    `json:"title"`
	StartAt time.Time `json:"start_at"`
	UserID  int64     `json:"user_id,string"`
}
