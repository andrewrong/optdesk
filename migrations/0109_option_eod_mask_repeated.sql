-- +goose Up
-- A row of obs.option_eod whose received_at is more than 10 minutes after its event_ts is an old quote stored again
-- (the capture found no newer one). The views stop reporting it as a close: the quote, size, last, volume, implied
-- volatility and greeks read as NULL and status as 2 (no quote); open_interest is kept. The stored rows are not changed.
-- Column names, order, types, owner and grants of both views are unchanged (0062 depends on rd.option_eod_r1).
CREATE OR REPLACE VIEW rd.option_eod_r1 AS
SELECT session_day,
       capture_id,
       instrument_id,
       underlying_id,
       generation,
       market_data_type,
       received_at,
       event_ts,
       CASE WHEN m.repeated THEN 2::smallint ELSE status END AS status,
       error_code,
       currency,
       snapshot_kind,
       terms_version_id,
       CASE WHEN m.repeated THEN NULL ELSE bid END AS bid,
       CASE WHEN m.repeated THEN NULL ELSE ask END AS ask,
       CASE WHEN m.repeated THEN NULL ELSE bid_size END AS bid_size,
       CASE WHEN m.repeated THEN NULL ELSE ask_size END AS ask_size,
       CASE WHEN m.repeated THEN NULL ELSE last END AS last,
       CASE WHEN m.repeated THEN NULL ELSE volume END AS volume,
       open_interest,
       oi_asof_date,
       underlying_price,
       underlying_ccy,
       underlying_event_ts,
       CASE WHEN m.repeated THEN NULL ELSE iv_bid_decimal END AS iv_bid_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_mid_decimal END AS iv_mid_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_ask_decimal END AS iv_ask_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_decimal END AS iv_decimal,
       CASE WHEN m.repeated THEN NULL ELSE delta END AS delta,
       CASE WHEN m.repeated THEN NULL ELSE gamma END AS gamma,
       CASE WHEN m.repeated THEN NULL ELSE theta_per_calendar_day END AS theta_per_calendar_day,
       CASE WHEN m.repeated THEN NULL ELSE vega_per_vol_point END AS vega_per_vol_point
FROM obs.option_eod e
CROSS JOIN LATERAL (SELECT e.received_at - e.event_ts > interval '10 minutes' AS repeated) m;

-- option_day has no event_ts: a row of source option_eod is masked when obs.option_eod holds a row with the same
-- (session_day, instrument_id, received_at) that meets the same test. EXISTS keeps one row per contract and day, and
-- the lookup uses option_eod_instrument_day (instrument_id, session_day).
CREATE OR REPLACE VIEW rd.option_day_r1 AS
SELECT instrument_id,
       session_day,
       underlying_id,
       source,
       received_at,
       CASE WHEN m.repeated THEN 2::smallint ELSE status END AS status,
       currency,
       CASE WHEN m.repeated THEN NULL ELSE bid END AS bid,
       CASE WHEN m.repeated THEN NULL ELSE ask END AS ask,
       CASE WHEN m.repeated THEN NULL ELSE bid_size END AS bid_size,
       CASE WHEN m.repeated THEN NULL ELSE ask_size END AS ask_size,
       CASE WHEN m.repeated THEN NULL ELSE last END AS last,
       CASE WHEN m.repeated THEN NULL ELSE volume END AS volume,
       underlying_price,
       underlying_ccy,
       CASE WHEN m.repeated THEN NULL ELSE iv_bid_decimal END AS iv_bid_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_mid_decimal END AS iv_mid_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_ask_decimal END AS iv_ask_decimal,
       CASE WHEN m.repeated THEN NULL ELSE iv_decimal END AS iv_decimal,
       CASE WHEN m.repeated THEN NULL ELSE delta END AS delta,
       CASE WHEN m.repeated THEN NULL ELSE gamma END AS gamma,
       CASE WHEN m.repeated THEN NULL ELSE theta_per_calendar_day END AS theta_per_calendar_day,
       CASE WHEN m.repeated THEN NULL ELSE vega_per_vol_point END AS vega_per_vol_point,
       open_interest,
       oi_asof_date,
       updated_at,
       written_by
FROM obs.option_day d
CROSS JOIN LATERAL (SELECT d.source = 'option_eod' AND EXISTS (
    SELECT 1 FROM obs.option_eod e
    WHERE e.instrument_id = d.instrument_id AND e.session_day = d.session_day AND e.received_at = d.received_at
      AND e.received_at - e.event_ts > interval '10 minutes') AS repeated) m;

-- +goose Down
CREATE OR REPLACE VIEW rd.option_day_r1 AS
SELECT instrument_id, session_day, underlying_id, source, received_at, status, currency, bid, ask, bid_size, ask_size,
       last, volume, underlying_price, underlying_ccy, iv_bid_decimal, iv_mid_decimal, iv_ask_decimal, iv_decimal,
       delta, gamma, theta_per_calendar_day, vega_per_vol_point, open_interest, oi_asof_date, updated_at, written_by
FROM obs.option_day;

CREATE OR REPLACE VIEW rd.option_eod_r1 AS
SELECT session_day, capture_id, instrument_id, underlying_id, generation, market_data_type, received_at, event_ts,
       status, error_code, currency, snapshot_kind, terms_version_id, bid, ask, bid_size, ask_size, last, volume,
       open_interest, oi_asof_date, underlying_price, underlying_ccy, underlying_event_ts, iv_bid_decimal,
       iv_mid_decimal, iv_ask_decimal, iv_decimal, delta, gamma, theta_per_calendar_day, vega_per_vol_point
FROM obs.option_eod;
