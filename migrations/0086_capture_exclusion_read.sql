-- +goose Up
-- R-optdesk-124: option_candidates reads master.option_capture_exclusion (R-optdesk-121) with the pages role, through
-- a view of rd: ot_ro_pages has no USAGE on schema master.
CREATE VIEW rd.option_capture_exclusion_r1 AS
SELECT instrument_id, from_session_day, reason
FROM master.option_capture_exclusion;

ALTER VIEW rd.option_capture_exclusion_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA rd TO ot_ro_pages;
GRANT SELECT ON rd.option_capture_exclusion_r1 TO ot_ro_pages;

-- +goose Down
DROP VIEW rd.option_capture_exclusion_r1;
