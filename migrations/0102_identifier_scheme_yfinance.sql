-- +goose Up
-- Run by ot_owner. R-optdesk-227: the identifier of an instrument at yfinance gets its own scheme, sym_yfinance, next to
-- sym_fred (0044), so that every source identifier of a key can sit in master.instrument_identifier. Only the scheme
-- list changes; no row is written here.
ALTER TABLE master.instrument_identifier DROP CONSTRAINT instrument_identifier_scheme_ck;
ALTER TABLE master.instrument_identifier ADD CONSTRAINT instrument_identifier_scheme_ck CHECK (scheme IN (
    'ibkr_conid', 'osi', 'ticker_exchange', 'jpx_option_code', 'isin', 'cusip', 'figi',
    'sym_fred', 'sym_alphavantage', 'sym_jquants', 'sym_sec', 'sym_eodhd', 'sym_yfinance'));

-- +goose Down
-- Refuses when a row carries the scheme the old check does not know.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM master.instrument_identifier WHERE scheme = 'sym_yfinance') THEN
        RAISE EXCEPTION '0102 down: master.instrument_identifier holds a sym_yfinance row';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE master.instrument_identifier DROP CONSTRAINT instrument_identifier_scheme_ck;
ALTER TABLE master.instrument_identifier ADD CONSTRAINT instrument_identifier_scheme_ck CHECK (scheme IN (
    'ibkr_conid', 'osi', 'ticker_exchange', 'jpx_option_code', 'isin', 'cusip', 'figi',
    'sym_fred', 'sym_alphavantage', 'sym_jquants', 'sym_sec', 'sym_eodhd'));
