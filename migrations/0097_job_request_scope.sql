-- +goose Up
-- The scope of a request (the manual re-capture of option data): one underlying symbol, or empty for the whole
-- market. A double press of the same market and scope is one open request; another scope makes its own.
ALTER TABLE settings.job_request ADD COLUMN scope text NOT NULL DEFAULT '';

DROP INDEX settings.job_request_open;
CREATE UNIQUE INDEX job_request_open ON settings.job_request (job_id, session_day, force, scope)
    WHERE state IN ('queued', 'running');

CREATE OR REPLACE VIEW rd.job_request_r1 AS
SELECT r.id, r.job_id, r.session_day, r.force, r.requested_at, r.state, r.started_at, r.finished_at, r.reason,
       r.hold_job, r.hold_at, r.keys, w.withdrawn_at, r.scope
FROM settings.job_request r
LEFT JOIN settings.job_request_withdraw w ON w.request_id = r.id;

GRANT INSERT (scope) ON settings.job_request TO ot_w_settings;
GRANT INSERT (scope) ON settings.job_request TO ot_runner;

-- +goose Down
REVOKE INSERT (scope) ON settings.job_request FROM ot_runner;
REVOKE INSERT (scope) ON settings.job_request FROM ot_w_settings;
DROP VIEW rd.job_request_r1;
CREATE VIEW rd.job_request_r1 AS
SELECT r.id, r.job_id, r.session_day, r.force, r.requested_at, r.state, r.started_at, r.finished_at, r.reason,
       r.hold_job, r.hold_at, r.keys, w.withdrawn_at
FROM settings.job_request r
LEFT JOIN settings.job_request_withdraw w ON w.request_id = r.id;
ALTER VIEW rd.job_request_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.job_request_r1 TO ot_w_settings, ot_ro_pages, ot_runner;
DROP INDEX settings.job_request_open;
DELETE FROM settings.job_request WHERE scope <> '';
CREATE UNIQUE INDEX job_request_open ON settings.job_request (job_id, session_day, force)
    WHERE state IN ('queued', 'running');
ALTER TABLE settings.job_request DROP COLUMN scope;
