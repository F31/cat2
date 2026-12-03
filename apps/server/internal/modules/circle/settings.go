package circle

import "catcube/internal/kernel/settings"

// Schemas 圈子运营参数（后台「系统设置」可改，改完即时生效，无需发版）。
var Schemas = []settings.Schema{
	{Key: "circle.post_daily_limit", Type: settings.TypeInt, Default: "3", Description: "圈内发布每日额度（跨圈合计）"},
	{Key: "circle.announce_daily_max", Type: settings.TypeInt, Default: "3", Description: "每圈公告每日额度"},
	{Key: "circle.mount_limit", Type: settings.TypeInt, Default: "50", Description: "单圈挂载上限"},
	{Key: "circle.invite_min_ttl_days", Type: settings.TypeInt, Default: "7", Description: "邀请码最短有效期（天，限期圈临近结束时保底）"},
}
