-- +goose Up
-- R-optdesk-190: rd.job_gap_r1 carries the error code and line of the latest failed run of the gap's dataset and day,
-- empty when no run failed. The new columns go last; owner and grants stay.
CREATE OR REPLACE VIEW rd.job_gap_r1 AS
SELECT g.job_id, g.dataset_id, g.day, g.reason, g.first_seen_at, g.reported_at, g.cleared_at,
       COALESCE(f.error_code, '') AS error_code, COALESCE(f.error_line, '') AS error_line
FROM ops.job_gap g
LEFT JOIN LATERAL (
    SELECT r.error_code, r.error_line FROM ops.capture_run r
    WHERE r.dataset_id = g.dataset_id AND r.session_day = g.day AND r.error_code <> ''
    ORDER BY r.finished_at DESC NULLS FIRST, r.run_id DESC LIMIT 1
) f ON true;

-- +goose Down
DROP VIEW rd.job_gap_r1;
CREATE VIEW rd.job_gap_r1 AS
SELECT job_id, dataset_id, day, reason, first_seen_at, reported_at, cleared_at
FROM ops.job_gap;
ALTER VIEW rd.job_gap_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.job_gap_r1 TO ot_ro_pages, ot_runner;
