-- +goose Up
-- The candidate store derives the currency of a row with a null currency from rd.instrument_r1 at read time
-- (R-optdesk-126). ot_ro_pages already reads the view (0010); the candidate role needs it too. GRANT is idempotent.
GRANT SELECT ON rd.instrument_r1 TO ot_w_candidate;

-- +goose Down
REVOKE SELECT ON rd.instrument_r1 FROM ot_w_candidate;
