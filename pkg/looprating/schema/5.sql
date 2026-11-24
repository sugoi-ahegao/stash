-- Batches, part 2. A scene may come back some batches after its own (is_return), with clips
-- cut later from its stored windows, so a scene can sit in several batches. Each batch
-- also records which clips it can show, so clips cut later never trickle into a batch
-- that is already running.
DROP INDEX `loop_batch_scenes_scene`;
ALTER TABLE `loop_batch_scenes` ADD COLUMN `is_return` integer not null default 0;
CREATE TABLE `loop_batch_clips` (
  `batch_id` integer not null,
  `candidate_id` integer not null,
  primary key (`batch_id`, `candidate_id`)
);
INSERT INTO `loop_batch_clips` (`batch_id`, `candidate_id`)
  SELECT bs.`batch_id`, c.`id` FROM `loop_batch_scenes` bs
  JOIN `loop_candidates` c ON c.`scene_id` = bs.`scene_id` AND c.`clip_path` IS NOT NULL;
