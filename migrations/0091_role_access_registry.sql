-- +goose Up
-- Run by ot_owner. R-optdesk-175: the grants equal the registry accessRegistry of internal/store/setup/access.go.
-- Three differences between the grants of 0002 to 0090 and the registry:
--  * ot_w_quote_snapshot writes obs.quote_snapshot and the registry makes a written table readable by its writer
--    (read only; the write stays INSERT);
--  * ot_w_option_open writes plan.option_open_item and is to read it too (SELECT added);
--  * ot_ro_pages holds SELECT on master.instrument and master.instrument_identifier (0008) but no USAGE on schema
--    master, so the grants never worked and the pages read the rd views only. They are taken back.
-- ot_w_option_eod, ot_w_quote_snapshot, ot_w_recon and ot_w_alerts read nothing in rd, so they get no USAGE on it.
GRANT SELECT ON obs.quote_snapshot TO ot_w_quote_snapshot;
GRANT SELECT ON plan.option_open_item TO ot_w_option_open;
REVOKE SELECT ON master.instrument, master.instrument_identifier FROM ot_ro_pages;

-- +goose Down
GRANT SELECT ON master.instrument, master.instrument_identifier TO ot_ro_pages;
REVOKE SELECT ON obs.quote_snapshot FROM ot_w_quote_snapshot;
REVOKE SELECT ON plan.option_open_item FROM ot_w_option_open;
