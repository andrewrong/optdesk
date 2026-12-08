-- +goose Up
-- R-optdesk-164: the check of 0044 (a JPY instrument has no dot in its symbol; a Tokyo symbol has no suffix) also
-- rejected the fx pair USD.JPY, so fx_refresh could never record its con_id. An fx instrument is exempt; stocks keep it.
ALTER TABLE master.instrument DROP CONSTRAINT instrument_symbol_jpy_ck;
ALTER TABLE master.instrument
    ADD CONSTRAINT instrument_symbol_jpy_ck CHECK (currency <> 'JPY' OR instrument_type = 'fx' OR symbol !~ '\.');

-- +goose Down
ALTER TABLE master.instrument DROP CONSTRAINT instrument_symbol_jpy_ck;
ALTER TABLE master.instrument
    ADD CONSTRAINT instrument_symbol_jpy_ck CHECK (currency <> 'JPY' OR symbol !~ '\.');
