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

INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
SELECT i.instrument_id, 'sym_yfinance', i.symbol, now()
FROM master.instrument i
WHERE i.instrument_type IN ('stock', 'etf') AND i.currency IN ('USD', 'JPY') AND i.symbol <> ''
  AND NOT EXISTS (SELECT 1 FROM master.instrument_identifier d
                  WHERE d.instrument_id = i.instrument_id AND d.scheme = 'sym_yfinance' AND d.valid_to IS NULL);

-- +goose Down
DELETE FROM master.instrument_identifier WHERE scheme IN ('sym_fred', 'sym_yfinance');
