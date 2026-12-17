-- +goose Up
-- The instrument specs and the valid identifiers for the page role, which the live refresh of `ot serve --live-quotes`
-- reads (Instruments: the spec and the contract id of the underlying and of the planned contracts). The views run with
-- the rights of their owner, so the role reads no table in schema master. No issuer column.
CREATE VIEW rd.instrument_spec_r1 AS
SELECT instrument_id, instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size
FROM master.instrument;

CREATE VIEW rd.instrument_identifier_r1 AS
SELECT instrument_id, scheme, value
FROM master.instrument_identifier
WHERE valid_to IS NULL;

ALTER VIEW rd.instrument_spec_r1 OWNER TO ot_owner;
ALTER VIEW rd.instrument_identifier_r1 OWNER TO ot_owner;

GRANT SELECT ON rd.instrument_spec_r1, rd.instrument_identifier_r1 TO ot_ro_pages;

-- +goose Down
DROP VIEW rd.instrument_identifier_r1;
DROP VIEW rd.instrument_spec_r1;
