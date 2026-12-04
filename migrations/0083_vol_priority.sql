-- +goose Up
-- R-optdesk-110: the priority table of the volatility indices. VIX, VXN, RVX and VIX3M are read per day from the
-- preferred source: a FRED series in obs.series_point or an IBKR index in obs.price_bar. obs.vol_metric lists the
-- logical metrics; obs.vol_priority gives each metric its sources in order. source_key is the FRED series id
-- (VIXCLS, VXNCLS, RVXCLS, VXVCLS) or the name of the index instrument (the IBKR symbol). UNIQUE (metric, priority)
-- is DEFERRABLE INITIALLY DEFERRED, so one UPDATE statement can swap the two priorities of a metric. A source other
-- than fred or ibkr, a metric that does not exist and a priority below 1 are refused. Both tables are owned by
-- ot_owner; the roles read through the rd views and nothing else. Initial order fred (1) then ibkr (2).
CREATE SCHEMA IF NOT EXISTS obs;
CREATE SCHEMA IF NOT EXISTS rd;

CREATE TABLE obs.vol_metric (
    metric text PRIMARY KEY
);

CREATE TABLE obs.vol_priority (
    metric     text    NOT NULL REFERENCES obs.vol_metric (metric),
    source     text    NOT NULL,
    source_key text    NOT NULL,
    priority   integer NOT NULL,
    PRIMARY KEY (metric, source),
    CONSTRAINT vol_priority_source_ck CHECK (source IN ('fred', 'ibkr')),
    CONSTRAINT vol_priority_priority_ck CHECK (priority >= 1),
    CONSTRAINT vol_priority_order_uq UNIQUE (metric, priority) DEFERRABLE INITIALLY DEFERRED
);

INSERT INTO obs.vol_metric (metric) VALUES ('VIX'), ('VXN'), ('RVX'), ('VIX3M');
INSERT INTO obs.vol_priority (metric, source, source_key, priority) VALUES
    ('VIX', 'fred', 'VIXCLS', 1), ('VIX', 'ibkr', 'VIX', 2),
    ('VXN', 'fred', 'VXNCLS', 1), ('VXN', 'ibkr', 'VXN', 2),
    ('RVX', 'fred', 'RVXCLS', 1), ('RVX', 'ibkr', 'RVX', 2),
    ('VIX3M', 'fred', 'VXVCLS', 1), ('VIX3M', 'ibkr', 'VIX3M', 2);

ALTER TABLE obs.vol_metric OWNER TO ot_owner;
ALTER TABLE obs.vol_priority OWNER TO ot_owner;

CREATE VIEW rd.vol_priority_r1 AS
SELECT metric, source, source_key, priority
FROM obs.vol_priority;

-- One row per metric, source and day that has a value: the FRED points with a value, and the closes of the trades
-- bars of the index instrument named by source_key.
CREATE VIEW rd.vol_source_day_r1 AS
SELECT p.metric, p.source, p.priority, s.observation_date AS day, s.value::numeric AS value
FROM obs.vol_priority p
JOIN rd.series_point_r1 s ON s.series_id = p.source_key
WHERE p.source = 'fred' AND s.value IS NOT NULL
UNION ALL
SELECT p.metric, p.source, p.priority, b.session_day AS day, b.close::numeric AS value
FROM obs.vol_priority p
JOIN master.instrument i ON i.instrument_type = 'index' AND i.name = p.source_key
JOIN rd.price_bar_r1 b ON b.instrument_id = i.instrument_id AND b.basis = 'trades'
WHERE p.source = 'ibkr' AND b.close IS NOT NULL;

ALTER VIEW rd.vol_priority_r1 OWNER TO ot_owner;
ALTER VIEW rd.vol_source_day_r1 OWNER TO ot_owner;

GRANT USAGE ON SCHEMA rd TO ot_runner, ot_ro_pages, ot_w_datacheck;
GRANT SELECT ON rd.vol_priority_r1, rd.vol_source_day_r1 TO ot_runner, ot_ro_pages, ot_w_datacheck;

-- +goose Down
REVOKE SELECT ON rd.vol_priority_r1, rd.vol_source_day_r1 FROM ot_runner, ot_ro_pages, ot_w_datacheck;
DROP VIEW rd.vol_source_day_r1;
DROP VIEW rd.vol_priority_r1;
DROP TABLE obs.vol_priority;
DROP TABLE obs.vol_metric;
