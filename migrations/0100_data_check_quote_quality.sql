-- +goose Up
-- The daily report of data_check reads the quote snapshots of the day (missing ratios, identical quotes, old batches).
GRANT SELECT ON rd.quote_snapshot_r1 TO ot_w_datacheck;

-- +goose Down
REVOKE SELECT ON rd.quote_snapshot_r1 FROM ot_w_datacheck;
