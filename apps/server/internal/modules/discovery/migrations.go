package discovery

// migrations dsc_ 前缀表（详细设计 4.2.19 discovery 投影）。
// dsc_search_doc / dsc_match_candidates 是事件投影只读模型，可由事件回放重建（非事实来源）。
const migrations = `
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE IF NOT EXISTS dsc_search_doc (
	doc_ref text PRIMARY KEY,                 -- EntityRef type:id，如 user:123 / content.project:456
	doc_type varchar(32) NOT NULL,            -- user/org/content.project/content.product/content.meeting/content.event
	subject_id bigint NOT NULL,
	owner_ref text,                           -- 内容/名片归属实体，如 user:123 / org:456
	title text NOT NULL DEFAULT '',
	search_text text NOT NULL DEFAULT '',     -- 标题 + 正文/地点/时间等可搜索文本
	cover text,
	region_code text,
	industry text[] NOT NULL DEFAULT '{}',
	need text[] NOT NULL DEFAULT '{}',
	offer text[] NOT NULL DEFAULT '{}',
	member_level smallint NOT NULL DEFAULT 0, -- 0普通/1VIP/2SVIP/3企业
	verified boolean NOT NULL DEFAULT false,
	active boolean NOT NULL DEFAULT true,     -- 下架/关闭=false（置灰）
	search_doc_version int NOT NULL DEFAULT 0,
	last_active_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_type ON dsc_search_doc(doc_type, active);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_region ON dsc_search_doc(region_code);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_industry ON dsc_search_doc USING gin (industry);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_need ON dsc_search_doc USING gin (need);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_offer ON dsc_search_doc USING gin (offer);
CREATE INDEX IF NOT EXISTS idx_dsc_doc_title_trgm ON dsc_search_doc USING gin (title gin_trgm_ops);
ALTER TABLE dsc_search_doc ADD COLUMN IF NOT EXISTS search_text text NOT NULL DEFAULT '';
ALTER TABLE dsc_search_doc ADD COLUMN IF NOT EXISTS summary text NOT NULL DEFAULT '';
ALTER TABLE dsc_search_doc ADD COLUMN IF NOT EXISTS meta jsonb;
ALTER TABLE dsc_search_doc ADD COLUMN IF NOT EXISTS owner_ref text;
CREATE INDEX IF NOT EXISTS idx_dsc_doc_owner ON dsc_search_doc(owner_ref, active);
-- 空关键词（游客广场/按类型 tab）走 last_active_at 排序，避免对活跃全集算 similarity 再排序
CREATE INDEX IF NOT EXISTS idx_dsc_doc_active_time ON dsc_search_doc(last_active_at DESC) WHERE active=true;

DROP VIEW IF EXISTS obj_object;
CREATE OR REPLACE VIEW obj_object AS
SELECT doc_ref AS ref, doc_type AS object_type, subject_id, title, summary, meta, cover,
       region_code AS region, industry, need, offer, member_level, verified, active,
       search_doc_version, last_active_at
FROM dsc_search_doc;
CREATE INDEX IF NOT EXISTS idx_dsc_doc_search_text_trgm ON dsc_search_doc USING gin (search_text gin_trgm_ops);

CREATE TABLE IF NOT EXISTS dsc_match_candidates (
	user_id bigint NOT NULL,
	candidate_ref text NOT NULL,
	score numeric(8,4) NOT NULL DEFAULT 0,
	reason jsonb NOT NULL DEFAULT '[]'::jsonb,
	rank int NOT NULL DEFAULT 0,
	computed_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (user_id, candidate_ref)
);
CREATE INDEX IF NOT EXISTS idx_dsc_match_user ON dsc_match_candidates(user_id, rank, score DESC);
-- 首页"为你推荐"按 score DESC, rank 排序：索引列序必须与 ORDER BY 一致才能免排序
CREATE INDEX IF NOT EXISTS idx_dsc_match_user_order ON dsc_match_candidates(user_id, score DESC, rank, candidate_ref);

CREATE TABLE IF NOT EXISTS dsc_projection_meta (
	name text PRIMARY KEY,
	last_rebuilt_at timestamptz
);

CREATE TABLE IF NOT EXISTS dsc_exposure (
	user_id bigint NOT NULL,
	doc_ref text NOT NULL,
	shown_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (user_id, doc_ref)
);
CREATE INDEX IF NOT EXISTS idx_dsc_exposure_user_time ON dsc_exposure(user_id, shown_at DESC);
ALTER TABLE dsc_exposure ADD COLUMN IF NOT EXISTS bucket smallint NOT NULL DEFAULT -1;

CREATE TABLE IF NOT EXISTS dsc_click (
	user_id bigint NOT NULL,
	doc_ref text NOT NULL,
	bucket smallint NOT NULL DEFAULT -1,
	clicked_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE dsc_click ADD COLUMN IF NOT EXISTS bucket smallint NOT NULL DEFAULT -1;
CREATE INDEX IF NOT EXISTS idx_dsc_click_time ON dsc_click(clicked_at DESC);
CREATE INDEX IF NOT EXISTS idx_dsc_click_ref ON dsc_click(doc_ref, clicked_at DESC);
`
