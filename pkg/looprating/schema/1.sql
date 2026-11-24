-- loops.sqlite v1: loop rating's own database, kept apart from Stash's
-- (docs/decisions/0009-loop-rating-storage.md). Scenes are referenced by Stash's scene id
-- and the source file's oshash / md5; there are no foreign keys into Stash.
-- Rating a loop is never a view or a play.

-- One candidate moment of a scene. `status` is `picked` (the detector chose it and cut a
-- clip), `near_miss` (scored, not chosen) or `rejected` (failed a hard gate, see
-- `reject_reason`). Only rows with a `clip_path` can be shown. `clip_path` is relative
-- to the loops folder setting (UI config `loopsFolder`). `features` is the detector's
-- JSON for the window and the loop.
CREATE TABLE `loop_candidates` (
  `id` integer not null primary key autoincrement,
  `scene_id` integer not null,
  `file_oshash` varchar(255),
  `file_md5` varchar(255),
  `source` varchar(64) not null,
  `status` varchar(16) not null,
  `reject_reason` text,
  `rank` integer,
  `window_start` real not null,
  `window_end` real not null,
  `start_seconds` real,
  `end_seconds` real,
  `clip_path` text,
  `features` text not null,
  `created_at` datetime not null
);
CREATE UNIQUE INDEX `loop_candidates_window_unique` ON `loop_candidates` (`scene_id`, `source`, `window_start`);

-- One pick. Append-only: rows are only inserted, never updated or deduplicated.
-- `loop_a_id` < `loop_b_id`; `first_shown_id` is the one shown first (labelled A).
-- `pair_type` is `same_scene` or `cross_scene`; `scene_id` / `file_*` are loop A's,
-- `scene_b_id` / `file_b_*` loop B's. `answer` is `a`, `b`, `both_good`, `both_bad`
-- (older rows: `cant_tell`). `question` is the version id of the question asked (NULL
-- before there was one). `note` is legacy: notes are in loop_notes.
CREATE TABLE `loop_comparisons` (
  `id` integer not null primary key autoincrement,
  `scene_id` integer not null,
  `file_oshash` varchar(255),
  `file_md5` varchar(255),
  `loop_a_id` integer not null,
  `loop_b_id` integer not null,
  `first_shown_id` integer not null,
  `answer` varchar(16) not null,
  `note` text,
  `flips` integer not null default 0,
  `is_repeat` boolean not null default 0,
  `session_id` varchar(64) not null,
  `device` varchar(16) not null,
  `created_at` datetime not null,
  `pair_type` varchar(16) not null default 'same_scene',
  `scene_b_id` integer,
  `file_b_oshash` varchar(255),
  `file_b_md5` varchar(255),
  `question` varchar(64)
);
CREATE INDEX `loop_comparisons_pair` ON `loop_comparisons` (`loop_a_id`, `loop_b_id`);
CREATE INDEX `loop_comparisons_session` ON `loop_comparisons` (`session_id`);
CREATE INDEX `loop_comparisons_scene` ON `loop_comparisons` (`scene_id`);
CREATE INDEX `loop_comparisons_oshash` ON `loop_comparisons` (`file_oshash`);

-- Notes on a pick, aimed at loop A (`a`), loop B (`b`) or the `pair`. Append-only.
CREATE TABLE `loop_notes` (
  `id` integer not null primary key autoincrement,
  `comparison_id` integer not null,
  `target` varchar(8) not null,
  `loop_id` integer,
  `note` text not null,
  `created_at` datetime not null
);
CREATE INDEX `loop_notes_comparison` ON `loop_notes` (`comparison_id`);
CREATE INDEX `loop_notes_loop` ON `loop_notes` (`loop_id`);

-- Each refit of the taste model: picks seen, leave-one-out accuracy, and the model
-- (JSON: weights, scaling, scene terms, evaluation).
CREATE TABLE `loop_model_fits` (
  `id` integer not null primary key autoincrement,
  `session_id` varchar(64),
  `picks` integer not null,
  `accuracy` real not null,
  `baseline_accuracy` real,
  `model` text not null,
  `created_at` datetime not null
);
