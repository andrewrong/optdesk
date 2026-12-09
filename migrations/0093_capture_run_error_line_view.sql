-- +goose Up
-- R-optdesk-190: rd.capture_run_r1 shows the error line of a run. The new column goes last; owner and grants stay.
CREATE OR REPLACE VIEW rd.capture_run_r1 AS
SELECT session_day, dataset_id, subject_key, status, finished_at, returned_n, usable_n, error_code, reason_code, error_line
FROM ops.capture_run;

-- +goose Down
DROP VIEW rd.capture_run_r1;
CREATE VIEW rd.capture_run_r1 AS
SELECT session_day, dataset_id, subject_key, status, finished_at, returned_n, usable_n, error_code, reason_code
FROM ops.capture_run;
ALTER VIEW rd.capture_run_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.capture_run_r1 TO ot_ro_pages, ot_runner;
