// Package contract circle 领域事件（附录 C）。
package contract

import (
	"encoding/json"
	"time"

	"catcube/internal/kernel/eventbus"
)

// 事件 Topic。
const (
	EventCircleCreated   = "circle.CircleCreated.v1"
	EventCircleEnded     = "circle.CircleEnded.v1"
	EventCircleDissolved = "circle.CircleDissolved.v1"
	EventMemberJoined    = "circle.MemberJoined.v1"
	// EventMemberLeft 成员退出或被圈主移出（载荷 MemberPayload，Reason 区分原因）。
	EventMemberLeft      = "circle.MemberLeft.v1"
	EventJoinApplied     = "circle.JoinApplied.v1"
	EventJoinApproved    = "circle.JoinApproved.v1"
	EventJoinRejected    = "circle.JoinRejected.v1"
	EventDemandPublished = "circle.DemandPublished.v1"
	EventDemandExpired   = "circle.DemandExpired.v1"
	EventFeedPublished   = "circle.FeedPublished.v1"
)

// CirclePayload 圈子事件载荷。
type CirclePayload struct {
	CircleID int64  `json:"circle_id,string"`
	Name     string `json:"name,omitempty"`
	OwnerID  int64  `json:"owner_id,string,omitempty"`
	UserID   int64  `json:"user_id,string,omitempty"`
}

// MemberPayload 成员事件载荷。
type MemberPayload struct {
	CircleID int64 `json:"circle_id,string"`
	UserID   int64 `json:"user_id,string"`
	Via      int16 `json:"via,omitempty"`
	// Reason 离开原因：left=本人退出 / removed=圈主移出（仅 MemberLeft 使用）。
	Reason string `json:"reason,omitempty"`
	// CircleName 圈子名称（通知文案用）；OwnerID 圈主（通知收件人）
	CircleName string `json:"circle_name,omitempty"`
	OwnerID    int64  `json:"owner_id,string,omitempty"`
}

// NewMemberLeft 成员退出/被移出事件。
func NewMemberLeft(id string, p MemberPayload) eventbus.Event {
	return newEvent(id, EventMemberLeft, p)
}

// ApplyPayload 入圈申请事件载荷。
type ApplyPayload struct {
	CircleID int64  `json:"circle_id,string"`
	Name     string `json:"name,omitempty"`
	UserID   int64  `json:"user_id,string"`
	OwnerID  int64  `json:"owner_id,string,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// DemandPayload 需求事件载荷。
type DemandPayload struct {
	CircleID int64  `json:"circle_id,string"`
	DemandID int64  `json:"demand_id,string"`
	AuthorID int64  `json:"author_id,string"`
	Title    string `json:"title,omitempty"`
	Scope    int16  `json:"scope,omitempty"`
}

// FeedPayload 圈内动态/公告事件载荷（按成员逐条发送站内信）。
type FeedPayload struct {
	CircleID   int64  `json:"circle_id,string"`
	FeedID     int64  `json:"feed_id,string"`
	AuthorID   int64  `json:"author_id,string"`
	UserID     int64  `json:"user_id,string"`
	CircleName string `json:"circle_name,omitempty"`
	Title      string `json:"title,omitempty"`
	Announce   bool   `json:"announce"`
}

func newEvent(id, topic string, p any) eventbus.Event {
	payload, _ := json.Marshal(p)
	return eventbus.Event{ID: id, Topic: topic, OccurredAt: time.Now().UTC(), SpaceID: 1, Payload: payload}
}

func NewCircleCreated(id string, p CirclePayload) eventbus.Event {
	return newEvent(id, EventCircleCreated, p)
}
func NewCircleEnded(id string, p CirclePayload) eventbus.Event {
	return newEvent(id, EventCircleEnded, p)
}
func NewCircleDissolved(id string, p CirclePayload) eventbus.Event {
	return newEvent(id, EventCircleDissolved, p)
}
func NewMemberJoined(id string, p MemberPayload) eventbus.Event {
	return newEvent(id, EventMemberJoined, p)
}
func NewJoinApplied(id string, p ApplyPayload) eventbus.Event {
	return newEvent(id, EventJoinApplied, p)
}
func NewJoinApproved(id string, p ApplyPayload) eventbus.Event {
	return newEvent(id, EventJoinApproved, p)
}
func NewJoinRejected(id string, p ApplyPayload) eventbus.Event {
	return newEvent(id, EventJoinRejected, p)
}
func NewDemandPublished(id string, p DemandPayload) eventbus.Event {
	return newEvent(id, EventDemandPublished, p)
}
func NewDemandExpired(id string, p DemandPayload) eventbus.Event {
	return newEvent(id, EventDemandExpired, p)
}
func NewFeedPublished(id string, p FeedPayload) eventbus.Event {
	return newEvent(id, EventFeedPublished, p)
}
