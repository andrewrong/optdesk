-- +goose Up
-- 0077 created rd.observation_view_r1 and granted SELECT only to ot_ro_pages, so the scheduler (ot_runner) failed in
-- reconcile and option_candidates with permission denied for view observation_view_r1 (SQLSTATE 42501). ot_runner
-- already holds USAGE on schema rd (0063), so only the view grant is missing.
GRANT SELECT ON rd.observation_view_r1 TO ot_runner;

-- +goose Down
REVOKE SELECT ON rd.observation_view_r1 FROM ot_runner;
