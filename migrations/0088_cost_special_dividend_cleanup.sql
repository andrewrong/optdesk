-- +goose Up
-- R-optdesk-128 (owner 12-05): COST paid a 30 USD special dividend, ex 2026-11-24. IBKR lowered the strikes by 30 and
-- kept the conids, so an option bound before that day carries a strike label 30 too high for the captures of the
-- session days 2026-11-24 to 2026-12-04. The affected set is the COST option instruments whose current conid was bound
-- before the ex day (New York midnight) and whose current terms expire on or after it. For that set the capture, quote,
-- plan and candidate rows of the window are deleted, and so are the contract cache rows, both identifiers and the
-- capture exclusions: the next pre-open listing finds no binding for the conid and creates the instrument again with the
-- new strike. The current terms version is closed, not deleted: earlier option_eod rows keep their terms_version_id.
-- The instruments stay for the history before 11-24. Other symbols, other days, instruments bound on or after the ex
-- day and instruments that expired before it are not touched. The set is read from the identifiers and the open terms,
-- which this migration removes and closes, so a second run finds an empty set and deletes nothing. It runs as the
-- administrator (goose at deploy), which owns every table here.
CREATE TEMPORARY TABLE cost_cleanup_0088 ON COMMIT DROP AS
SELECT i.instrument_id
FROM master.instrument i
WHERE i.instrument_type = 'option'
  AND i.symbol LIKE 'COST %'
  AND EXISTS (SELECT 1 FROM master.instrument_identifier d
              WHERE d.instrument_id = i.instrument_id AND d.scheme = 'ibkr_conid' AND d.valid_to IS NULL
                AND d.valid_from < timestamp '2026-11-24 00:00:00' AT TIME ZONE 'America/New_York')
  AND EXISTS (SELECT 1 FROM master.option_terms t
              WHERE t.instrument_id = i.instrument_id AND t.valid_to IS NULL AND t.expiration_date >= date '2026-11-24');

DELETE FROM obs.option_open WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM obs.option_eod WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM obs.option_day WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM obs.quote_snapshot WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM plan.option_open_item WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM candidates.option_candidate WHERE session_day BETWEEN date '2026-11-24' AND date '2026-12-04'
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);

DELETE FROM master.option_capture_exclusion WHERE instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM master.option_contract WHERE instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
DELETE FROM master.instrument_identifier WHERE scheme IN ('ibkr_conid', 'osi')
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);
UPDATE master.option_terms SET valid_to = now() WHERE valid_to IS NULL
  AND instrument_id IN (SELECT instrument_id FROM cost_cleanup_0088);

-- +goose Down
-- Empty: deleted rows cannot be restored, and the data they held was wrong (a strike label 30 too high).
SELECT 1;
