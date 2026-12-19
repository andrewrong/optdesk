-- +goose Up
-- The daily report of data_check counts the old quotes (event_ts long before received_at) of the day's option_eod rows
-- as it does for the snapshots (0100). The view keeps event_ts of a masked row (0109), so the rows can be counted.
GRANT SELECT ON rd.option_eod_r1 TO ot_w_datacheck;

-- +goose Down
REVOKE SELECT ON rd.option_eod_r1 FROM ot_w_datacheck;
