// Package contract trust 对外契约：内容安全审核、举报、限制、审核队列。
package contract

import "context"

// 审核任务来源。
const (
	SourceMachine  int16 = 1 // 机器命中
	SourceReport   int16 = 2 // 举报
	SourceCert     int16 = 3 // 认证材料
	SourceProduct  int16 = 4 // 产品入库
	SourceHighRisk int16 = 5 // 高风险类目抽检
)

// ReviewTask 审核任务（统一队列）。
type ReviewTask struct {
	ID           int64  `json:"id,string"`
	Source       int16  `json:"source"`
	SubjectType  string `json:"subject_type"`
	SubjectID    int64  `json:"subject_id,string"`
	SubjectTitle string `json:"subject_title,omitempty"`
	RiskLevel    int16  `json:"risk_level"`
	Status       int16  `json:"status"` // 0待审/1通过/2驳回/3已关闭
	Reason       string `json:"reason,omitempty"`
	SLAOverdue   bool   `json:"sla_overdue"`
}

// ReviewDetail 审核任务详情（对象素材 + 归属人）。
type ReviewDetail struct {
	Task         ReviewTask `json:"task"`
	Text         string     `json:"text,omitempty"`
	ImageFileIDs []string   `json:"image_file_ids,omitempty"`
	OwnerID      int64      `json:"owner_id,string,omitempty"`
}

// Verdict 复核结论。
type Verdict struct {
	TaskID      int64  `json:"task_id,string"`
	SubjectType string `json:"subject_type"`
	SubjectID   int64  `json:"subject_id,string"`
	UserID      int64  `json:"user_id,string"`
	Points      int    `json:"points"`
	Total       int    `json:"total"`
	Restricted  bool   `json:"restricted"`
}

// SLAMetric 审核队列指标。
type SLAMetric struct {
	Pending          int `json:"pending"`
	Overdue          int `json:"overdue"`
	AvgReviewSeconds int `json:"avg_review_seconds"`
}

// Outcome 审核结论（Pending=机检不可用，保持「审核中」等重试，不放行）。
type Outcome int

const (
	OutcomeRejected Outcome = 0
	OutcomePassed   Outcome = 1
	OutcomePending  Outcome = 2
)

// Facade trust 对外接口。
type Facade interface {
	// SubmitReview 提交审核（敏感词前置 + 文本同步机检）；结论经事件对外。
	// 返回 pass=false 含「驳回」与「机检不可用待重试」两种；需区分时用 Review。
	SubmitReview(ctx context.Context, subjectType string, subjectID int64, text string, imageIDs []string) (pass bool, err error)
	// Review 同 SubmitReview，但返回明确结论（Pending=机检不可用，调用方应保持「审核中」）。
	Review(ctx context.Context, subjectType string, subjectID int64, text string, imageIDs []string) (Outcome, error)
	// Report 用户举报（入人工复核队列，24h SLA）。
	Report(ctx context.Context, reporterID int64, targetRef, reasonCode, detail string) error
	// Restrict 限制/封禁。
	Restrict(ctx context.Context, userID int64, days int, reason string) error
	// IsRestricted 是否被限制发布（能力提供者）。
	IsRestricted(ctx context.Context, userID int64) (bool, error)
	// ResolveReview 后台复核结论（confirmed=true 属实：驳回对象 + 记分 + 必要时限制）。
	ResolveReview(ctx context.Context, taskID, reviewerID int64, confirmed bool, reason string) (Verdict, error)
	// ReviewQueue 待审队列（按 SLA 到期排序）。
	ReviewQueue(ctx context.Context, limit int) ([]ReviewTask, error)
	// ReviewDetail 审核任务详情（任务 + 对象文本/图片 + 归属人）。
	ReviewDetail(ctx context.Context, taskID int64) (ReviewDetail, error)
	// ViolationPoints 累计违规分。
	ViolationPoints(ctx context.Context, userID int64) (int, error)
	// SLAMetrics 队列指标。
	SLAMetrics(ctx context.Context) (SLAMetric, error)
}

// Suggestion 审核辅助建议（AI 预分类/摘要；仅只读展示，不自动裁决）。
type Suggestion struct {
	Available bool   `json:"available"`
	Category  string `json:"category,omitempty"`
	Risk      int    `json:"risk,omitempty"`
	Summary   string `json:"summary,omitempty"`
}

// Suggester 审核辅助提供者（由 ai 模块经装配根注入；未启用时返回 Available=false）。
type Suggester interface {
	Suggest(ctx context.Context, operatorID int64, subjectType string, subjectID int64, text string) Suggestion
}

// ReviewSubjectProvider 审核对象提供者开口（扩展点 #1）：
// 由 content/msg/circle/profile/verify 注册「怎么取文字/图片、归属人是谁、结论怎么落回」。
type ReviewSubjectProvider interface {
	SubjectType() string
	// Extract 取审核素材（文字/图片）。
	Extract(ctx context.Context, subjectID int64) (text string, imageIDs []string, err error)
	// OwnerOf 归属人（用于违规记分/限制对象）。
	OwnerOf(ctx context.Context, subjectID int64) (userID int64, err error)
	// ApplyVerdict 审核结论落回（pass=true 通过）。
	ApplyVerdict(ctx context.Context, subjectID int64, pass bool, reason string) error
}

// ReportReason 举报原因枚举（机器可读 code）。
type ReportReason struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// ReportReasons 举报原因清单。
var ReportReasons = []ReportReason{
	{Code: "spam", Label: "垃圾广告"},
	{Code: "fraud", Label: "诈骗信息"},
	{Code: "porn", Label: "色情低俗"},
	{Code: "abuse", Label: "辱骂骚扰"},
	{Code: "infringe", Label: "侵权盗用"},
	{Code: "other", Label: "其他"},
}

// ValidReportReason 校验举报原因。
func ValidReportReason(code string) bool {
	for _, r := range ReportReasons {
		if r.Code == code {
			return true
		}
	}
	return false
}
