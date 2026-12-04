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
`
