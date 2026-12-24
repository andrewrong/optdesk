-- +goose Up
-- Incremental filling (docs/contracts/store/fillprogress.md): one row per (dataset, subject) with the day up to which
-- the data is complete. Written by the collecting loops (ot_runner); read through the view. No role but the owner may
-- DELETE or TRUNCATE.
CREATE SCHEMA IF NOT EXISTS ops;
CREATE SCHEMA IF NOT EXISTS rd;

CREATE TABLE ops.fill_progress (
    dataset_id    text        NOT NULL,
    subject_key   text        NOT NULL,
    start_day     date,
    done_through  date,
    gap_from      date,
    empty_tries   integer     NOT NULL DEFAULT 0,
    empty_day     date,
    empty_through date,
    skipped       date[]      NOT NULL DEFAULT '{}',
    tried_through date,
    last_try_at   timestamptz,
    next_try_at   timestamptz,
    fail_count    integer     NOT NULL DEFAULT 0,
    new_tried_through date,
    new_next_try_at   timestamptz,
    new_fail_count    integer NOT NULL DEFAULT 0,
    last_error    text        NOT NULL DEFAULT '',
    updated_at    timestamptz NOT NULL,
    PRIMARY KEY (dataset_id, subject_key)
);

ALTER TABLE ops.fill_progress OWNER TO ot_owner;

-- The view runs with the rights of its owner, so the page role needs nothing on the table.
CREATE VIEW rd.fill_progress_r1 AS
SELECT dataset_id, subject_key, start_day, done_through, gap_from, empty_tries, empty_day, empty_through, skipped, tried_through,
       last_try_at, next_try_at, fail_count, new_tried_through, new_next_try_at, new_fail_count, last_error, updated_at
FROM ops.fill_progress;

ALTER VIEW rd.fill_progress_r1 OWNER TO ot_owner;

-- SELECT is for the ON CONFLICT DO UPDATE of the writer.
GRANT USAGE ON SCHEMA ops, rd TO ot_runner;
GRANT SELECT, INSERT, UPDATE ON ops.fill_progress TO ot_runner;
GRANT USAGE ON SCHEMA rd TO ot_ro_pages;
GRANT SELECT ON rd.fill_progress_r1 TO ot_ro_pages, ot_runner;

-- +goose Down
-- USAGE on schemas ops and rd stays granted (shared with other objects).
REVOKE SELECT ON rd.fill_progress_r1 FROM ot_ro_pages, ot_runner;
REVOKE SELECT, INSERT, UPDATE ON ops.fill_progress FROM ot_runner;
DROP VIEW rd.fill_progress_r1;
DROP TABLE ops.fill_progress;
