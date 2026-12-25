-- +goose Up
-- The computed items of the work ledger (docs/contracts/store/workitem.md): the hash of the inputs an item was computed
-- from and the version of its formula. Both are NULL for every other item and for the rows stored before.
ALTER TABLE ops.work_item
    ADD COLUMN input_hash      text,
    ADD COLUMN formula_version integer;

-- The two new columns go last: CREATE OR REPLACE VIEW keeps the owner and the grants.
CREATE OR REPLACE VIEW rd.work_item_r1 AS
SELECT dataset_id, subject_key, day, state, attempts, next_try_at, deadline, last_try_at, source_reply, first_none_at,
    last_none_at, input_hash, formula_version
FROM ops.work_item;

-- +goose Down
-- A view cannot lose columns by CREATE OR REPLACE.
DROP VIEW rd.work_item_r1;
CREATE VIEW rd.work_item_r1 AS
SELECT dataset_id, subject_key, day, state, attempts, next_try_at, deadline, last_try_at, source_reply, first_none_at,
    last_none_at
FROM ops.work_item;
ALTER VIEW rd.work_item_r1 OWNER TO ot_owner;
GRANT SELECT ON rd.work_item_r1 TO ot_ro_pages, ot_runner;

ALTER TABLE ops.work_item
    DROP COLUMN input_hash,
    DROP COLUMN formula_version;
