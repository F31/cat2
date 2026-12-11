package app

import (
	"catcube/internal/kernel/db"
	"catcube/internal/kernel/menu"
	"context"
)

// defaultAdminMenus 首次初始化到 sys_admin_menu；之后以数据库为准。
// 层级：group（顶部一级）→ parent_key=” 的二级节点（分类或页面）→ parent_key=<二级 key> 的三级页面。
func defaultAdminMenus() []menu.Item {
	m := func(key, parent, label, path, module, group, groupLabel string, groupOrder, order int) menu.Item {
		return menu.Item{Key: key, ParentKey: parent, Label: label, Path: path, Module: module,
			Group: group, GroupLabel: groupLabel, GroupOrder: groupOrder, Order: order, Enabled: true}
	}
	content := func(key, parent, label, path, module string, order int) menu.Item {
		return m(key, parent, label, path, module, "content", "内容管理", 2, order)
	}
	trade := func(key, label, path, module string, order int) menu.Item {
		return m(key, "", label, path, module, "trade", "交易与会员", 3, order)
	}
	collab := func(key, label, path, module string, order int) menu.Item {
		return m(key, "", label, path, module, "collab", "广场", 4, order)
	}
	operation := func(key, parent, label, path, module string, order int) menu.Item {
		return m(key, parent, label, path, module, "operation", "运营管理", 5, order)
	}
	system := func(key, parent, label, path, module string, order int) menu.Item {
		return m(key, parent, label, path, module, "system", "系统管理", 6, order)
	}
	items := []menu.Item{
		// 内容管理 → 内容审核 / 内容配置
		content("content.review", "", "内容审核", "/m/content/review", "content", 1),
		content("content.contents", "content.review", "内容列表", "/contents", "content", 1),
		content("content.products", "", "产品库", "/products", "content", 3),
		content("trust.reviews", "content.review", "审核队列", "/reviews", "trust", 2),
		content("verify.badges", "content.review", "认证标识", "/badges", "verify", 4),
		content("content.base", "", "内容配置", "/m/content/base", "content", 2),
		content("dict.taxonomy", "content.base", "主体类型与选项", "/dict", "dict", 1),
		content("profile.templates", "content.base", "画像字段模板", "/profile-templates", "profile", 2),

		// 交易与会员（直接二级页面）
		trade("trade.orders", "订单管理", "/orders", "trade", 1),
		trade("ops.exports", "导出中心", "/exports", "ops", 2),

		// 圈子与立方
		collab("cube.cubes", "猫立方管理", "/cubes", "cube", 1),
		collab("circle.circles", "圈子管理", "/circles", "circle", 2),

		// 运营管理 → 渠道管理 / 运营工具
		operation("operation.channel", "", "渠道管理", "/m/operation/channel", "ops", 1),
		operation("channel.operators", "operation.channel", "运营商", "/channel-operators", "channel", 1),
		operation("channel.settlements", "operation.channel", "渠道结算", "/channel-settlements", "channel", 2),
		operation("ops.channel_settings", "operation.channel", "渠道与佣金", "/channel-settings", "ops", 3),
		operation("channel.ops", "operation.channel", "渠道运营", "/channel-ops", "channel", 5),
		operation("ops.membership_pricing", "operation.channel", "会员价格", "/membership-pricing", "ops", 4),
		operation("operation.orgs", "", "组织管理", "/organizations", "ops", 2),
		operation("operation.affiliations", "", "组织归属审核", "/affiliations", "verify", 4),
		operation("membership.members", "", "会员管理", "/members", "ops", 3),
		operation("verify.center", "", "猫平方认证", "/m/verify/center", "verify", 5),
		operation("verify.personal", "verify.center", "个人认证", "/verify-personal", "verify", 1),
		operation("verify.org", "verify.center", "组织认证", "/verify-org-cert", "verify", 2),
		operation("operation.tools", "", "运营工具", "/m/operation/tools", "ops", 6),
		operation("ops.governance", "operation.tools", "代操作", "/governance", "ops", 1),
		operation("ai.prompts", "operation.tools", "AI 提示词与用量", "/ai-prompts", "ai", 2),
		operation("trust.violations", "operation.tools", "用户违规记录", "/violations", "trust", 3),
		operation("profile.identity_changes_ops", "operation.tools", "身份变更审核", "/identity-review", "profile", 4),

		// 系统管理 → 权限管理 / 系统配置 / 运维工具
		system("system.authority", "", "权限管理", "/m/system/authority", "ops", 1),
		system("identity.users", "system.authority", "用户管理", "/users", "identity", 1),
		system("ops.rbac", "system.authority", "角色管理", "/roles", "ops", 2),
		system("profile.identity_changes", "system.authority", "身份变更审核", "/identity-changes", "profile", 3),
		system("profile.onboardings", "system.authority", "入驻审核", "/onboardings", "profile", 4),
		system("system.config", "", "系统配置", "/m/system/config", "ops", 2),
		system("ops.system_settings", "system.config", "系统设置", "/system-settings", "ops", 1),
		system("ops.sms_settings", "system.config", "短信网关", "/sms-settings", "ops", 2),
		system("ops.ai_gateway_settings", "system.config", "AI 网关", "/ai-gateway-settings", "ops", 3),
		system("system.miniapp", "system.config", "小程序设置", "/miniapp-settings", "ops", 4),
		system("ops.ocr_settings", "system.config", "OCR 接入", "/ocr-settings", "ops", 5),
		system("ops.storage", "system.config", "存储设置", "/storage", "ops", 6),
		system("ops.feedback", "system.ops", "用户反馈", "/feedback", "ops", 5),
		system("system.ops", "", "运维工具", "/m/system/ops", "ops", 3),
		system("ops.audits", "system.ops", "日志审计", "/audits", "ops", 1),
		system("ops.feature_flags", "system.ops", "特性开关", "/feature-flags", "ops", 2),
		system("ops.dead_letters", "system.ops", "死信队列", "/dead-letters", "ops", 3),
		system("notice.templates", "system.ops", "通知模板", "/templates", "notice", 4),
	}
	for i := range items {
		switch items[i].Key {
		case "ops.rbac":
			items[i].RequiredPerm = "ops:rbac:manage"
		case "ops.system_settings", "ops.sms_settings", "ops.ai_gateway_settings", "ops.feature_flags", "ops.feedback", "ops.channel_settings", "ops.membership_pricing":
			items[i].RequiredPerm = "ops:settings:read"
		case "system.miniapp":
			items[i].SuperOnly = true
		case "ops.ocr_settings":
			items[i].SuperOnly = true
		case "ops.storage":
			items[i].RequiredPerm = "ops:settings:set"
		case "channel.ops":
			items[i].RequiredPerm = "channel:operator:review"
		case "trust.violations":
			items[i].RequiredPerm = "governance:user:read"
		case "profile.identity_changes_ops":
			items[i].RequiredPerm = "governance:user:read"
		case "operation.orgs":
			items[i].RequiredPerm = "governance:org:manage"
		case "profile.identity_changes":
			items[i].RequiredPerm = "governance:user:restrict"
		case "profile.onboardings":
			items[i].RequiredPerm = "governance:user:restrict"
		case "operation.affiliations":
			items[i].RequiredPerm = "governance:org:manage"
		case "verify.certs", "verify.realname", "verify.qualification", "verify.person_org", "verify.institution", "verify.enterprise", "verify.personal", "verify.org":
			items[i].RequiredPerm = "verify:cert:review"
		case "verify.badges":
			items[i].RequiredPerm = "verify:badge:set"
		}
	}
	return items
}

func seedAdminMenus(ctx context.Context, pool *db.Pool) error {
	if _, err := pool.Exec(ctx, menu.Schema); err != nil {
		return err
	}
	// 首页固定为登录后默认页，不占菜单项。
	if _, err := pool.Exec(ctx, `DELETE FROM sys_admin_menu WHERE key IN ('ops.dashboard','ops.settings')`); err != nil {
		return err
	}
	// 历史版：权限管理独立一级 → 系统管理；业务配置菜单移除。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET group_key='system', group_label='系统管理', group_order=6
		WHERE group_key='authority'`); err != nil {
		return err
	}
	// 结构迁移：为已知页面补齐二级分类 parent（已有运营调整的排序/标签保留）。
	parentOf := map[string]string{
		"content.contents": "content.review", "trust.reviews": "content.review",
		"verify.certs": "verify.personal", "verify.badges": "content.review",
		"dict.taxonomy": "content.base", "profile.templates": "content.base",
		"channel.operators": "operation.channel", "channel.settlements": "operation.channel",
		"ops.channel_settings": "operation.channel", "ops.membership_pricing": "operation.channel",
		"ops.governance": "operation.tools", "ai.prompts": "operation.tools",
		"identity.users": "system.authority", "ops.rbac": "system.authority",
		"ops.system_settings": "system.config", "system.miniapp": "system.config",
		"ops.audits": "system.ops", "ops.feature_flags": "system.ops",
		"ops.dead_letters": "system.ops", "notice.templates": "system.ops",
	}
	for key, parent := range parentOf {
		if _, err := pool.Exec(ctx, `UPDATE sys_admin_menu SET parent_key=$2 WHERE key=$1`, key, parent); err != nil {
			return err
		}
	}
	// 认证审核迁入「运营管理 → 猫平方认证 → 个人认证 → 实名认证」。
	// 认证菜单收敛：个人认证/组织认证作为两个页签入口，不再保留三级子菜单。
	if _, err := pool.Exec(ctx, `
		DELETE FROM sys_admin_menu WHERE key IN
			('verify.certs','verify.realname','verify.qualification','verify.person_org','verify.institution','verify.enterprise')`); err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET label='个人认证', path='/verify-personal',
			group_key='operation', group_label='运营管理', group_order=5,
			parent_key='verify.center', item_order=1, module='verify',
			required_perm='verify:cert:review'
		WHERE key='verify.personal'`); err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET label='组织认证', path='/verify-org-cert',
			group_key='operation', group_label='运营管理', group_order=5,
			parent_key='verify.center', item_order=2, module='verify',
			required_perm='verify:cert:review'
		WHERE key='verify.org'`); err != nil {
		return err
	}
	// 入驻审核移到「运营管理 → 猫平方认证」下（个人认证 1 / 组织认证 2 / 入驻审核 3）。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET label='入驻审核', path='/onboardings',
			group_key='operation', group_label='运营管理', group_order=5,
			parent_key='verify.center', item_order=3, module='profile',
			required_perm='governance:user:restrict'
		WHERE key='profile.onboardings'`); err != nil {
		return err
	}
	// 一级「圈子与立方」更名为「广场」。
	if _, err := pool.Exec(ctx, `UPDATE sys_admin_menu SET group_label='广场' WHERE group_key='collab'`); err != nil {
		return err
	}
	// 会员管理从「交易与会员」迁到「运营管理」；组织管理紧随渠道管理。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET group_key='operation', group_label='运营管理', group_order=5,
			parent_key='', item_order=3, required_perm='', module='ops'
		WHERE key='membership.members'`); err != nil {
		return err
	}
	// 运营管理顺序：渠道管理 → 组织管理 → 会员管理 → 运营工具。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET item_order=CASE key
			WHEN 'membership.members' THEN 3
			WHEN 'operation.tools' THEN 4
		END
		WHERE key IN ('membership.members','operation.tools')`); err != nil {
		return err
	}
	// 权限点迁移：认证审核/标识配置/组织管理按菜单级权限过滤。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET required_perm=CASE key
			WHEN 'verify.certs' THEN 'verify:cert:review'
			WHEN 'verify.badges' THEN 'verify:badge:set'
			WHEN 'operation.orgs' THEN 'governance:org:manage'
		END
		WHERE key IN ('verify.certs','verify.badges','operation.orgs')`); err != nil {
		return err
	}
	// 系统管理固定为第 6 个一级分组（兼容旧库遗留的 7）。
	if _, err := pool.Exec(ctx, `UPDATE sys_admin_menu SET group_order=6 WHERE group_key='system'`); err != nil {
		return err
	}
	// 系统配置子项顺序：系统设置 / 短信网关 / AI 网关 / 小程序设置。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET item_order=CASE key
			WHEN 'ops.system_settings' THEN 1
			WHEN 'ops.sms_settings' THEN 2
			WHEN 'ops.ai_gateway_settings' THEN 3
			WHEN 'system.miniapp' THEN 4
		END
		WHERE key IN ('ops.system_settings','ops.sms_settings','ops.ai_gateway_settings','system.miniapp')`); err != nil {
		return err
	}
	if err := menu.New(pool).Seed(ctx, defaultAdminMenus()); err != nil {
		return err
	}
	// 用户反馈归入「运维工具」（历史库已种在系统配置下，启动时纠正）。
	if _, err := pool.Exec(ctx, `
		UPDATE sys_admin_menu SET parent_key='system.ops', item_order=5
		 WHERE key='ops.feedback'`); err != nil {
		return err
	}
	return nil
}
