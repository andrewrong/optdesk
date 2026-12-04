-- +goose Up
-- Run by ot_owner. R-optdesk-89: the time of the last finished weekly full scan of the contract datasets, so a restart
-- of the scheduler neither repeats nor skips a week. ot_runner already has SELECT and UPDATE on the table.
ALTER TABLE ops.scheduler_state ADD COLUMN last_scan_at timestamptz;

-- +goose Down
ALTER TABLE ops.scheduler_state DROP COLUMN last_scan_at;
