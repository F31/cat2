package profile

// migrations prf_ 前缀表（详细设计 4.2.8）。
// 一个账号一张名片；个人/组织字段差异由 identity_type + 字段模板渲染；认证主体信息锁定。
const migrations = `
CREATE TABLE IF NOT EXISTS prf_card (
	user_id bigint PRIMARY KEY,
	subject_type_code varchar(64) NOT NULL DEFAULT '',
	identity_type smallint NOT NULL DEFAULT 1, -- 1个人/2组织（注册时决定，本期不可自改）
	name varchar(128) NOT NULL DEFAULT '',
	avatar_file_id bigint,
	region_code varchar(12),
	industry_codes varchar(256),  -- 子行业 code，逗号分隔
	need_codes varchar(256),      -- 合作需求
	offer_codes varchar(256),     -- 合作提供/主要交付
	advantage_field varchar(128),
	background varchar(64),
	target_customers varchar(256),
	target_channels varchar(256),
	qualification_file_ids jsonb, -- 资质证明图片（组织）
	core_strength text,
	intro text,
	contact_phone_enc bytea,      -- 联系方式密文（会员可见；明文永不下发）
	visibility_settings jsonb NOT NULL DEFAULT '{}'::jsonb, -- 字段级对外展示开关
	profile_tier smallint NOT NULL DEFAULT 1,  -- 画像完成层级 1/2/3
	search_doc_version int NOT NULL DEFAULT 1, -- 投影版本（防旧事件覆盖）
	locked_fields jsonb NOT NULL DEFAULT '[]'::jsonb, -- 认证通过后锁定的字段名
	owner_space_id smallint NOT NULL DEFAULT 1,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	version int NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_prf_card_tier ON prf_card(owner_space_id, profile_tier);

-- 组织分类（六类主题，运营后台维护；与 person/organ 的 subject_type_code 分离）
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS org_type_code varchar(64) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS org_honor varchar(256) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS org_delivery varchar(256) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS company varchar(128) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS job_title varchar(128) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS association varchar(128) NOT NULL DEFAULT '';
ALTER TABLE prf_card ADD COLUMN IF NOT EXISTS identity_tag varchar(64) NOT NULL DEFAULT '';

-- 个人/组织身份变更申请：保存资料时不直接切换 identity_type，由平台后台审核。
CREATE TABLE IF NOT EXISTS prf_identity_change (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	from_type smallint NOT NULL,
	to_type smallint NOT NULL,
	status smallint NOT NULL DEFAULT 0, -- 0待审核/1已通过/2已拒绝
	reason varchar(500) NOT NULL DEFAULT '',
	reviewer_id bigint,
	created_at timestamptz NOT NULL DEFAULT now(),
	reviewed_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_prf_identity_change_status ON prf_identity_change(status, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS uq_prf_identity_change_pending ON prf_identity_change(user_id) WHERE status=0;

-- 名称变更也走同一张审核表（kind='org_name'），认证企业改名需后台审核后才生效。
ALTER TABLE prf_identity_change ADD COLUMN IF NOT EXISTS kind varchar(16) NOT NULL DEFAULT 'identity';
ALTER TABLE prf_identity_change ADD COLUMN IF NOT EXISTS to_name varchar(64) NOT NULL DEFAULT '';
-- 原来按 user 唯一，改成按 (user, kind)：身份切换与改名可以各自有一条待审
DROP INDEX IF EXISTS uq_prf_identity_change_pending;
CREATE UNIQUE INDEX IF NOT EXISTS uq_prf_identity_change_pending_kind
	ON prf_identity_change(user_id, kind) WHERE status=0;

-- 名片分享令牌：只有带着有效令牌打开分享链接，才返回完整公开资料；
-- 无令牌的游客只看到姓名与简介（避免"任意游客都能看全量名片"）。
CREATE TABLE IF NOT EXISTS prf_card_share (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	token varchar(64) NOT NULL,
	expire_at timestamptz NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_prf_card_share_token ON prf_card_share(token);
CREATE INDEX IF NOT EXISTS idx_prf_card_share_user ON prf_card_share(user_id, expire_at);
-- 撤销位：用户重置分享链接后，旧令牌立即失效（不必等过期）
ALTER TABLE prf_card_share ADD COLUMN IF NOT EXISTS revoked_at timestamptz;

-- 入驻审核：个人只校验"姓名+头像"是否真实；组织必须核验营业执照/资质。
-- 通过后才有"入驻"权益（关注/收藏、加入圈子、查看完整名片）；驳回退回注册用户权限。
CREATE TABLE IF NOT EXISTS prf_onboarding (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	identity_type smallint NOT NULL,            -- 1 个人 / 2 组织
	name varchar(64) NOT NULL DEFAULT '',
	avatar_file_id bigint,
	org_name varchar(128) NOT NULL DEFAULT '',
	license_file_ids jsonb,
	status smallint NOT NULL DEFAULT 0,          -- 0待审/1通过/2驳回
	reject_reason varchar(200) NOT NULL DEFAULT '',
	reviewer_id bigint,
	reviewed_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_prf_onboarding_status ON prf_onboarding(status, created_at);
-- 同一用户只保留一条待审；已通过的记录用于判权
CREATE UNIQUE INDEX IF NOT EXISTS uq_prf_onboarding_pending ON prf_onboarding(user_id) WHERE status=0;
CREATE INDEX IF NOT EXISTS idx_prf_onboarding_user ON prf_onboarding(user_id, status);

-- V2.6 入驻字段：个人 6 项 / 组织 8 项，类型差异化字段存 extra
ALTER TABLE prf_onboarding ADD COLUMN IF NOT EXISTS extra jsonb;

-- 存量用户视为已入驻：他们早已完成身份选择（并大多已实名/认证），
-- 不应因为新上线"入驻审核"而突然失去关注/收藏/入圈权益。新用户才需要申请。
INSERT INTO prf_onboarding (id, user_id, identity_type, name, avatar_file_id, license_file_ids, status, reviewed_at)
SELECT (extract(epoch from clock_timestamp()) * 1000000)::bigint + row_number() OVER (),
       c.user_id, c.identity_type, c.name, c.avatar_file_id, '[]'::jsonb, 1, now()
  FROM prf_card c
 WHERE c.name <> ''
   AND NOT EXISTS (SELECT 1 FROM prf_onboarding o WHERE o.user_id = c.user_id AND o.status = 1);
`
