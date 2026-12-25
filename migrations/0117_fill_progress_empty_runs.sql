-- +goose Up
-- The records of the empty answers of every gap (docs/contracts/store/fillprogress.md): an array of
-- {from, through, tries, day, at}. A row written before has none and is read with empty_tries, empty_day and
-- empty_through.
ALTER TABLE ops.fill_progress ADD COLUMN empty_runs jsonb NOT NULL DEFAULT '[]';

-- A column added at the end keeps the owner and the grants of the view.
CREATE OR REPLACE VIEW rd.fill_progress_r1 AS
SELECT dataset_id, subject_key, start_day, done_through, gap_from, empty_tries, empty_day, empty_through, skipped, tried_through,
       last_try_at, next_try_at, fail_count, new_tried_through, new_next_try_at, new_fail_count, last_error, updated_at,
       empty_runs
FROM ops.fill_progress;

-- +goose Down
-- A view cannot lose a column in place.
DROP VIEW rd.fill_progress_r1;
ALTER TABLE ops.fill_progress DROP COLUMN empty_runs;

CREATE VIEW rd.fill_progress_r1 AS
SELECT dataset_id, subject_key, start_day, done_through, gap_from, empty_tries, empty_day, empty_through, skipped, tried_through,
       last_try_at, next_try_at, fail_count, new_tried_through, new_next_try_at, new_fail_count, last_error, updated_at
FROM ops.fill_progress;

ALTER VIEW rd.fill_progress_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.fill_progress_r1 TO ot_ro_pages, ot_runner;
