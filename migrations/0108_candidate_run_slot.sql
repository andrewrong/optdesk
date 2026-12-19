-- +goose Up
-- candidates.run_slot: one row per (session_day, slot) that has a candidate run. The writer inserts the claim and the
-- rows of the run in one transaction, so two processes that run the same slot (an old and a new scheduler during a
-- deploy) leave one run_id: the second claim conflicts and its rows are not written. Insert-only like the rows.
CREATE TABLE candidates.run_slot (
    session_day date        NOT NULL,
    slot        text        NOT NULL,
    run_id      text        NOT NULL,
    claimed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_day, slot)
);

ALTER TABLE candidates.run_slot OWNER TO ot_owner;
GRANT INSERT, SELECT ON candidates.run_slot TO ot_w_candidate;

-- +goose Down
DROP TABLE candidates.run_slot;
