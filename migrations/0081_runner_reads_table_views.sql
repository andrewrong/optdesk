-- +goose Up
-- The catch-up of bars, fx and account decides present or missing from the tables the jobs write (R-optdesk-93):
-- rd.price_bar_r1, rd.fx_rate_r1, rd.account_capture_r1 and rd.account_value_r1, with master.instrument (granted in
-- 0008). The scheduler (ot_runner) holds USAGE on schema rd (0063) and had no SELECT on these views. Read only.
GRANT SELECT ON rd.price_bar_r1, rd.fx_rate_r1, rd.account_capture_r1, rd.account_value_r1 TO ot_runner;

-- +goose Down
REVOKE SELECT ON rd.price_bar_r1, rd.fx_rate_r1, rd.account_capture_r1, rd.account_value_r1 FROM ot_runner;
