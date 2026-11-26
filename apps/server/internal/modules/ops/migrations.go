package ops

// migrations 运维域表（ops_ 前缀）。
const migrations = `
CREATE TABLE IF NOT EXISTS ops_feedback (
	id bigint PRIMARY KEY,
	user_id bigint NOT NULL,
	category varchar(32) NOT NULL,
	content text NOT NULL,
	contact varchar(64),
	image_file_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
	status smallint NOT NULL DEFAULT 0, -- 0待处理/1处理中/2已解决/3已关闭
	reply text,
	handled_by bigint,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE ops_feedback ADD COLUMN IF NOT EXISTS image_file_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
CREATE INDEX IF NOT EXISTS idx_ops_feedback_user ON ops_feedback(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ops_feedback_status ON ops_feedback(status, created_at DESC);
`
