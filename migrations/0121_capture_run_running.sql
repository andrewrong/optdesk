-- +goose Up
-- The scheduler reads the running runs several times in one check (the gap syncer and the pause look through them);
-- without an index each read is a scan of the whole table.
CREATE INDEX capture_run_running ON ops.capture_run (run_id) WHERE status = 'running';

-- +goose Down
DROP INDEX ops.capture_run_running;
