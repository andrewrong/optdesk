-- +goose Up
-- Reads filter obs.option_eod by underlying_id and a session_day range, and account.position by alias and
-- session_day; the existing indexes serve neither. On the hypertable the index is created on every existing chunk
-- and on every later one. Only indexes are added.
CREATE INDEX option_eod_underlying_day ON obs.option_eod (underlying_id, session_day);
CREATE INDEX position_alias_day ON account.position (alias, session_day);

-- +goose Down
DROP INDEX obs.option_eod_underlying_day;
DROP INDEX account.position_alias_day;
