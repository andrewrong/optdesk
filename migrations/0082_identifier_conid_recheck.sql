-- +goose Up
-- Run by ot_owner. R-optdesk-103: the weekly con_id recheck closes an ibkr_conid row that IBKR no longer returns
-- (valid_to) and inserts the new one. ot_w_master had SELECT and INSERT only (0008); it gets UPDATE on valid_to alone, so
-- no value, scheme or instrument of a row can be changed.
GRANT UPDATE (valid_to) ON master.instrument_identifier TO ot_w_master;

-- +goose Down
REVOKE UPDATE (valid_to) ON master.instrument_identifier FROM ot_w_master;
