-- +goose Up
-- obs.spot_price r1 (the latest traded price of one instrument) and its view rd.spot_price_r1. One row per
-- instrument, overwritten by every refresh of the spot_refresh jobs; no history. The writer is the role
-- ot_w_quote_snapshot (the line of the other quote jobs): INSERT and UPDATE, plus SELECT (the registry makes a written table readable by its writer).
CREATE TABLE obs.spot_price (
    instrument_id bigint      NOT NULL PRIMARY KEY,
    price         numeric     NOT NULL,
    currency      text        NOT NULL,
    event_ts      timestamptz,
    received_at   timestamptz NOT NULL,
    session_day   date        NOT NULL,
    CONSTRAINT spot_price_price_ck CHECK (price > 0 AND price <> 'NaN'::numeric AND price <> 'Infinity'::numeric),
    CONSTRAINT spot_price_currency_ck CHECK (currency ~ '^[A-Z]{3}$')
);

CREATE VIEW rd.spot_price_r1 AS
SELECT instrument_id, price, currency, event_ts, received_at, session_day
FROM obs.spot_price;

ALTER TABLE obs.spot_price OWNER TO ot_owner;
ALTER VIEW rd.spot_price_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA obs TO ot_w_quote_snapshot;
GRANT SELECT, INSERT, UPDATE ON obs.spot_price TO ot_w_quote_snapshot;

-- Read-only: the pages read the view and nothing else.
GRANT SELECT ON rd.spot_price_r1 TO ot_ro_pages;

-- +goose Down
DROP VIEW rd.spot_price_r1;
DROP TABLE obs.spot_price;
