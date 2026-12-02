-- +goose Up
-- docs/design/data-completeness.md Decisions 5 to 7 (R-optdesk-72/S2): raw observations stored per source, a derived
-- view with one row per key (a valid row of any source completes it), and an attempt ledger with no completion field.
-- The old ops.capture_present table keeps its history rows; nothing here deletes or rewrites them.
CREATE SCHEMA IF NOT EXISTS ops;
CREATE SCHEMA IF NOT EXISTS rd;

CREATE TABLE ops.observation_raw (
    dataset      text        NOT NULL,
    subject      text        NOT NULL DEFAULT '',
    obs_day      date        NOT NULL,
    source       text        NOT NULL,
    fetched_at   timestamptz NOT NULL,
    status       text        NOT NULL,
    value        text        NOT NULL DEFAULT '',
    revised      boolean     NOT NULL DEFAULT false,
    ev_source    text,
    ev_from      date,
    ev_to        date,
    PRIMARY KEY (dataset, subject, obs_day, source),
    CONSTRAINT observation_raw_status_ck CHECK (status IN ('ok', 'missing', 'source_absent')),
    CONSTRAINT observation_raw_absent_ck CHECK (status <> 'source_absent'
        OR (ev_source IS NOT NULL AND ev_from IS NOT NULL AND ev_to IS NOT NULL
            AND ev_from <= obs_day AND obs_day <= ev_to))
);

-- One row per key: a row with a value beats source_absent beats missing; then the newest fetch; then the source name.
CREATE VIEW rd.observation_view_r1 AS
SELECT DISTINCT ON (dataset, subject, obs_day)
       dataset, subject, obs_day, source, fetched_at, status, value, revised, ev_source, ev_from, ev_to
FROM ops.observation_raw
ORDER BY dataset, subject, obs_day,
         CASE WHEN status = 'ok' AND value <> '' THEN 2 WHEN status = 'source_absent' THEN 1 ELSE 0 END DESC,
         fetched_at DESC, source;

CREATE TABLE ops.observation_attempt (
    dataset     text        NOT NULL,
    subject     text        NOT NULL DEFAULT '',
    obs_day     date        NOT NULL,
    attempts    integer     NOT NULL,
    next_after  timestamptz NOT NULL,
    last_error  text        NOT NULL DEFAULT '',
    last_at     timestamptz NOT NULL,
    ev_source   text,
    ev_from     date,
    ev_to       date,
    PRIMARY KEY (dataset, subject, obs_day)
);

ALTER TABLE ops.observation_raw OWNER TO ot_owner;
ALTER TABLE ops.observation_attempt OWNER TO ot_owner;
ALTER VIEW rd.observation_view_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA ops TO ot_runner;
GRANT SELECT, INSERT, UPDATE ON ops.observation_raw TO ot_runner;
GRANT SELECT, INSERT, UPDATE ON ops.observation_attempt TO ot_runner;
GRANT USAGE ON SCHEMA rd TO ot_ro_pages;
GRANT SELECT ON rd.observation_view_r1 TO ot_ro_pages;

-- +goose Down
REVOKE SELECT ON rd.observation_view_r1 FROM ot_ro_pages;
REVOKE SELECT, INSERT, UPDATE ON ops.observation_attempt FROM ot_runner;
REVOKE SELECT, INSERT, UPDATE ON ops.observation_raw FROM ot_runner;
DROP VIEW rd.observation_view_r1;
DROP TABLE ops.observation_attempt;
DROP TABLE ops.observation_raw;
