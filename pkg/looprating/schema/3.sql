-- Detector versions: every change to the loop detector's code or settings, however
-- small, is a new row. The generator plugin registers its version at the start of each
-- run (loopDetectorVersion); a new fingerprint inserts a row, with the settings diff
-- against the previous version. Every candidate says which version measured and chose
-- it. Stored only for now: the model can filter or split by version later.
CREATE TABLE `detector_versions` (
  `id` integer not null primary key autoincrement,
  -- sha256 of the detector code files + the full settings (or a fixed label for the
  -- prototype, whose code isn't hashed)
  `fingerprint` varchar(128) not null,
  `name` varchar(64),
  -- every threshold and band, loop length, segments and spacing, min score, model files
  `settings` text not null,
  -- git describe if the code came from a checkout, else the code hash
  `code_version` varchar(128),
  `code_hash` varchar(128),
  -- what changed against the previous version (JSON list of lines), and an optional note
  `diff` text,
  `note` text,
  `created_at` datetime not null
);
CREATE UNIQUE INDEX `detector_versions_fingerprint` ON `detector_versions` (`fingerprint`);

ALTER TABLE `loop_candidates` ADD COLUMN `detector_version_id` integer;
CREATE INDEX `loop_candidates_detector_version` ON `loop_candidates` (`detector_version_id`);

-- The prototype's loops (the out2 folders): detector v2 as it ran on WSL before the port.
INSERT INTO `detector_versions` (`fingerprint`, `name`, `settings`, `code_version`, `diff`, `note`, `created_at`)
VALUES ('v2-prototype', 'v2-prototype', '{
  "AFPS": 15, "ANALYSIS_SIZE": [160, 90], "AUDIO_RATE": 4000,
  "WIN": 5.0, "STEP": 1.0, "MIN_SEP": 30.0, "MIN_SEP_DURATION_DIVISOR": 14,
  "TOP_N": 6, "SEGMENTS": 6, "CANDS_PER_SEG": 6, "SCENE_RANGE": [0.05, 0.95],
  "LOOP_MIN": 3.0, "LOOP_MAX": 6.0, "OUT_H": 720,
  "RHYTHM_GATE": 0.40, "RHYTHM_SAT": 0.60,
  "LUMA_DARK": 35.0, "LUMA_OK": 100.0, "FACE_BASE": 0.85,
  "EXPL_MAX": 0.75, "GRAPHIC_MAX": 0.15, "MIN_FINAL": 0.30,
  "INTENSITY_LO": 0.20, "INTENSITY_HI": 0.40, "INTENSITY_FALLOFF": 0.20, "INTENSITY_FLOOR": 0.40,
  "EXPL_TARGET_LO": 0.25, "EXPL_TARGET_HI": 0.70, "EXPL_FALLOFF": 0.20, "EXPL_FLOOR": 0.20,
  "EXPL_CONF": 0.35, "GRAPHIC_AREA_DOMINANT": 0.12,
  "NUDENET_CANDIDATES": 36, "NUDENET_FRAMES": 3, "NUDENET_SEP": 6.0,
  "NUDENET_MODEL": "nudenet 3.4.2 320n.onnx",
  "ENCODE": "libx264 slow crf 21", "CLIPS": "picks only"
}', 'archive/featured-loops prototypes/loop-detect/loopdetect.py (v2)', '[]',
  'prototype, WSL, before the port', '2026-11-14T00:00:00Z');

UPDATE `loop_candidates` SET `detector_version_id` = (SELECT `id` FROM `detector_versions` WHERE `fingerprint` = 'v2-prototype')
  WHERE `source` = 'loopdetect_v2';
