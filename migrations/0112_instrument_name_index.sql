-- +goose Up
-- rd.instrument_r1 and rd.stock_id_r1 are read by instrument_type and name, and master.instrument has no index for
-- that, so each read scanned the whole table, mostly option contracts. Only an index is added.
CREATE INDEX instrument_type_name ON master.instrument (instrument_type, name);

-- +goose Down
DROP INDEX master.instrument_type_name;
