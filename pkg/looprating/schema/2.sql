-- How long each pick took: milliseconds from the pair first playing on screen to the
-- answer, leaving out time with the tab hidden and time in the note box. NULL for picks
-- made before it was recorded. Stored only; not used by the model yet.
ALTER TABLE `loop_comparisons` ADD COLUMN `decision_ms` integer;
