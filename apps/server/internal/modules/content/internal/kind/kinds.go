package kind

import (
	"fmt"
	"strconv"
	"strings"
)

// ---- project（项目，8 字段）----

type projectKind struct{}

func (projectKind) Name() string  { return "project" }
func (projectKind) Label() string { return "项目" }
func (projectKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "project_type", Label: "项目类型", Options: []string{"产业园区", "智能制造", "能源环保", "数字基建", "文旅文创", "其他"}, Type: TypeText, Required: true},
		{Key: "cooperation_mode", Label: "合作模式", Options: []string{"联合投资", "联合体承接", "方案合作", "代理分销", "其他"}, Type: TypeText, Required: true},
		{Key: "budget_text", Label: "预算说明（如\"面议\"）", Type: TypeText, MaxLen: 128},
		{Key: "demander", Label: "需求方", Type: TypeText, MaxLen: 256},
		{Key: "undertaker", Label: "承接方", Type: TypeText, MaxLen: 256},
		{Key: "image_file_ids", Label: "项目图片（最多5张）", Type: TypeCodes, Required: true, MaxItems: 5},
		{Key: "cooperation_demand", Label: "合作需求说明", Type: TypeText, MaxLen: 2000},
		{Key: "amount_wan", Label: "预算金额（万元）", Type: TypeDecimal},
		{Key: "stage", Label: "阶段", Type: TypeText},
		{Key: "core_strength", Label: "项目核心优势", Type: TypeText, MaxLen: 500, Member: true},
		{Key: "key_points", Label: "项目关键点描述", Type: TypeText, MaxLen: 500},
		{Key: "intro", Label: "项目简介", Type: TypeText, MaxLen: 2000},
		{Key: "target_customers", Label: "目标客户", Type: TypeText},
		{Key: "target_channels", Label: "目标渠道", Type: TypeText},
		{Key: "contact_phone", Label: "合作联系（手机号，会员可见）", Type: TypePhone, Member: true},
	}
}
func (projectKind) CardFields() []string {
	return []string{"project_type", "cooperation_mode", "budget_text"}
}
func (projectKind) DetailFields() []string {
	return []string{"project_type", "cooperation_mode", "budget_text", "demander", "undertaker", "cooperation_demand",
		"core_strength", "key_points", "intro", "target_customers", "target_channels"}
}
func (projectKind) MemberFields() []string { return []string{"core_strength", "contact_phone"} }
func (k projectKind) ReviewText(title string, f map[string]any) string {
	return joinText(title, textOf(f, "project_type"), textOf(f, "cooperation_mode"), textOf(f, "budget_text"),
		textOf(f, "demander"), textOf(f, "undertaker"), textOf(f, "cooperation_demand"),
		textOf(f, "core_strength"), textOf(f, "key_points"), textOf(f, "intro"),
		textOf(f, "target_customers"), textOf(f, "target_channels"))
}
func (k projectKind) ReviewImages(cover int64, f map[string]any) []string {
	out := coverImages(cover)
	for _, c := range codesOf(f, "image_file_ids") {
		out = append(out, c)
	}
	return out
}

// ---- product（产品，字段独立于项目）----

type productKind struct{}

func (productKind) Name() string  { return "product" }
func (productKind) Label() string { return "产品" }
func (productKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "category", Label: "产品分类", Options: []string{"智能装备", "工业软件", "硬件终端", "耗材配件", "服务方案", "其他"}, Type: TypeText, Required: true},
		{Key: "brand", Label: "品牌", Type: TypeText, MaxLen: 128},
		{Key: "spec", Label: "规格型号", Type: TypeText, MaxLen: 128},
		{Key: "unit_price_text", Label: "单价", Type: TypeText, MaxLen: 128},
		{Key: "supply_cycle", Label: "供货周期", Type: TypeText, MaxLen: 64},
		{Key: "carousel_file_ids", Label: "产品图片轮播（最多8张）", Type: TypeCodes, Required: true, MaxItems: 8},
		{Key: "core_strength", Label: "产品核心优势", Type: TypeText, MaxLen: 500, Required: true, Member: true},
		{Key: "application_scenario", Label: "应用场景", Type: TypeText, MaxLen: 2000},
		{Key: "agency_policy", Label: "代理政策", Type: TypeText, MaxLen: 2000},
		{Key: "target_customers", Label: "目标客户", Type: TypeText},
		{Key: "target_channels", Label: "目标渠道", Type: TypeText},
		{Key: "key_points", Label: "产品关键点描述", Type: TypeText, MaxLen: 500},
		{Key: "intro", Label: "产品简介", Type: TypeText, MaxLen: 2000},
		{Key: "contact_phone", Label: "合作联系（手机号，会员可见）", Type: TypePhone, Member: true},
		{Key: "warehouse_status", Label: "warehouse_status", Type: TypeInt},
	}
}
func (productKind) CardFields() []string {
	return []string{"category", "carousel_file_ids", "warehouse_status"}
}
func (productKind) DetailFields() []string {
	return []string{"category", "brand", "spec", "unit_price_text", "supply_cycle", "application_scenario",
		"agency_policy", "core_strength", "key_points", "intro", "target_customers", "target_channels"}
}
func (productKind) MemberFields() []string { return []string{"core_strength", "contact_phone"} }
func (k productKind) ReviewText(title string, f map[string]any) string {
	return joinText(title, textOf(f, "category"), textOf(f, "brand"), textOf(f, "spec"),
		textOf(f, "unit_price_text"), textOf(f, "supply_cycle"), textOf(f, "application_scenario"),
		textOf(f, "agency_policy"), textOf(f, "core_strength"), textOf(f, "key_points"), textOf(f, "intro"),
		textOf(f, "target_customers"), textOf(f, "target_channels"))
}
func (k productKind) ReviewImages(cover int64, f map[string]any) []string {
	out := coverImages(cover)
	for _, c := range codesOf(f, "carousel_file_ids") {
		out = append(out, c)
	}
	return out
}

// ---- meeting（会议，不含目标客户/渠道）----

type meetingKind struct{}

func (meetingKind) Name() string  { return "meeting" }
func (meetingKind) Label() string { return "会议" }
func (meetingKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "theme", Label: "会议主题", Type: TypeText, Required: true, MaxLen: 128},
		{Key: "host", Label: "主办单位", Type: TypeText, Required: true, MaxLen: 256},
		{Key: "cover_file_id", Label: "会议封面", Type: TypeInt},
		{Key: "start_at", Label: "开始时间", Type: TypeTime, Required: true},
		{Key: "end_at", Label: "结束时间", Type: TypeTime, Required: true},
		{Key: "location", Label: "地点", Type: TypeText, Required: true},
		{Key: "signup_method", Label: "报名方式", Type: TypeText, Required: true},
		{Key: "participant_limit", Label: "人数上限", Type: TypeInt},
		{Key: "attendee_target", Label: "参会对象", Type: TypeText, MaxLen: 256},
		{Key: "agenda", Label: "会议议程", Type: TypeText, MaxLen: 2000},
		{Key: "venue_point", Label: "场馆点位", Type: TypeText},
		{Key: "intro", Label: "会议简介", Type: TypeText, MaxLen: 2000},
	}
}
func (meetingKind) CardFields() []string { return []string{"theme", "start_at", "location"} }
func (meetingKind) DetailFields() []string {
	return []string{"theme", "host", "attendee_target", "agenda", "intro", "venue_point", "signup_method", "participant_limit"}
}
func (meetingKind) MemberFields() []string { return nil }
func (k meetingKind) ReviewText(title string, f map[string]any) string {
	return joinText(title, textOf(f, "theme"), textOf(f, "host"), textOf(f, "location"),
		textOf(f, "attendee_target"), textOf(f, "agenda"), textOf(f, "intro"))
}
func (k meetingKind) ReviewImages(cover int64, f map[string]any) []string {
	out := coverImages(cover)
	if v, ok := numOf(f, "cover_file_id"); ok && v != 0 {
		out = append(out, strconv.FormatInt(v, 10))
	}
	return out
}

// ---- event（活动，状态按时间计算）----

type eventKind struct{}

func (eventKind) Name() string  { return "event" }
func (eventKind) Label() string { return "活动" }
func (eventKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "event_type", Label: "活动类型", Options: []string{"行业峰会", "闭门对接", "展会展览", "培训沙龙", "其他"}, Type: TypeText, Required: true, MaxLen: 64},
		{Key: "host", Label: "主办方", Type: TypeText, Required: true, MaxLen: 256},
		{Key: "poster_file_id", Label: "活动海报", Type: TypeInt, Required: true},
		{Key: "start_at", Label: "开始时间", Type: TypeTime, Required: true},
		{Key: "end_at", Label: "结束时间", Type: TypeTime, Required: true},
		{Key: "location", Label: "地点", Type: TypeText, Required: true},
		{Key: "signup_method", Label: "报名方式", Type: TypeText, Required: true},
		{Key: "participant_limit", Label: "人数上限", Type: TypeInt},
		{Key: "ticketing_plan", Label: "票务方案", Type: TypeText, MaxLen: 2000},
		{Key: "participant_count", Label: "已报名人数", Type: TypeInt},
		{Key: "intro", Label: "活动简介", Type: TypeText, MaxLen: 2000},
	}
}
func (eventKind) CardFields() []string {
	return []string{"event_type", "start_at", "location", "participant_count"}
}
func (eventKind) DetailFields() []string {
	return []string{"event_type", "host", "ticketing_plan", "intro", "signup_method", "participant_limit", "participant_count"}
}
func (eventKind) MemberFields() []string { return nil }
func (k eventKind) ReviewText(title string, f map[string]any) string {
	return joinText(title, textOf(f, "event_type"), textOf(f, "host"), textOf(f, "location"),
		textOf(f, "ticketing_plan"), textOf(f, "intro"))
}
func (k eventKind) ReviewImages(cover int64, f map[string]any) []string {
	out := coverImages(cover)
	if v, ok := numOf(f, "poster_file_id"); ok && v != 0 {
		out = append(out, strconv.FormatInt(v, 10))
	}
	return out
}

// ---- 公共辅助 ----

func joinText(parts ...string) string {
	var b []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			b = append(b, strings.TrimSpace(p))
		}
	}
	return strings.Join(b, "\n")
}

func coverImages(cover int64) []string {
	if cover == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d", cover)}
}

func numOf(f map[string]any, key string) (int64, bool) {
	switch t := f[key].(type) {
	case int:
		return int64(t), true
	case int64:
		return t, true
	case float64:
		return int64(t), true
	}
	return 0, false
}
