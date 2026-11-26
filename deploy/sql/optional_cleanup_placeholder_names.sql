-- 可选数据清理：历史占位名「猫平方用户」
--
-- 背景：旧注册逻辑把昵称写死成「猫平方用户」，建默认名片时也把姓名写成同一串，
--       导致「我的」和广场卡片上人人同名。代码侧已不再写占位名，前端也把该字符串
--       按「未设置」展示；本脚本只用于把历史数据清干净（不清也不影响新逻辑）。
--
-- 执行前：
--   1. 备份：pg_dump -t idn_user -t prf_card -t dsc_search_doc ...
--   2. 确认没有账号真的想叫这个名字（会一并清空）。
--   3. 建议在低峰执行；与发布解耦，可随时单独跑。
--
-- 影响：清空后「我的」显示「未设置昵称/姓名」，广场卡片标题显示「未命名」，
--       用户自行补齐即可（姓名在名片编辑，昵称在「我的」直接改）。

BEGIN;

-- 清理前确认数量
SELECT count(*) AS nickname_rows FROM idn_user WHERE nickname = '猫平方用户';
SELECT count(*) AS card_name_rows FROM prf_card WHERE name = '猫平方用户';
SELECT count(*) AS doc_title_rows FROM dsc_search_doc
 WHERE title = '猫平方用户' AND doc_type IN ('user', 'org');

UPDATE idn_user
   SET nickname = '', updated_at = now()
 WHERE nickname = '猫平方用户';

UPDATE prf_card
   SET name = '', updated_at = now()
 WHERE name = '猫平方用户';

-- 读模型同步：否则广场卡片标题仍是旧值，直到该用户下次保存资料触发投影更新
UPDATE dsc_search_doc
   SET title = '', updated_at = now()
 WHERE title = '猫平方用户' AND doc_type IN ('user', 'org');

COMMIT;

-- 校验（应为 0）
SELECT count(*) AS nickname_left FROM idn_user WHERE nickname = '猫平方用户';
SELECT count(*) AS card_name_left FROM prf_card WHERE name = '猫平方用户';
