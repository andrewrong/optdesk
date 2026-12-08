-- +goose Up
-- fred_series reads stored points through ot_w_series_fred (jobs/fredseries/gap.go, store/series/reader.go) and
-- cmd/ot/reopen_gaps.go opens the same role; 0002 granted the rd view to ot_ro_pages and ot_runner only.
-- Read only: writes stay as granted in 0002 (INSERT, no DELETE, no key UPDATE). GRANT is idempotent.
GRANT USAGE ON SCHEMA rd TO ot_w_series_fred;
GRANT SELECT ON rd.series_point_r1 TO ot_w_series_fred;

-- +goose Down
REVOKE SELECT ON rd.series_point_r1 FROM ot_w_series_fred;
REVOKE USAGE ON SCHEMA rd FROM ot_w_series_fred;
