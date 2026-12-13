-- +goose Up
-- R-211 wrote marks of a past session day from the live quote of the moment of the run (marked_at already past the
-- session day in the market's zone). The reader takes the highest attempt of each (capture_id, con_id), so those days
-- read the price of another day. The table is insert-only: this migration adds one row of attempt + 1 for each such
-- highest attempt and changes and deletes nothing (docs/design/position-marks.md, "The wrong-day correction").
--
-- A wrong row: the highest attempt of its (capture_id, con_id), session_day from 2026-11-10 to 2026-12-11, and marked_at
-- converted to the zone of its market (currency JPY: Asia/Tokyo, others: America/New_York) falls on a later day than
-- session_day. R-211 is fixed since 2026-12-11 and this migration runs from 2026-12-13, so a row marked at or after 2026-12-13 00:00 UTC is never a wrong row;
-- that is also what keeps a correction (marked_at is the time of this migration) from being corrected again, and so a
-- second run inserts nothing.
--
-- The price of the correction, first that applies: (1) the highest attempt of a row of the same alias, con_id and
-- session_day marked within that day, copied; (2) an option (rd.option_conid_r1): obs.option_eod of the day, the mid
-- of bid and ask, else last; (3) a stock (settings.underlying con_id, the instrument holding that ibkr_conid): the close
-- of rd.price_bar_r1 basis trades of the day; (4) basis none, status no_data, no price.
INSERT INTO account.position_mark (capture_id, alias, marked_at, session_day, con_id, attempt, currency, price, basis,
                                   bid, ask, last, close, market_data_type, status)
WITH top AS (
    SELECT DISTINCT ON (capture_id, con_id) *
    FROM account.position_mark
    ORDER BY capture_id, con_id, attempt DESC
),
wrong AS (
    SELECT * FROM top
    WHERE session_day BETWEEN DATE '2026-11-10' AND DATE '2026-12-11'
      AND marked_at < TIMESTAMPTZ '2026-12-13 00:00:00+00'
      AND (marked_at AT TIME ZONE CASE WHEN currency = 'JPY' THEN 'Asia/Tokyo' ELSE 'America/New_York' END)::date > session_day
)
SELECT w.capture_id, w.alias, now(), w.session_day, w.con_id, w.attempt + 1, w.currency,
       CASE WHEN s.capture_id IS NOT NULL THEN s.price
            WHEN o.conid IS NOT NULL THEN o.price
            WHEN b.close IS NOT NULL THEN b.close END,
       CASE WHEN s.capture_id IS NOT NULL THEN s.basis
            WHEN o.conid IS NOT NULL OR b.close IS NOT NULL THEN 'close' ELSE 'none' END,
       s.bid, s.ask, s.last,
       CASE WHEN s.capture_id IS NOT NULL THEN s.close
            WHEN o.conid IS NULL THEN b.close END,
       COALESCE(s.market_data_type, 0),
       CASE WHEN s.capture_id IS NOT NULL THEN s.status
            WHEN o.conid IS NOT NULL OR b.close IS NOT NULL THEN 'ok' ELSE 'no_data' END
FROM wrong w
LEFT JOIN LATERAL (
    SELECT p.* FROM account.position_mark p
    WHERE p.alias = w.alias AND p.con_id = w.con_id AND p.session_day = w.session_day
      AND (p.marked_at AT TIME ZONE CASE WHEN p.currency = 'JPY' THEN 'Asia/Tokyo' ELSE 'America/New_York' END)::date = p.session_day
    ORDER BY p.attempt DESC, p.marked_at DESC
    LIMIT 1
) s ON true
LEFT JOIN LATERAL (
    SELECT c.conid,
           CASE WHEN e.bid IS NOT NULL AND e.ask IS NOT NULL THEN (e.bid + e.ask) / 2 ELSE e.last END AS price
    FROM rd.option_conid_r1 c
    JOIN obs.option_eod e ON e.instrument_id = c.instrument_id AND e.session_day = w.session_day
    WHERE s.capture_id IS NULL AND c.conid = w.con_id
      AND ((e.bid IS NOT NULL AND e.ask IS NOT NULL) OR e.last IS NOT NULL)
    ORDER BY e.received_at DESC
    LIMIT 1
) o ON true
LEFT JOIN LATERAL (
    SELECT pb.close::numeric AS close
    FROM (SELECT DISTINCT ON (name_key) con_id FROM settings.underlying ORDER BY name_key, set_at DESC, id DESC) u
    JOIN master.instrument_identifier d ON d.scheme = 'ibkr_conid' AND d.valid_to IS NULL AND d.value = u.con_id::text
    JOIN master.instrument i ON i.instrument_id = d.instrument_id AND i.instrument_type = 'stock'
    JOIN rd.price_bar_r1 pb ON pb.instrument_id = i.instrument_id AND pb.basis = 'trades' AND pb.session_day = w.session_day
    WHERE s.capture_id IS NULL AND o.conid IS NULL AND u.con_id = w.con_id AND pb.close IS NOT NULL
    ORDER BY pb.adjust_epoch DESC
    LIMIT 1
) b ON true;

-- +goose Down
-- The correction rows are not removed: the table is insert-only and a later reader may already have used them.
SELECT 1;
