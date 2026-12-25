-- +goose Up
-- R-optdesk-438. IBKR answers 0.190494 for a Japanese stock it has no implied volatility for; it was stored as a value.
-- Each such market.iv_ibkr reading of a Japanese stock or ETF (no index; US names may truly be near that number) gets a
-- next version in state missing_input, reason 5 (bad_input). The readers take the highest version of a day, so the old
-- row is kept and no longer read. The IV percentile, IV rank and vol edge of such a day get such a version too, every
-- day of them: the pages take the newest ok reading of some days back. So does their newest day of 6981 and 9501, whose
-- history held the placeholder: compute_figures recomputes a missing reading of the last sessions once after a start,
-- over it. Other older figures are not recomputed. A second run finds nothing to do.
CREATE TEMP TABLE iv_floor_fix ON COMMIT DROP AS
SELECT name, version, subject_kind, subject, day
FROM (
    SELECT DISTINCT ON (name, subject_kind, subject, day) name, version, subject_kind, subject, day, state, value
    FROM readings.reading
    WHERE name = 'market.iv_ibkr' AND subject_kind = 'underlying' AND subject IN (
        SELECT symbol FROM master.instrument WHERE currency = 'JPY' AND instrument_type IN ('stock', 'etf'))
    ORDER BY name, subject_kind, subject, day, version DESC
) newest
WHERE state = 'ok' AND abs(value - 0.190494) <= 0.000001;

INSERT INTO iv_floor_fix
SELECT name, version, subject_kind, subject, day
FROM (
    SELECT name, version, subject_kind, subject, day, state,
        day = max(day) OVER (PARTITION BY name, subject_kind, subject) AS is_newest_day
    FROM (
        SELECT DISTINCT ON (name, subject_kind, subject, day) name, version, subject_kind, subject, day, state
        FROM readings.reading
        WHERE name IN ('market.ivp_ibkr', 'market.ivr_ibkr', 'market.vol_edge') AND subject_kind = 'underlying'
        ORDER BY name, subject_kind, subject, day, version DESC
    ) versions
) figure
WHERE state = 'ok' AND (
    (subject_kind, subject, day) IN (SELECT subject_kind, subject, day FROM iv_floor_fix)
    OR (is_newest_day AND subject IN (SELECT subject FROM iv_floor_fix WHERE subject IN ('6981', '9501'))));

INSERT INTO readings.reading (name, version, subject_kind, subject, day, rev, value, unit, currency, state, reason_code,
    origin, cutoff, job_run_id, recorded_at, rows_sha256)
SELECT r.name, r.version + 1, r.subject_kind, r.subject, r.day, r.rev + 1, NULL, r.unit, r.currency, 'missing_input', 5,
    r.origin, r.cutoff, r.job_run_id, now(), r.rows_sha256
FROM readings.reading r
JOIN iv_floor_fix f USING (name, version, subject_kind, subject, day);

INSERT INTO readings.reading_input (name, version, subject_kind, subject, day, rev, ord, input_table, code_version,
    convention_version)
SELECT i.name, i.version + 1, i.subject_kind, i.subject, i.day, i.rev + 1, i.ord, i.input_table, i.code_version,
    i.convention_version
FROM readings.reading_input i
JOIN iv_floor_fix f USING (name, version, subject_kind, subject, day);

INSERT INTO readings.reading_input_key (name, version, subject_kind, subject, day, rev, ord, key_ord, input_key)
SELECT k.name, k.version + 1, k.subject_kind, k.subject, k.day, k.rev + 1, k.ord, k.key_ord, k.input_key
FROM readings.reading_input_key k
JOIN iv_floor_fix f USING (name, version, subject_kind, subject, day);

-- +goose Down
-- The added versions stay: they correct data, and the old rows were never changed.
