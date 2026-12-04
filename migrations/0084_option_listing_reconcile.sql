-- +goose Up
-- R-optdesk-121: the pre-open IBKR listing is kept as the day's truth and compared with the contract cache.
-- master.option_listing holds one row per listed contract of each (underlying, expiry, class, right) answer of a
-- session day; the same answer written twice leaves one row. master.option_capture_exclusion marks the capture of an
-- instrument wrong from a session day on (its terms changed). master.option_contract.retired_at is set when a fully
-- listed group no longer shows the contract; the plan, the gap pass and the pull skip it. ot_w_master closes a
-- terms version (UPDATE of valid_to) and reads the columns it copies into the next one; the roles follow 0011 and
-- 0032: the writer of the terms is ot_w_master, the writer of the option rows ot_w_option_open.
CREATE TABLE master.option_listing (
    session_day   date        NOT NULL,
    underlying_id bigint      NOT NULL REFERENCES master.instrument (instrument_id),
    expiry        date        NOT NULL,
    class         text        NOT NULL,
    "right"       char(1)     NOT NULL,
    conid         bigint      NOT NULL,
    strike        numeric     NOT NULL,
    multiplier    numeric     NOT NULL,
    deliverable   text        NOT NULL DEFAULT '',
    listed_at     timestamptz NOT NULL,
    PRIMARY KEY (session_day, underlying_id, expiry, class, "right", conid),
    CONSTRAINT option_listing_right_ck CHECK ("right" IN ('C', 'P')),
    CONSTRAINT option_listing_class_ck CHECK (class <> '')
);

CREATE TABLE master.option_capture_exclusion (
    instrument_id    bigint      NOT NULL REFERENCES master.instrument (instrument_id),
    from_session_day date        NOT NULL,
    reason           text        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (instrument_id, from_session_day)
);

ALTER TABLE master.option_contract ADD COLUMN retired_at timestamptz;

ALTER TABLE master.option_listing OWNER TO ot_owner;
ALTER TABLE master.option_capture_exclusion OWNER TO ot_owner;

GRANT INSERT, UPDATE, SELECT ON master.option_listing TO ot_w_option_open;
GRANT INSERT, SELECT ON master.option_capture_exclusion TO ot_w_master;
GRANT UPDATE (valid_to) ON master.option_terms TO ot_w_master;
GRANT SELECT (terms_version_id, "right", strike, strike_currency, multiplier, expiration_date, exercise_style,
              settlement_type, valid_from) ON master.option_terms TO ot_w_master;

-- +goose Down
REVOKE SELECT (terms_version_id, "right", strike, strike_currency, multiplier, expiration_date, exercise_style,
               settlement_type, valid_from) ON master.option_terms FROM ot_w_master;
REVOKE UPDATE (valid_to) ON master.option_terms FROM ot_w_master;
ALTER TABLE master.option_contract DROP COLUMN retired_at;
DROP TABLE master.option_capture_exclusion;
DROP TABLE master.option_listing;
