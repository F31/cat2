package social

// migrations soc_ 前缀表（详细设计 4.2.x social 表）。
// 目标统一 EntityRef{type,id}：关注/收藏不复制实体，只存引用。
const migrations = `
CREATE TABLE IF NOT EXISTS soc_follow (
	id bigint PRIMARY KEY,
	follower_id bigint NOT NULL,
	followee_ref jsonb NOT NULL,      -- EntityRef{type,id}
	followee_type varchar(32) NOT NULL,
	followee_id bigint NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	UNIQUE (follower_id, followee_type, followee_id)
);
CREATE INDEX IF NOT EXISTS idx_soc_follow_target ON soc_follow(followee_type, followee_id);

-- V2.6：收藏快照（内容被删/下架后仍可展示标题并标记已失效）

CREATE TABLE IF NOT EXISTS soc_favorite (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	target_ref jsonb NOT NULL,        -- EntityRef{type,id}
	target_type varchar(32) NOT NULL,
	target_id bigint NOT NULL,
	kind varchar(16) NOT NULL,        -- person/company/project/product/meeting/event
	created_at timestamptz NOT NULL DEFAULT now(),
	UNIQUE (user_id, target_type, target_id)
);
CREATE INDEX IF NOT EXISTS idx_soc_favorite_user ON soc_favorite(user_id, kind, created_at DESC);
ALTER TABLE soc_favorite ADD COLUMN IF NOT EXISTS snapshot_title varchar(200) NOT NULL DEFAULT '';
ALTER TABLE soc_favorite ADD COLUMN IF NOT EXISTS snapshot_cover varchar(64) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS soc_follow_unread (
	user_id bigint PRIMARY KEY,
	unread_count int NOT NULL DEFAULT 0,
	last_follower_brief jsonb,
	updated_at timestamptz NOT NULL DEFAULT now()
);

-- 语义收敛：关注只针对个人/企业；收藏只针对项目/产品/会议/活动。
-- 老版本误把内容放进关注，迁移为收藏；误把个人/企业放进收藏，迁移为关注。
INSERT INTO soc_favorite (id, user_id, target_ref, target_type, target_id, kind, created_at)
SELECT f.id, f.follower_id, f.followee_ref, f.followee_type, f.followee_id,
       CASE f.followee_type
         WHEN 'content.project' THEN 'project'
         WHEN 'content.product' THEN 'product'
         WHEN 'content.meeting' THEN 'meeting'
         WHEN 'content.event' THEN 'event'
         ELSE 'project'
       END,
       f.created_at
  FROM soc_follow f
 WHERE f.followee_type LIKE 'content.%'
ON CONFLICT (user_id, target_type, target_id) DO NOTHING;
DELETE FROM soc_follow WHERE followee_type LIKE 'content.%';

INSERT INTO soc_follow (id, follower_id, followee_ref, followee_type, followee_id, created_at)
SELECT f.id, f.user_id, f.target_ref, f.target_type, f.target_id, f.created_at
  FROM soc_favorite f
 WHERE f.target_type IN ('user', 'org')
ON CONFLICT (follower_id, followee_type, followee_id) DO NOTHING;
DELETE FROM soc_favorite WHERE target_type IN ('user', 'org');
`
