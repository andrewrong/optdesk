-- +goose Up
-- Read views of the 13F filings (migrations/0113_thirteenf.sql) for the web site and for checking them: the cover of
-- each filing with its other included managers as one JSON array, and every holding row with the report period of its
-- filing. Both run with the rights of their owner, so ot_ro_pages needs nothing on the masters tables.
CREATE SCHEMA IF NOT EXISTS rd;

CREATE VIEW rd.master_filing_r1 AS
SELECT f.cik, f.accession, f.form, f.period, f.filing_date, f.accepted_at, f.is_amendment, f.amendment_no,
       f.amendment_type, f.report_type, f.manager_name, f.table_entry_total, f.table_value_total, f.fetched_at,
       coalesce((SELECT jsonb_agg(jsonb_build_object('seq', m.seq, 'name', m.name, 'cik', m.manager_cik,
                                                     'file_number', m.file_number) ORDER BY m.seq)
                 FROM masters.filing_manager m WHERE m.cik = f.cik AND m.accession = f.accession),
                '[]'::jsonb) AS managers
FROM masters.filing f;

CREATE VIEW rd.master_holding_r1 AS
SELECT h.cik, h.accession, f.period, h.row_no, h.issuer, h.class, h.cusip, h.value_usd, h.amount, h.amount_type,
       h.put_call, h.discretion, h.other_managers, h.voting_sole, h.voting_shared, h.voting_none
FROM masters.holding h
JOIN masters.filing f ON f.cik = h.cik AND f.accession = h.accession;

ALTER VIEW rd.master_filing_r1 OWNER TO ot_owner;
ALTER VIEW rd.master_holding_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA rd TO ot_ro_pages;
GRANT SELECT ON rd.master_filing_r1, rd.master_holding_r1 TO ot_ro_pages;

-- +goose Down
-- USAGE on schema rd stays granted (shared with other objects).
REVOKE SELECT ON rd.master_filing_r1, rd.master_holding_r1 FROM ot_ro_pages;
DROP VIEW rd.master_holding_r1;
DROP VIEW rd.master_filing_r1;
