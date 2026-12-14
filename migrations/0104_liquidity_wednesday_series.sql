-- +goose Up
-- Run by ot_owner.
-- Wednesday-point liquidity series (docs/contracts/jobs/fred_series.md): reserves, reverse repos, foreign official
-- repo pool and Federal Reserve notes are all as of Wednesday, so a weekly split of the balance sheet adds up.
INSERT INTO obs.series_definition (series_id, unit, currency, title, category, frequency, secondary_source)
VALUES
    ('WRBWFRBL',   'ccy_amount', 'USD', 'Reserve balances with Federal Reserve Banks (Wednesday level)', 'liquidity', 'weekly', ''),
    ('WLRRAL',     'ccy_amount', 'USD', 'Reverse repurchase agreements, total (Wednesday level)',        'liquidity', 'weekly', ''),
    ('WLRRAFOIAL', 'ccy_amount', 'USD', 'Reverse repurchase agreements with foreign official accounts (Wednesday level)', 'liquidity', 'weekly', ''),
    ('WLFN',       'ccy_amount', 'USD', 'Federal Reserve notes in circulation (Wednesday level)',        'liquidity', 'weekly', ''),
    ('RPONTTLD',   'ccy_amount', 'USD', 'Overnight repurchase agreements operations, total (standing repo facility use)', 'liquidity', 'daily', '')
ON CONFLICT (series_id) DO UPDATE
SET title = EXCLUDED.title, category = EXCLUDED.category, frequency = EXCLUDED.frequency,
    secondary_source = EXCLUDED.secondary_source;

-- +goose Down
DELETE FROM obs.series_definition WHERE series_id IN ('WRBWFRBL', 'WLRRAL', 'WLRRAFOIAL', 'WLFN', 'RPONTTLD');
