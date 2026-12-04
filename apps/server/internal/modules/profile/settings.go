package profile

import "catcube/internal/kernel/settings"

// Schemas 名片相关运营参数（后台「系统设置」可改，改完即时生效）。
var Schemas = []settings.Schema{
	{Key: "card.share_ttl_days", Type: settings.TypeInt, Default: "7", Description: "名片分享链接有效期（天）"},
}
