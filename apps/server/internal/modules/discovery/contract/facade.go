// Package contract discovery 对外契约（只读投影）：卡片流、搜索、匹配解释。
package contract

import "context"

// Reason 推荐理由。
type Reason struct {
	Dimension string `json:"dimension"`
	Text      string `json:"text"`
}

// OwnerOrg 个人发布者的组织与职务（个人组织认证采集；已认证/未认证分色）。
type OwnerOrg struct {
	ID       int64  `json:"id,string,omitempty"`
	OrgName  string `json:"org_name"`
	Position string `json:"position"`
	Verified bool   `json:"verified"`
}

// Card 卡片（广场流/搜索结果项）。
type Card struct {
	Ref              string         `json:"ref"`
	Type             string         `json:"type"`
	Title            string         `json:"title"`
	Summary          string         `json:"summary,omitempty"`
	Meta             map[string]any `json:"meta,omitempty"`
	Industry         []string       `json:"industry,omitempty"`
	OwnerName        string         `json:"owner_name,omitempty"`
	OwnerID          string         `json:"owner_id,omitempty"`
	OwnerOrg         string         `json:"owner_org,omitempty"`
	OwnerSub         string         `json:"owner_sub,omitempty"`
	OwnerExtra       string         `json:"owner_extra,omitempty"`
	OwnerAssociation string         `json:"owner_association,omitempty"`
	OwnerIdentity    string         `json:"owner_identity,omitempty"`
	OwnerAdvantage   string         `json:"owner_advantage,omitempty"`
	// OwnerOrgs 个人组织信息（个人组织认证：多条，按名片排序；已认证/未认证）
	OwnerOrgs []OwnerOrg `json:"owner_orgs,omitempty"`
	// Visibility 名片字段级展示开关（仅 BFF 内部判定用，不下发）
	Visibility  map[string]bool `json:"-"`
	Avatar      string          `json:"avatar,omitempty"`
	Cover       string          `json:"cover,omitempty"`
	Images      []string        `json:"images,omitempty"`
	PublishedAt string          `json:"published_at,omitempty"`
	Region      string          `json:"region,omitempty"`
	Score       float64         `json:"score"`
	MemberLevel int16           `json:"member_level"`
	Verified    bool            `json:"verified"`
	// Realname 是否已实名（小字“已实名”，不作为认证重点）
	Realname   bool     `json:"realname,omitempty"`
	CertLabels []string `json:"cert_labels,omitempty"`
	// CertMarks 已通过认证的展示内容（由认证类型定义驱动，如「个人认证：身份：… · 行业：…」）
	CertMarks []string `json:"cert_marks,omitempty"`
	Need      []string `json:"need,omitempty"`
	Offer     []string `json:"offer,omitempty"`
	Reason    []Reason `json:"reason,omitempty"`
}

// SearchQuery 搜索条件（关键词与标签相互独立）。
type SearchQuery struct {
	Keyword  string   `json:"keyword"`
	Type     string   `json:"type"`
	Region   string   `json:"region"`
	Industry []string `json:"industry"`
	Need     []string `json:"need"`
	Offer    []string `json:"offer"`
	Limit    int      `json:"limit"`
	Cursor   string   `json:"cursor,omitempty"`
}

// Explain 匹配解释。
type Explain struct {
	Ref    string   `json:"ref"`
	Score  float64  `json:"score"`
	Reason []Reason `json:"reason"`
}

// Facade discovery 对外接口（只读）。
type Facade interface {
	// Feed 匹配卡片流（读预计算候选；offset 用于「换一批」）。
	Feed(ctx context.Context, userID int64, limit, offset int) ([]Card, error)
	// Recommended 广场「为你推荐」：候选与公开内容混排（首屏固定一批）。
	Recommended(ctx context.Context, userID int64, limit int) ([]Card, error)
	// FeedFiltered 按内容类型过滤的匹配卡片流；type 为空等同 Feed。
	FeedFiltered(ctx context.Context, userID int64, typ string, limit, offset int) ([]Card, error)
	// PublicFeed 游客/公开广场：无需登录，只读公开投影，按活跃时间倒序。
	PublicFeed(ctx context.Context, typ string, limit, offset int) ([]Card, error)
	// Search 六类内容检索。
	Search(ctx context.Context, q SearchQuery) ([]Card, error)
	// SearchPage 搜索 keyset 分页；next 为空表示没有更多。
	SearchPage(ctx context.Context, q SearchQuery) ([]Card, string, error)
	// ListObjects 统一对象列表（obj_object 投影视图）。
	ListObjects(ctx context.Context, typ string, limit, offset int) ([]Card, error)
	// Explain 某候选的匹配解释（规则模板生成）。
	Explain(ctx context.Context, userID int64, ref string) (Explain, error)
}
