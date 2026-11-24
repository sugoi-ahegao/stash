-- Scene batches for rating, against novelty bias and overexposure: pairs are drawn only
-- from the active (latest) batch of scenes, and a clip retires once it has been shown
-- enough times (counted from loop_comparisons). When the batch is nearly used up, the
-- next batch opens with the next generated scenes nobody has rated.
CREATE TABLE `loop_batches` (
  `id` integer not null primary key autoincrement,
  `opened_at` datetime not null
);
CREATE TABLE `loop_batch_scenes` (
  `batch_id` integer not null,
  `scene_id` integer not null,
  primary key (`batch_id`, `scene_id`)
);
CREATE UNIQUE INDEX `loop_batch_scenes_scene` ON `loop_batch_scenes` (`scene_id`);

-- Batch 1: the scenes whose loops came from the prototype, i.e. everything that existed
-- before the generator. Scenes generated since wait in the queue for batch 2.
INSERT INTO `loop_batches` (`opened_at`) VALUES (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));
INSERT INTO `loop_batch_scenes` (`batch_id`, `scene_id`)
  SELECT DISTINCT 1, `scene_id` FROM `loop_candidates` WHERE `source` = 'loopdetect_v2';

-- Exposure at the time of each pick: how many earlier picks had shown this clip.
ALTER TABLE `loop_comparisons` ADD COLUMN `a_seen_before` integer;
ALTER TABLE `loop_comparisons` ADD COLUMN `b_seen_before` integer;
UPDATE `loop_comparisons` SET
  `a_seen_before` = (SELECT COUNT(*) FROM `loop_comparisons` c2 WHERE c2.`id` < `loop_comparisons`.`id`
                     AND (c2.`loop_a_id` = `loop_comparisons`.`loop_a_id` OR c2.`loop_b_id` = `loop_comparisons`.`loop_a_id`)),
  `b_seen_before` = (SELECT COUNT(*) FROM `loop_comparisons` c2 WHERE c2.`id` < `loop_comparisons`.`id`
                     AND (c2.`loop_a_id` = `loop_comparisons`.`loop_b_id` OR c2.`loop_b_id` = `loop_comparisons`.`loop_b_id`));
