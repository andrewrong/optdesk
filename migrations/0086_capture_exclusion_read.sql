-- +goose Up
-- R-optdesk-124: option_candidates reads master.option_capture_exclusion (R-optdesk-121) with the pages role.
GRANT USAGE ON SCHEMA master TO ot_ro_pages;
GRANT SELECT ON master.option_capture_exclusion TO ot_ro_pages;

-- +goose Down
REVOKE SELECT ON master.option_capture_exclusion FROM ot_ro_pages;
