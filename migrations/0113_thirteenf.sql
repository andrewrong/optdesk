-- +goose Up
-- 13F filings as filed (internal/store/thirteenf): the cover, the other included managers and every holding row. A
-- filing does not change at SEC, so the tables are insert-only: ot_w_fundamental (made by internal/store/setup, the
-- role of the SEC figures) has SELECT and INSERT and no UPDATE, DELETE or TRUNCATE. No other role reads them yet.
-- cik is stored without leading zeros. row_no is the order of the row in the filing; rows of one cusip are all kept.
CREATE SCHEMA IF NOT EXISTS masters;

CREATE TABLE masters.filing (
    cik               text        NOT NULL,
    accession         text        NOT NULL,
    form              text        NOT NULL,
    period            date        NOT NULL,
    filing_date       date        NOT NULL,
    accepted_at       timestamptz,
    is_amendment      boolean     NOT NULL,
    amendment_no      integer     NOT NULL,
    amendment_type    text        NOT NULL,
    report_type       text        NOT NULL,
    manager_name      text        NOT NULL,
    table_entry_total integer     NOT NULL,
    table_value_total bigint      NOT NULL,
    fetched_at        timestamptz NOT NULL,
    PRIMARY KEY (cik, accession)
);

CREATE INDEX filing_cik_period ON masters.filing (cik, period);

CREATE TABLE masters.filing_manager (
    cik         text    NOT NULL,
    accession   text    NOT NULL,
    seq         integer NOT NULL,
    name        text    NOT NULL,
    manager_cik text    NOT NULL,
    file_number text    NOT NULL,
    PRIMARY KEY (cik, accession, seq),
    FOREIGN KEY (cik, accession) REFERENCES masters.filing (cik, accession)
);

CREATE TABLE masters.holding (
    cik            text      NOT NULL,
    accession      text      NOT NULL,
    row_no         integer   NOT NULL,
    issuer         text      NOT NULL,
    class          text      NOT NULL,
    cusip          text      NOT NULL,
    value_usd      bigint    NOT NULL,
    amount         bigint    NOT NULL,
    amount_type    text      NOT NULL,
    put_call       text      NOT NULL,
    discretion     text      NOT NULL,
    other_managers integer[] NOT NULL,
    voting_sole    bigint    NOT NULL,
    voting_shared  bigint    NOT NULL,
    voting_none    bigint    NOT NULL,
    PRIMARY KEY (cik, accession, row_no),
    FOREIGN KEY (cik, accession) REFERENCES masters.filing (cik, accession),
    CONSTRAINT holding_amount_type_ck CHECK (amount_type IN ('SH', 'PRN')),
    CONSTRAINT holding_put_call_ck CHECK (put_call IN ('', 'Put', 'Call'))
);

CREATE INDEX holding_cusip ON masters.holding (cusip);

ALTER SCHEMA masters OWNER TO ot_owner;
ALTER TABLE masters.filing OWNER TO ot_owner;
ALTER TABLE masters.filing_manager OWNER TO ot_owner;
ALTER TABLE masters.holding OWNER TO ot_owner;

GRANT USAGE ON SCHEMA masters TO ot_w_fundamental;
GRANT SELECT, INSERT ON masters.filing, masters.filing_manager, masters.holding TO ot_w_fundamental;

-- +goose Down
DROP TABLE masters.holding;
DROP TABLE masters.filing_manager;
DROP TABLE masters.filing;
DROP SCHEMA masters;
