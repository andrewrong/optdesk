-- +goose Up
-- R-optdesk-190: a failed run keeps the first line of its error (at most 200 characters, redacted by the runner).
-- Old rows stay empty. The views follow in 0093 and 0094.
ALTER TABLE ops.capture_run ADD COLUMN error_line text NOT NULL DEFAULT '';
GRANT UPDATE (error_line) ON ops.capture_run TO ot_runner;

-- +goose Down
REVOKE UPDATE (error_line) ON ops.capture_run FROM ot_runner;
ALTER TABLE ops.capture_run DROP COLUMN error_line;
