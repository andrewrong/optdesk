-- +goose Up
-- The named subjects of a request, one per line, sorted; empty means every key of the job (and is what a row
-- written before this column reads). The same job, day, force, scope and list is one open request. The index
-- holds a digest: a long list does not fit in an index entry.
ALTER TABLE settings.job_request ADD COLUMN subjects text NOT NULL DEFAULT '';

DROP INDEX settings.job_request_open;
CREATE UNIQUE INDEX job_request_open ON settings.job_request (job_id, session_day, force, scope, md5(subjects))
    WHERE state IN ('queued', 'running');

CREATE OR REPLACE VIEW rd.job_request_r1 AS
SELECT r.id, r.job_id, r.session_day, r.force, r.requested_at, r.state, r.started_at, r.finished_at, r.reason,
       r.hold_job, r.hold_at, r.keys, w.withdrawn_at, r.scope, r.subjects
FROM settings.job_request r
LEFT JOIN settings.job_request_withdraw w ON w.request_id = r.id;

GRANT INSERT (subjects) ON settings.job_request TO ot_w_settings;
GRANT INSERT (subjects) ON settings.job_request TO ot_runner;

-- +goose Down
REVOKE INSERT (subjects) ON settings.job_request FROM ot_runner;
REVOKE INSERT (subjects) ON settings.job_request FROM ot_w_settings;
DROP VIEW rd.job_request_r1;
CREATE VIEW rd.job_request_r1 AS
SELECT r.id, r.job_id, r.session_day, r.force, r.requested_at, r.state, r.started_at, r.finished_at, r.reason,
       r.hold_job, r.hold_at, r.keys, w.withdrawn_at, r.scope
FROM settings.job_request r
LEFT JOIN settings.job_request_withdraw w ON w.request_id = r.id;
ALTER VIEW rd.job_request_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.job_request_r1 TO ot_w_settings, ot_ro_pages, ot_runner;
DROP INDEX settings.job_request_open;
DELETE FROM settings.job_request WHERE subjects <> '';
CREATE UNIQUE INDEX job_request_open ON settings.job_request (job_id, session_day, force, scope)
    WHERE state IN ('queued', 'running');
ALTER TABLE settings.job_request DROP COLUMN subjects;
