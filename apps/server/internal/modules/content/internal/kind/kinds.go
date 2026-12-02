package kind

import (
	"fmt"
	"strconv"
	"strings"
)

// ---- project（项目，8 字段）----

type projectKind struct{}

func (projectKind) Name() string { return "project" }
func (projectKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "project_type", Type: TypeText, Required: true},
		{Key: "cooperation_mode", Type: TypeText, Required: true},
		{Key: "budget_text", Type: TypeText, MaxLen: 128},
		{Key: "demander", Type: TypeText, MaxLen: 256},
		{Key: "undertaker", Type: TypeText, MaxLen: 256},
		{Key: "image_file_ids", Type: TypeCodes, Required: true, MaxItems: 5},
		{Key: "cooperation_demand", Type: TypeText, MaxLen: 2000},
		{Key: "amount_wan", Type: TypeDecimal},
		{Key: "stage", Type: TypeText},
		{Key: "core_strength", Type: TypeText, MaxLen: 500, Member: true},
		{Key: "key_points", Type: TypeText, MaxLen: 500},
		{Key: "intro", Type: TypeText, MaxLen: 2000},
		{Key: "target_customers", Type: TypeText},
		{Key: "target_channels", Type: TypeText},
		{Key: "contact_phone", Type: TypePhone, Member: true},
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

func (productKind) Name() string { return "product" }
func (productKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "category", Type: TypeText, Required: true},
		{Key: "brand", Type: TypeText, MaxLen: 128},
		{Key: "spec", Type: TypeText, MaxLen: 128},
		{Key: "unit_price_text", Type: TypeText, MaxLen: 128},
		{Key: "supply_cycle", Type: TypeText, MaxLen: 64},
		{Key: "carousel_file_ids", Type: TypeCodes, Required: true, MaxItems: 8},
		{Key: "core_strength", Type: TypeText, MaxLen: 500, Required: true, Member: true},
		{Key: "application_scenario", Type: TypeText, MaxLen: 2000},
		{Key: "agency_policy", Type: TypeText, MaxLen: 2000},
		{Key: "target_customers", Type: TypeText},
		{Key: "target_channels", Type: TypeText},
		{Key: "key_points", Type: TypeText, MaxLen: 500},
		{Key: "intro", Type: TypeText, MaxLen: 2000},
		{Key: "contact_phone", Type: TypePhone, Member: true},
		{Key: "warehouse_status", Type: TypeInt},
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

func (meetingKind) Name() string { return "meeting" }
func (meetingKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "theme", Type: TypeText, Required: true, MaxLen: 128},
		{Key: "host", Type: TypeText, Required: true, MaxLen: 256},
		{Key: "cover_file_id", Type: TypeInt},
		{Key: "start_at", Type: TypeTime, Required: true},
		{Key: "end_at", Type: TypeTime, Required: true},
		{Key: "location", Type: TypeText, Required: true},
		{Key: "signup_method", Type: TypeText, Required: true},
		{Key: "participant_limit", Type: TypeInt},
		{Key: "attendee_target", Type: TypeText, MaxLen: 256},
		{Key: "agenda", Type: TypeText, MaxLen: 2000},
		{Key: "venue_point", Type: TypeText},
		{Key: "intro", Type: TypeText, MaxLen: 2000},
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

func (eventKind) Name() string { return "event" }
func (eventKind) Fields() []FieldDef {
	return []FieldDef{
		{Key: "event_type", Type: TypeText, Required: true, MaxLen: 64},
		{Key: "host", Type: TypeText, Required: true, MaxLen: 256},
		{Key: "poster_file_id", Type: TypeInt, Required: true},
		{Key: "start_at", Type: TypeTime, Required: true},
		{Key: "end_at", Type: TypeTime, Required: true},
		{Key: "location", Type: TypeText, Required: true},
		{Key: "signup_method", Type: TypeText, Required: true},
		{Key: "participant_limit", Type: TypeInt},
		{Key: "ticketing_plan", Type: TypeText, MaxLen: 2000},
		{Key: "participant_count", Type: TypeInt},
		{Key: "intro", Type: TypeText, MaxLen: 2000},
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
