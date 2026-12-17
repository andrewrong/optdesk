-- +goose Up
-- The option contracts for the pages and the live refresh. The view runs with the rights of its owner, so the page
-- role reads no table in schema master. The writers of option_open and option_eod read the contracts through it too
-- (ListOptions), so they get the view and USAGE on rd.
CREATE VIEW rd.option_contract_r1 AS
SELECT instrument_id, underlying_id, currency, exchange, trading_class, multiplier, expiry, strike, "right",
       retired_at IS NOT NULL AS retired
FROM master.option_contract;

ALTER VIEW rd.option_contract_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA rd TO ot_w_option_open, ot_w_option_eod;
GRANT SELECT ON rd.option_contract_r1 TO ot_ro_pages, ot_runner, ot_w_option_open, ot_w_option_eod;

-- +goose Down
DROP VIEW rd.option_contract_r1;
REVOKE USAGE ON SCHEMA rd FROM ot_w_option_open, ot_w_option_eod;
