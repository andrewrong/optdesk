-- +goose Up
-- R-optdesk-123: a round of option_eod and option_open names every expected contract it did not collect with the
-- code missing_contract, one row per contract scope. The check also lists no_bracket_expiry, which option_eod already
-- writes. option_eod writes the contract it resolves at run time to master.option_contract, so its writer role gets
-- the grants of ot_w_option_open on that table (0032).
ALTER TABLE ops.option_run_reason DROP CONSTRAINT option_run_reason_code_ck;
ALTER TABLE ops.option_run_reason ADD CONSTRAINT option_run_reason_code_ck CHECK (code IN ('no_con_id', 'no_close',
    'no_chain', 'no_list', 'no_stock_list', 'fetch_failed', 'no_spot', 'late_start', 'held_stale', 'outside_range',
    'not_wired', 'field_missing', 'fields_complete', 'no_bracket_expiry', 'missing_contract'));

GRANT USAGE ON SCHEMA master TO ot_w_option_eod;
GRANT INSERT, UPDATE, SELECT ON master.option_contract TO ot_w_option_eod;

-- +goose Down
-- Rows with the code missing_contract must be gone before this applies.
REVOKE INSERT, UPDATE, SELECT ON master.option_contract FROM ot_w_option_eod;
ALTER TABLE ops.option_run_reason DROP CONSTRAINT option_run_reason_code_ck;
ALTER TABLE ops.option_run_reason ADD CONSTRAINT option_run_reason_code_ck CHECK (code IN ('no_con_id', 'no_close',
    'no_chain', 'no_list', 'no_stock_list', 'fetch_failed', 'no_spot', 'late_start', 'held_stale', 'outside_range',
    'not_wired', 'field_missing', 'fields_complete'));
