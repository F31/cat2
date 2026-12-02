package identity

// migrations idn_ 前缀表（详细设计 4.2.1/4.2.2）。
const migrations = `
CREATE TABLE IF NOT EXISTS idn_user (
	id bigint PRIMARY KEY,
	wechat_openid varchar(64), -- 加密存储（一期先明文占位，接入加密后迁移）
	nickname varchar(64),
	avatar_file_id bigint,
	phone_enc bytea,
	phone_hmac bytea UNIQUE,
	id_card_name_enc bytea,
	id_card_no_enc bytea,
	realname_status smallint NOT NULL DEFAULT 0, -- 0未实名/1已实名/2核验失败
	authz_ver int NOT NULL DEFAULT 1,
	status smallint NOT NULL DEFAULT 0, -- 0正常/1限制/2封禁/3已注销
	identity_type smallint NOT NULL DEFAULT 1, -- 1个人/2组织
	region_code varchar(12),
	last_active_at timestamptz,
	owner_space_id smallint NOT NULL DEFAULT 1,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	version int NOT NULL DEFAULT 1
);

-- 过渡期后台管理员标记（五角色 RBAC 在 p4 细化；此处仅区分平台管理员/普通用户）
-- 置后执行：兼容既有库（ALTER）与全新库（CREATE 后 ADD）
ALTER TABLE idn_user ADD COLUMN IF NOT EXISTS admin_role smallint NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS idn_session (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	refresh_token_hash bytea NOT NULL,
	device_info varchar(128),
	expires_at timestamptz NOT NULL,
	revoked_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_idn_session_user ON idn_session(user_id, revoked_at);

CREATE TABLE IF NOT EXISTS idn_login_attempt (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id bigint,
	phone_hmac bytea,
	success boolean NOT NULL,
	ip inet,
	created_at timestamptz NOT NULL DEFAULT now()
);
-- 登录风控：按手机号查近期失败次数（登录是绝不能慢的路径，缺索引会全表扫描）
CREATE INDEX IF NOT EXISTS idx_idn_attempt_phone_time ON idn_login_attempt(phone_hmac, created_at DESC) WHERE success=false;

CREATE TABLE IF NOT EXISTS idn_sms_code (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	phone_hmac bytea NOT NULL,
	code_hash bytea NOT NULL,
	expires_at timestamptz NOT NULL,
	used_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now()
);
-- 验证码按场景隔离：login / step_up / reset 的码互不通用（防止登录码被拿去重置密码）
ALTER TABLE idn_sms_code ADD COLUMN IF NOT EXISTS scene varchar(16) NOT NULL DEFAULT 'login';
-- 单码尝试次数：达到上限即作废，避免 6 位码在有效期内被无限猜
ALTER TABLE idn_sms_code ADD COLUMN IF NOT EXISTS attempts smallint NOT NULL DEFAULT 0;
-- 验证码核销：按 (手机号, 码哈希, 场景) 命中未使用记录
CREATE INDEX IF NOT EXISTS idx_idn_sms_code_lookup ON idn_sms_code(phone_hmac, code_hash, scene) WHERE used_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_idn_sms_code_scene ON idn_sms_code(phone_hmac, scene, used_at);

-- 短信发送台账（先落库再发送；失败由 identity.sms_dispatch 补偿）
CREATE TABLE IF NOT EXISTS idn_sms_message (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	phone_hmac bytea NOT NULL,
	phone_enc bytea,                               -- 密文手机号（补偿重发用；不存明文）
	scene varchar(16) NOT NULL DEFAULT 'login',   -- login/rebind/notice
	template_id varchar(64) NOT NULL DEFAULT '',
	status smallint NOT NULL DEFAULT 0,            -- 0待发/1发送中/2已受理/3待重试/4死信/5已送达
	attempts smallint NOT NULL DEFAULT 0,
	provider_msg varchar(128) NOT NULL DEFAULT '',
	error_code varchar(96) NOT NULL DEFAULT '',
	next_retry_at timestamptz NOT NULL DEFAULT now(),
	sent_at timestamptz,
	delivered_at timestamptz,
	ip inet,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_idn_sms_due ON idn_sms_message(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_idn_sms_phone ON idn_sms_message(phone_hmac, created_at);
CREATE INDEX IF NOT EXISTS idx_idn_sms_ip ON idn_sms_message(ip, created_at);

CREATE TABLE IF NOT EXISTS idn_deactivation_log (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id bigint NOT NULL,
	reason varchar(256),
	created_at timestamptz NOT NULL DEFAULT now()
);
-- 注销冷静期：申请后 7 天生效，期间可撤销。
CREATE TABLE IF NOT EXISTS idn_deactivation_request (
	user_id bigint PRIMARY KEY,
	requested_at timestamptz NOT NULL DEFAULT now(),
	effective_at timestamptz NOT NULL,
	status smallint NOT NULL DEFAULT 0, -- 0待生效/1已完成/2已撤销
	completed_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_idn_deactivation_due ON idn_deactivation_request(status, effective_at);
CREATE TABLE IF NOT EXISTS idn_consent (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	user_id bigint NOT NULL,
	doc_type varchar(16) NOT NULL, -- terms/privacy
	version varchar(32) NOT NULL,
	agreed_at timestamptz NOT NULL DEFAULT now(),
	ip varchar(64) NOT NULL DEFAULT '',
	user_agent varchar(255) NOT NULL DEFAULT '',
	UNIQUE (user_id, doc_type, version)
);

`
