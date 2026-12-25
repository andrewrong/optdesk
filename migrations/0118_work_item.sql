-- +goose Up
-- The work ledger (docs/contracts/store/workitem.md): one row per (dataset, subject, day) saying what is left to do.
-- Written by the collecting loops (ot_runner); read through the view. No role but the owner may DELETE or TRUNCATE.
CREATE SCHEMA IF NOT EXISTS ops;
CREATE SCHEMA IF NOT EXISTS rd;

CREATE TABLE ops.work_item (
    dataset_id    text        NOT NULL,
    subject_key   text        NOT NULL,
    day           date        NOT NULL,
    state         text        NOT NULL
        CHECK (state IN ('pending', 'running', 'retry', 'done', 'confirmed_none', 'given_up')),
    attempts      integer     NOT NULL DEFAULT 0,
    next_try_at   timestamptz,
    deadline      timestamptz,
    last_try_at   timestamptz,
    source_reply  text        NOT NULL DEFAULT '',
    first_none_at timestamptz,
    last_none_at  timestamptz,
    PRIMARY KEY (dataset_id, subject_key, day),
    CHECK (state NOT IN ('pending', 'running', 'retry') OR next_try_at IS NOT NULL),
    CHECK (state <> 'running' OR deadline IS NOT NULL)
);

ALTER TABLE ops.work_item OWNER TO ot_owner;

-- The open items by next time: what is due is found without reading the finished ones.
CREATE INDEX work_item_open_idx ON ops.work_item (next_try_at) WHERE state IN ('pending', 'running', 'retry');
CREATE INDEX work_item_day_idx ON ops.work_item (day);

-- The view runs with the rights of its owner, so the page role needs nothing on the table.
CREATE VIEW rd.work_item_r1 AS
SELECT dataset_id, subject_key, day, state, attempts, next_try_at, deadline, last_try_at, source_reply, first_none_at,
    last_none_at
FROM ops.work_item;

ALTER VIEW rd.work_item_r1 OWNER TO ot_owner;

-- SELECT is for the WHERE clause of the writer.
GRANT USAGE ON SCHEMA ops, rd TO ot_runner;
GRANT SELECT, INSERT, UPDATE ON ops.work_item TO ot_runner;
GRANT USAGE ON SCHEMA rd TO ot_ro_pages;
GRANT SELECT ON rd.work_item_r1 TO ot_ro_pages, ot_runner;

-- +goose Down
-- USAGE on schemas ops and rd stays granted (shared with other objects).
REVOKE SELECT ON rd.work_item_r1 FROM ot_ro_pages, ot_runner;
REVOKE SELECT, INSERT, UPDATE ON ops.work_item FROM ot_runner;
DROP VIEW rd.work_item_r1;
DROP TABLE ops.work_item;
