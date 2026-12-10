// Package domain content 领域规则：状态机 #2、标题校验、会员可见字段过滤（纯函数）。
package domain

import (
	"errors"
	"strings"
	"unicode/utf8"

	"catcube/internal/kernel/statemachine"
)

// 领域错误（映射到错误码 11xxxx）。
var (
	// ErrContentRejected 发布内容未通过机器检测（V2.6：发布时直接拦截）
	ErrContentRejected = errors.New("内容未通过自动检测，请修改后重新发布")

	// ErrPublishQuota 今日平台发布已达上限（V2.6 配额）
	ErrPublishQuota  = errors.New("今日发布已达上限，可明天再试或升级会员")
	ErrNotFound      = errors.New("content: 内容不存在")
	ErrForbidden     = errors.New("content: 无权操作该内容")
	ErrInvalidState  = errors.New("content: 当前状态不可操作")
	ErrTitleRequired = errors.New("content: 标题必填")
	ErrTitleTooLong  = errors.New("content: 标题超长（≤50字）")
	// ErrNotOnboarded 发布前需完成身份核验（入驻）
	ErrNotOnboarded  = errors.New("请先完成身份核验（入驻）后再发布")
	ErrNotRealname   = errors.New("content: 发布需先完成实名认证")
	ErrRestricted    = errors.New("content: 账号处于限制期，禁止发布")
	ErrKindUnknown   = errors.New("content: 未知内容类型")
	ErrNotSignupable = errors.New("content: 该内容不支持报名")
	ErrSignupFull    = errors.New("content: 报名人数已满")
	ErrSignupClosed  = errors.New("content: 报名已截止")
	ErrInvalidTime   = errors.New("content: 结束时间不能早于开始时间")
	ErrInvalidCount  = errors.New("content: 已报名人数不能为负或超过人数上限")
	// ErrInvalidAmount 预算金额非法（负数/超上限/小数位过多/非数字）。
	ErrInvalidAmount = errors.New("content: 预算金额需为 0~1000000 之间的数字，最多 2 位小数")
	// ErrInvalidBudget 预算文案非法（超长或含负号）。
	ErrInvalidBudget = errors.New("content: 预算说明超长（≤40字）或含非法字符")
	// ErrInvalidPhone 联系电话非法。
	ErrInvalidPhone = errors.New("content: 联系电话需为 11 位手机号")
)

// 状态机 #2 状态。
const (
	StateReviewing = "reviewing"  // 审核中
	StatePublished = "published"  // 展示中
	StateTakenDown = "taken_down" // 已下架
)

// 状态机 #2 事件。
const (
	EventPublish  = "publish"
	EventReject   = "reject"
	EventTakeDown = "takedown"
	EventClose    = "close"
	// EventRevise 本人修改已发布内容：回到审核中，审核通过后重新展示。
	EventRevise = "revise"
)

// Machine 状态机 #2：审核中→展示中→已下架；已下架为终态（不可自行恢复，可申诉）。
var Machine = statemachine.Def{
	Name:     "content.item",
	States:   []string{StateReviewing, StatePublished, StateTakenDown},
	Terminal: []string{StateTakenDown},
	Transitions: []statemachine.Transition{
		{From: StateReviewing, Event: EventPublish, To: StatePublished, Actor: "system"},
		{From: StateReviewing, Event: EventReject, To: StateTakenDown, Actor: "system"},
		{From: StatePublished, Event: EventTakeDown, To: StateTakenDown, Actor: "*"},
		{From: StatePublished, Event: EventClose, To: StateTakenDown, Actor: "*"},
		{From: StatePublished, Event: EventRevise, To: StateReviewing, Actor: "user"},
	},
}

// ValidTitle 标题 ≤50 字且非空。
func ValidTitle(s string) error {
	t := strings.TrimSpace(s)
	if t == "" {
		return ErrTitleRequired
	}
	if utf8.RuneCountInString(t) > 50 {
		return ErrTitleTooLong
	}
	return nil
}

// FilterMember 非会员时移除会员可见字段；返回过滤后字段、被隐藏字段与解锁 Reason。
func FilterMember(fields map[string]any, memberFields []string, isMember bool) (map[string]any, []string, string) {
	if isMember {
		return fields, nil, ""
	}
	out := make(map[string]any, len(fields))
	for k, v := range fields {
		out[k] = v
	}
	var hidden []string
	for _, k := range memberFields {
		if _, ok := out[k]; ok {
			delete(out, k)
			hidden = append(hidden, k)
		}
	}
	reason := ""
	if len(hidden) > 0 {
		reason = "开通会员后可查看核心优势与联系方式"
	}
	return out, hidden, reason
}
