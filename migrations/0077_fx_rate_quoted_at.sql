-- +goose Up
-- Run by ot_owner. docs/design/data-repair-fx.md and the option income definition (R-optdesk-71): obs.fx_rate gains
-- quoted_at, the instant the rate was quoted (received_at is the first receipt and is never updated). Old rows take
-- received_at. ot_w_bar may UPDATE quoted_at (the intraday job refreshes today's row) and SELECT written_by (the
-- intraday upsert leaves a row the end-of-day job wrote). rd.fx_rate_r1 appends quoted_at after received_at.
ALTER TABLE obs.fx_rate ADD COLUMN quoted_at timestamptz;
UPDATE obs.fx_rate SET quoted_at = received_at;
ALTER TABLE obs.fx_rate ALTER COLUMN quoted_at SET NOT NULL;
ALTER TABLE obs.fx_rate ALTER COLUMN quoted_at SET DEFAULT now();

CREATE OR REPLACE VIEW rd.fx_rate_r1 AS
SELECT pair, rate_day, rate::text AS rate, source, received_at, quoted_at
FROM obs.fx_rate
WHERE status = 'ok';

GRANT SELECT (written_by) ON obs.fx_rate TO ot_w_bar;
GRANT SELECT (quoted_at), UPDATE (quoted_at) ON obs.fx_rate TO ot_w_bar;

-- +goose Down
REVOKE SELECT (quoted_at), UPDATE (quoted_at) ON obs.fx_rate FROM ot_w_bar;
REVOKE SELECT (written_by) ON obs.fx_rate FROM ot_w_bar;
DROP VIEW rd.fx_rate_r1;
ALTER TABLE obs.fx_rate DROP COLUMN quoted_at;
CREATE VIEW rd.fx_rate_r1 AS
SELECT pair, rate_day, rate::text AS rate, source, received_at
FROM obs.fx_rate
WHERE status = 'ok';
ALTER VIEW rd.fx_rate_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.fx_rate_r1 TO ot_w_bar;
GRANT SELECT ON rd.fx_rate_r1 TO ot_ro_pages;
