-- +goose Up
-- Run by ot_owner. R-optdesk-227: the identifier of each instrument at each source is a row of
-- master.instrument_identifier, with the value the code used until now. FRED: the H.10 series of fx USD.JPY (DEXJPUS,
-- the instrument is created when absent). yfinance: the symbol of every stock and ETF in USD or JPY, which is what
-- bars_refresh asked yfinance for (the contract symbol).
INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
SELECT 'fx', 'USD.JPY', 'JPY', '', '', 'active', 0.001, 1, now()
WHERE NOT EXISTS (SELECT 1 FROM master.instrument WHERE instrument_type = 'fx' AND name = 'USD.JPY');

INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
SELECT i.instrument_id, 'sym_fred', 'DEXJPUS', now()
FROM master.instrument i
WHERE i.instrument_type = 'fx' AND i.name = 'USD.JPY'
  AND NOT EXISTS (SELECT 1 FROM master.instrument_identifier d
                  WHERE d.instrument_id = i.instrument_id AND d.scheme = 'sym_fred' AND d.valid_to IS NULL);

-- A symbol shared by several stock/etf instruments (4063 JPY has two rows, only one with bars) gets one current
-- sym_yfinance row, because the key is (scheme, value, valid_from) and valid_from is the same now() for all. The chosen
-- instrument is, in order: the one holding a current ibkr_conid; else the one with the most obs.price_bar rows; else the
-- largest instrument_id. The other instruments get no sym_yfinance row. A symbol whose sym_yfinance value any
-- instrument already holds is skipped, so a second run inserts nothing.
INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
SELECT c.instrument_id, 'sym_yfinance', c.symbol, now()
FROM (
    SELECT DISTINCT ON (i.symbol) i.instrument_id, i.symbol
    FROM master.instrument i
    WHERE i.instrument_type IN ('stock', 'etf') AND i.currency IN ('USD', 'JPY') AND i.symbol <> ''
      AND NOT EXISTS (SELECT 1 FROM master.instrument_identifier d
                      WHERE d.scheme = 'sym_yfinance' AND d.value = i.symbol AND d.valid_to IS NULL)
    ORDER BY i.symbol,
             EXISTS (SELECT 1 FROM master.instrument_identifier k
                     WHERE k.instrument_id = i.instrument_id AND k.scheme = 'ibkr_conid' AND k.valid_to IS NULL) DESC,
             (SELECT count(*) FROM obs.price_bar b WHERE b.instrument_id = i.instrument_id) DESC,
             i.instrument_id DESC
) c
WHERE NOT EXISTS (SELECT 1 FROM master.instrument_identifier d
                  WHERE d.instrument_id = c.instrument_id AND d.scheme = 'sym_yfinance' AND d.valid_to IS NULL);

-- +goose Down
DELETE FROM master.instrument_identifier WHERE scheme IN ('sym_fred', 'sym_yfinance');
