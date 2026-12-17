// Package contract circle 对外契约：圈子摘要/角色与圈内发布。
package contract

import (
	"context"
	"time"
)

// 圈子状态（状态机 #10）。
const (
	CircleActive    int16 = 0
	CircleEnded     int16 = 1
	CircleDissolved int16 = 2
	CircleBanned    int16 = 3
	CircleArchived  int16 = 4
)

// 圈类型。
const (
	// V2.6：圈子不再有时效，按规模分两层
	TypeSmall int16 = 1 // 小猫圈（1 个 · 10 人 · 不可挂载）
	TypeBig   int16 = 2 // 大猫圈（VIP 5 / SVIP 10 · 50/200 人 · 可挂载）
)

// 成员加入途径。
const (
	ViaApply  int16 = 1
	ViaInvite int16 = 2
	ViaOrg    int16 = 3
	ViaEvent  int16 = 4
)

// 入圈申请状态。
const (
	ApplyNone     int16 = 0
	ApplyPending  int16 = 1
	ApplyApproved int16 = 2
	ApplyRejected int16 = 3
)

// 圈内需求状态（状态机 #11）。
const (
	DemandValid   int16 = 0
	DemandExpired int16 = 1
	DemandDeleted int16 = 2
)

// CircleBrief 圈子摘要。
type CircleBrief struct {
	ID          int64      `json:"id,string"`
	Name        string     `json:"name"`
	Type        int16      `json:"type"`
	Status      int16      `json:"status"`
	OwnerUserID int64      `json:"owner_user_id,string"`
	MemberCount int        `json:"member_count"`
	EndAt       *time.Time `json:"end_at,omitempty"`
	MyRole      int16      `json:"my_role,omitempty"`      // 0非成员/1圈主/2成员（我的圈子列表）
	ApplyStatus int16      `json:"apply_status,omitempty"` // 1待审核（申请中）
}

// CircleDetail 圈子详情。
type CircleDetail struct {
	CircleBrief
	Intro         string   `json:"intro,omitempty"`
	CoverFileID   int64    `json:"cover_file_id,string,omitempty"`
	RegionCode    string   `json:"region_code,omitempty"`
	IndustryCodes []string `json:"industry_codes"`
	Announcement  string   `json:"announcement,omitempty"` // 自定义圈公告；空字符串表示默认欢迎语（仅成员可见）
	MyRole        int16    `json:"my_role"`                // 0非成员/1圈主/2成员
	Joined        bool     `json:"joined"`
	Recommendable bool     `json:"recommendable"` // 新圈 7 天内不进推荐流
	ApplyStatus   int16    `json:"apply_status"`  // 0未申请/1审核中/2已通过/3已拒绝
	ApplyReason   string   `json:"apply_reason,omitempty"`
}

// DiscoverFilter 圈子发现筛选。
type DiscoverFilter struct {
	Q      string
	Region string
	Type   int16
	Sort   string // recommend/new
	Limit  int
	Offset int
}

// CircleDiscoverItem 圈子发现卡片。
type CircleDiscoverItem struct {
	CircleBrief
	Intro       string    `json:"intro,omitempty"`
	RegionCode  string    `json:"region_code,omitempty"`
	OwnerName   string    `json:"owner_name,omitempty"`
	Joined      bool      `json:"joined"`
	ApplyStatus int16     `json:"apply_status"`
	CreatedAt   time.Time `json:"created_at"`
}

// CircleMember 圈子成员展示项。
type CircleMember struct {
	UserID    int64     `json:"user_id,string"`
	Nickname  string    `json:"nickname"`
	Role      int16     `json:"role"` // 1圈主/2成员
	JoinedVia int16     `json:"joined_via,omitempty"`
	JoinedAt  time.Time `json:"joined_at"`
}

// CircleFeed 圈内动态/公告。
type CircleFeed struct {
	ID           int64     `json:"id,string"`
	CircleID     int64     `json:"circle_id,string"`
	AuthorID     int64     `json:"author_id,string"`
	AuthorName   string    `json:"author_name,omitempty"`
	Text         string    `json:"text"`
	ImageFileIDs []int64   `json:"image_file_ids"`
	CreatedAt    time.Time `json:"created_at"`
}

// CircleApplication 入圈申请。
type CircleApplication struct {
	ID          int64     `json:"id,string"`
	CircleID    int64     `json:"circle_id,string"`
	ApplicantID int64     `json:"applicant_id,string"`
	Nickname    string    `json:"nickname,omitempty"`
	Status      int16     `json:"status"`
	Reason      string    `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Demand 圈内需求。
type Demand struct {
	ID            int64     `json:"id,string"`
	CircleID      int64     `json:"circle_id,string"`
	AuthorID      int64     `json:"author_id,string"`
	AuthorName    string    `json:"author_name,omitempty"`
	Title         string    `json:"title"`
	Content       string    `json:"content"`
	DemandType    string    `json:"demand_type,omitempty"`
	RegionCode    string    `json:"region_code,omitempty"`
	IndustryCodes []string  `json:"industry_codes"`
	ExpireAt      time.Time `json:"expire_at"`
	Scope         int16     `json:"scope"` // 1仅本圈/2全平台
	Status        int16     `json:"status"`
	ContactPhone  string    `json:"contact_phone,omitempty"` // 会员可见
	TransferRef   string    `json:"transfer_ref,omitempty"`  // 已转入猫立方办的项目引用
	CreatedAt     time.Time `json:"created_at"`
}

// CreateInput 建圈入参。
type CreateInput struct {
	Name          string
	Intro         string
	CoverFileID   int64
	RegionCode    string
	IndustryCodes []string
	Type          int16
	DurationDays  int
	OrgID         int64
	SourceRef     string // 活动/会议自动建圈来源（content.<kind>:<id>）
	Auto          bool   // 内容自动建圈：普通用户按 30 天临时圈处理
}

// DemandInput 发布需求入参。
type DemandInput struct {
	Title         string
	Content       string
	DemandType    string
	RegionCode    string
	IndustryCodes []string
	Days          int
	Scope         int16
	ContactPhone  string
}

// Facade circle 对外接口。
type Facade interface {
	// CirclesEndingSoon 窗口内结束的圈子（通知扫描用；避免跨模块直查 cir_circle）。
	CirclesEndingSoon(ctx context.Context, within time.Duration, limit int) ([]ExpiringCircle, error)
	// DemandsExpiringSoon 窗口内过期的需求（通知扫描用；避免跨模块直查 cir_demand）。
	DemandsExpiringSoon(ctx context.Context, within time.Duration, limit int) ([]ExpiringDemand, error)
	Brief(ctx context.Context, circleID int64) (CircleBrief, error)
	RoleOf(ctx context.Context, circleID, userID int64) (int16, error)
	IsMember(ctx context.Context, circleID, userID int64) (bool, error)
	ListMine(ctx context.Context, userID int64) ([]CircleBrief, error)
	Detail(ctx context.Context, viewerID, circleID int64) (CircleDetail, error)
	Create(ctx context.Context, userID int64, in CreateInput) (CircleBrief, error)
	CreateFromContent(ctx context.Context, userID, itemID int64) (CircleBrief, error)
	Apply(ctx context.Context, circleID, userID int64) error
	ApproveApply(ctx context.Context, circleID, ownerID, applicantID int64) error
	InviteCode(ctx context.Context, circleID, userID int64) (string, time.Time, error)
	JoinByInvite(ctx context.Context, userID int64, code string) (CircleBrief, error)
	Members(ctx context.Context, circleID int64) ([]int64, error)
	Dissolve(ctx context.Context, circleID, userID int64) error
	ConvertToPermanent(ctx context.Context, circleID, userID int64) error
	EndDue(ctx context.Context) error

	// 圈内发布与挂载（§6）
	PublishDemand(ctx context.Context, circleID, userID int64, in DemandInput) (Demand, error)
	ListDemands(ctx context.Context, circleID, viewerID int64, limit int) ([]Demand, error)
	RenewDemand(ctx context.Context, demandID, userID int64) error
	PublishFeed(ctx context.Context, circleID, userID int64, text string, imageFileIDs []int64) (int64, error)
	ExpireDemands(ctx context.Context) error

	// 挂载与到猫立方里办（§6.6/6.7）
	Mount(ctx context.Context, circleID, userID int64, itemRef string) (Mount, bool, error)
	ListMounts(ctx context.Context, circleID, viewerID int64) ([]Mount, error)
	ListMyMounts(ctx context.Context, itemRef string, userID int64) ([]Mount, error)
	ListAppliedMounts(ctx context.Context, userID int64) ([]Mount, error)
	WithdrawMount(ctx context.Context, mountID, userID int64) error
	ListPendingMounts(ctx context.Context, ownerID int64) ([]Mount, error)
	DecideMount(ctx context.Context, mountID, userID int64, approve bool) error
	ToCube(ctx context.Context, circleID, demandID, cubeID, userID int64) (int64, error)
	// ContentMounted 内容是否已挂载到该圈（分享归属校验，防伪造「来自 XX 圈」）。
	ContentMounted(ctx context.Context, circleID int64, itemRef string) (bool, error)

	// 发现、动态与申请审核（小程序闭环）。
	Discover(ctx context.Context, viewerID int64, f DiscoverFilter) ([]CircleDiscoverItem, string, error)
	MemberItems(ctx context.Context, circleID, viewerID int64) ([]CircleMember, error)
	ListFeeds(ctx context.Context, circleID, viewerID int64, limit int) ([]CircleFeed, error)
	DeleteFeed(ctx context.Context, circleID, feedID, userID int64) error
	ListApplications(ctx context.Context, circleID, ownerID int64, status int16) ([]CircleApplication, error)
	DecideApplication(ctx context.Context, circleID, ownerID, applicantID int64, approve bool, reason string) error
}

// Mount 挂载记录。
type Mount struct {
	ID             int64     `json:"id,string"`
	CircleID       int64     `json:"circle_id,string"`
	ItemRef        string    `json:"item_ref"`
	MountedBy      int64     `json:"mounted_by,string"`
	MountType      int16     `json:"mount_type"`      // 1本人/2申请挂载
	ApprovalStatus int16     `json:"approval_status"` // 0待确认/1已同意/2已拒绝
	Status         int16     `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	// 以下为列表展示增强字段（由 content 解析，失败时为空）。
	Title       string `json:"title,omitempty"`
	Kind        string `json:"kind,omitempty"`
	StartAt     string `json:"start_at,omitempty"`
	Location    string `json:"location,omitempty"`
	CanDecide   bool   `json:"can_decide,omitempty"`   // 当前查看者是否为待确认内容的所有者
	CanWithdraw bool   `json:"can_withdraw,omitempty"` // 当前查看者是否可取消该挂载
	CircleName  string `json:"circle_name,omitempty"`  // 待确认中心/我的挂载展示圈子名称
}

// ExpiringCircle 即将结束的圈子（通知模块扫描用）。
type ExpiringCircle struct {
	ID      int64     `json:"id,string"`
	Name    string    `json:"name"`
	OwnerID int64     `json:"owner_id,string"`
	EndAt   time.Time `json:"end_at"`
}

// ExpiringDemand 即将过期的需求（通知模块扫描用）。
type ExpiringDemand struct {
	ID       int64     `json:"id,string"`
	AuthorID int64     `json:"author_id,string"`
	Title    string    `json:"title"`
	ExpireAt time.Time `json:"expire_at"`
}
