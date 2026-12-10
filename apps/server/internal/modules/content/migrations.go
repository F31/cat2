package content

// migrations cnt_ 前缀表（详细设计 4.2.13/4.2.14）。
// 信封表 + 四张类型子表：类型化列用于筛选排序，仅展示用的少量扩展走 JSONB。
const migrations = `
CREATE TABLE IF NOT EXISTS cnt_item (
	id bigint PRIMARY KEY,
	kind varchar(32) NOT NULL,             -- project/product/meeting/event
	owner_type varchar(16) NOT NULL DEFAULT 'user',
	owner_id bigint NOT NULL,
	title varchar(128) NOT NULL,
	cover_file_id bigint,
	region_code varchar(12),
	tagset jsonb NOT NULL DEFAULT '{}'::jsonb,
	status smallint NOT NULL DEFAULT 0,    -- 0审核中/1展示中/2已下架
	reject_reason varchar(500),
	published_at timestamptz,
	visibility smallint NOT NULL DEFAULT 1, -- 1 platform/2 space（一期恒 platform）
	owner_space_id smallint NOT NULL DEFAULT 1,
	search_doc_version int NOT NULL DEFAULT 1,
	version int NOT NULL DEFAULT 1,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_cnt_item_owner ON cnt_item(owner_type, owner_id, kind, status);
-- 详情页"作者其它内容"只按 owner_id 过滤并按时间取前 N 条：
-- 原索引最左列是 owner_type 无法命中；补以 owner_id 起头的索引，避免顺序扫描大字段
CREATE INDEX IF NOT EXISTS idx_cnt_item_owner_time ON cnt_item(owner_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_cnt_item_status ON cnt_item(kind, status, published_at DESC);
-- V2.6：去掉「审核中」，历史待审内容直接上线（举报兜底）
UPDATE cnt_item SET status=1 WHERE status=0;

CREATE TABLE IF NOT EXISTS cnt_project (
	item_id bigint PRIMARY KEY,
	amount_wan numeric(12,2),
	stage varchar(64),
	core_strength text,
	key_points text,
	intro text,
	target_customers varchar(256),
	target_channels varchar(256),
	contact_phone_enc bytea
);

CREATE TABLE IF NOT EXISTS cnt_product (
	item_id bigint PRIMARY KEY,
	carousel_file_ids jsonb,
	target_customers varchar(256),
	target_channels varchar(256),
	core_strength text,
	key_points text,
	intro text,
	contact_phone_enc bytea,
	warehouse_status smallint NOT NULL DEFAULT 0 -- 0未入库/1待审/2已入库
);

CREATE TABLE IF NOT EXISTS cnt_meeting (
	item_id bigint PRIMARY KEY,
	start_at timestamptz,
	end_at timestamptz,
	location varchar(256),
	venue_point varchar(128),
	participant_limit int,
	signup_method varchar(128),
	intro text
);

CREATE TABLE IF NOT EXISTS cnt_event (
	item_id bigint PRIMARY KEY,
	poster_file_id bigint,
	start_at timestamptz,
	end_at timestamptz,
	location varchar(256),
	participant_limit int,
	participant_count int,
	signup_method varchar(128),
	intro text
);

ALTER TABLE cnt_item ADD COLUMN IF NOT EXISTS summary text;
ALTER TABLE cnt_item ADD COLUMN IF NOT EXISTS search_meta jsonb;
ALTER TABLE cnt_item ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
ALTER TABLE cnt_item ADD COLUMN IF NOT EXISTS pending_action varchar(16) NOT NULL DEFAULT '';
ALTER TABLE cnt_item ADD COLUMN IF NOT EXISTS prev_snapshot jsonb;

-- 原型 12/13/11/10 字段扩展（保留旧列兼容历史数据）。
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS project_type varchar(64);
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS cooperation_mode varchar(64);
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS budget_text varchar(128);
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS demander varchar(256);
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS undertaker varchar(256);
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS image_file_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE cnt_project ADD COLUMN IF NOT EXISTS cooperation_demand text;

ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS category varchar(64);
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS brand varchar(128);
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS spec varchar(128);
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS unit_price_text varchar(128);
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS supply_cycle varchar(64);
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS application_scenario text;
ALTER TABLE cnt_product ADD COLUMN IF NOT EXISTS agency_policy text;

ALTER TABLE cnt_meeting ADD COLUMN IF NOT EXISTS theme varchar(128);
ALTER TABLE cnt_meeting ADD COLUMN IF NOT EXISTS host varchar(256);
ALTER TABLE cnt_meeting ADD COLUMN IF NOT EXISTS cover_file_id bigint;
ALTER TABLE cnt_meeting ADD COLUMN IF NOT EXISTS attendee_target varchar(256);
ALTER TABLE cnt_meeting ADD COLUMN IF NOT EXISTS agenda text;

ALTER TABLE cnt_event ADD COLUMN IF NOT EXISTS event_type varchar(64);
ALTER TABLE cnt_event ADD COLUMN IF NOT EXISTS host varchar(256);
ALTER TABLE cnt_event ADD COLUMN IF NOT EXISTS ticketing_plan text;

-- 活动/会议报名：以 (item_id,user_id) 幂等，取消保留记录便于审计/再次报名。
CREATE TABLE IF NOT EXISTS cnt_signup (
	item_id bigint NOT NULL,
	user_id bigint NOT NULL,
	status smallint NOT NULL DEFAULT 1, -- 0已取消/1已报名
	created_at timestamptz NOT NULL DEFAULT now(),
	canceled_at timestamptz,
	PRIMARY KEY (item_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_cnt_signup_user ON cnt_signup(user_id, status, created_at DESC);
`
