-- +goose Up
-- Run by ot_owner. R-optdesk-264: 4063 (Shin-Etsu, JPY) is two rows of master.instrument (2406 and 2407 on the live
-- database; rd.stock and rd.instrument_r1 show two identical rows). 0103 gave sym_yfinance to one of them only, so the
-- yfinance bars went to 2406 and compute_figures_jp found no input on either. This migration merges every group of
-- stock/etf instruments that share (currency, symbol): the known group is JP 4063; any other group found at run time is
-- merged the same way (the live database was checked for others before this file was written; a group found now is
-- merged too, and none is listed here because the rule is the same for all).
--
-- The kept instrument of a group is, in order: the holder of a current ibkr_conid 13905438 (4063); the holder of a
-- current sym_yfinance (2406 for 4063, which has the latest bars); the holder of any current ibkr_conid; the smallest id.
-- For each other instrument of the group:
--   1. obs.price_bar: of two rows with the same (basis, adjust_epoch, session_day) the ibkr row is kept, else the newer
--      received_at, else the row of the kept instrument; the other row is deleted.
--   2. master.instrument_identifier: a current row whose scheme the kept instrument already holds as a current row is
--      closed (valid_to = now()); then every row moves to the kept instrument, which so gets both sym_yfinance and the
--      IBKR con_id.
--   3. Every other table of the database with a column instrument_id or underlying_id, or a foreign key to
--      master.instrument (found in the catalog, so none is forgotten: master.stock, option terms, obs and candidate
--      tables and the like), moves to the kept instrument; a row that would repeat a unique key (without a partial
--      predicate) of the kept instrument's rows is deleted instead. The schema settings is not touched: its tables are
--      versions that are only added (settings.underlying keeps its rows, ids 36 and 45 of JP:4063 stay).
--   4. The merged instrument is deleted.
-- Then a unique index allows one stock or etf per (currency, symbol). A second run finds no group and creates nothing.
-- +goose StatementBegin
DO $merge$
DECLARE
    g    record;
    k    bigint;
    l    bigint;
    col  record;
    ix   record;
    cond text;
BEGIN
    FOR g IN
        SELECT currency, symbol FROM master.instrument
        WHERE instrument_type IN ('stock', 'etf') AND symbol <> ''
        GROUP BY currency, symbol HAVING count(*) > 1
        ORDER BY currency, symbol
    LOOP
        SELECT i.instrument_id INTO k
        FROM master.instrument i
        WHERE i.instrument_type IN ('stock', 'etf') AND i.currency = g.currency AND i.symbol = g.symbol
        ORDER BY EXISTS (SELECT 1 FROM master.instrument_identifier d WHERE d.instrument_id = i.instrument_id
                         AND d.scheme = 'ibkr_conid' AND d.value = '13905438' AND d.valid_to IS NULL) DESC,
                 EXISTS (SELECT 1 FROM master.instrument_identifier d WHERE d.instrument_id = i.instrument_id
                         AND d.scheme = 'sym_yfinance' AND d.valid_to IS NULL) DESC,
                 EXISTS (SELECT 1 FROM master.instrument_identifier d WHERE d.instrument_id = i.instrument_id
                         AND d.scheme = 'ibkr_conid' AND d.valid_to IS NULL) DESC,
                 i.instrument_id
        LIMIT 1;

        FOR l IN
            SELECT i.instrument_id FROM master.instrument i
            WHERE i.instrument_type IN ('stock', 'etf') AND i.currency = g.currency AND i.symbol = g.symbol
              AND i.instrument_id <> k
            ORDER BY i.instrument_id
        LOOP
            -- 1. bars
            DELETE FROM obs.price_bar o
            USING obs.price_bar b
            WHERE o.instrument_id = k AND b.instrument_id = l
              AND o.basis = b.basis AND o.adjust_epoch = b.adjust_epoch AND o.session_day = b.session_day
              AND (b.source = 'ibkr', b.received_at) > (o.source = 'ibkr', o.received_at);
            DELETE FROM obs.price_bar b
            USING obs.price_bar o
            WHERE b.instrument_id = l AND o.instrument_id = k
              AND o.basis = b.basis AND o.adjust_epoch = b.adjust_epoch AND o.session_day = b.session_day;

            -- 2. identifiers
            UPDATE master.instrument_identifier d SET valid_to = now()
            WHERE d.instrument_id = l AND d.valid_to IS NULL
              AND EXISTS (SELECT 1 FROM master.instrument_identifier e
                          WHERE e.instrument_id = k AND e.scheme = d.scheme AND e.valid_to IS NULL);
            UPDATE master.instrument_identifier SET instrument_id = k WHERE instrument_id = l;

            -- 3. every other reference
            FOR col IN
                SELECT n.nspname AS sch, c.relname AS rel, c.oid AS relid, a.attname AS att, a.attnum AS num
                FROM pg_attribute a
                JOIN pg_class c ON c.oid = a.attrelid
                JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE c.relkind IN ('r', 'p') AND a.attnum > 0 AND NOT a.attisdropped
                  AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'settings', 'meta')
                  AND n.nspname NOT LIKE '\_timescaledb%' AND n.nspname NOT LIKE 'pg\_toast%'
                  AND NOT (n.nspname = 'master' AND c.relname IN ('instrument', 'instrument_identifier'))
                  AND (a.attname IN ('instrument_id', 'underlying_id')
                       OR EXISTS (SELECT 1 FROM pg_constraint f
                                  WHERE f.conrelid = c.oid AND f.contype = 'f'
                                    AND f.confrelid = 'master.instrument'::regclass
                                    AND f.conkey = ARRAY[a.attnum]))
                ORDER BY n.nspname, c.relname, a.attname
            LOOP
                FOR ix IN
                    SELECT ARRAY(SELECT x.attname::text FROM pg_attribute x
                                 WHERE x.attrelid = i.indrelid AND x.attnum = ANY (i.indkey::int2[])
                                   AND x.attnum <> col.num) AS others
                    FROM pg_index i
                    WHERE i.indrelid = col.relid AND i.indisunique AND i.indpred IS NULL AND i.indexprs IS NULL
                      AND col.num = ANY (i.indkey::int2[])
                LOOP
                    SELECT coalesce(string_agg(format('y.%1$I IS NOT DISTINCT FROM x.%1$I', o), ' AND '), 'true')
                    INTO cond FROM unnest(ix.others) AS o;
                    EXECUTE format('DELETE FROM %1$I.%2$I x WHERE x.%3$I = $1 AND EXISTS (SELECT 1 FROM %1$I.%2$I y WHERE y.%3$I = $2 AND %4$s)',
                                   col.sch, col.rel, col.att, cond) USING l, k;
                END LOOP;
                EXECUTE format('UPDATE %1$I.%2$I SET %3$I = $1 WHERE %3$I = $2', col.sch, col.rel, col.att) USING k, l;
            END LOOP;

            -- 4. the merged instrument
            DELETE FROM master.instrument WHERE instrument_id = l;
        END LOOP;
    END LOOP;
END
$merge$;
-- +goose StatementEnd

-- One stock or etf per currency (the market of a stock follows it: USD US, JPY JP, EUR EU) and symbol.
CREATE UNIQUE INDEX IF NOT EXISTS instrument_stock_symbol_uq ON master.instrument (currency, symbol)
    WHERE instrument_type IN ('stock', 'etf') AND symbol <> '';

-- +goose Down
-- A data merge is not undone; only the index goes.
DROP INDEX IF EXISTS master.instrument_stock_symbol_uq;
