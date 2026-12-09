-- +goose Up
-- R-optdesk-197: a key the runner ended without running because its input key is unfillable (run reason
-- 'input_unfillable:<dataset>') is unfillable too, like window_passed and outage. Only the view changes.
CREATE OR REPLACE VIEW rd.coverage_day_r1 AS
WITH expected AS (
    SELECT DISTINCT session_day, dataset_id, subject_key
    FROM ops.capture_expected_key
),
first_present AS (
    SELECT dataset_id, subject_key, min(session_day) AS first_day
    FROM ops.capture_present
    WHERE status = 'present'
    GROUP BY dataset_id, subject_key
),
newest_run AS (
    SELECT DISTINCT ON (r.session_day, r.dataset_id, r.subject_key)
           r.session_day, r.dataset_id, r.subject_key, r.status, r.error_code, r.reason_code
    FROM ops.capture_run r
    JOIN ops.capture_present p
      ON p.session_day = r.session_day AND p.dataset_id = r.dataset_id AND p.subject_key = r.subject_key
    WHERE p.status = 'no_value'
    ORDER BY r.session_day, r.dataset_id, r.subject_key, r.finished_at DESC NULLS FIRST, r.run_id DESC
),
keyed AS (
    SELECT e.session_day, e.dataset_id, e.subject_key,
           CASE
               WHEN f.first_day IS NOT NULL AND e.session_day < f.first_day THEN 'n_a'
               WHEN p.status IS NULL THEN 'missing'
               WHEN p.status = 'present' THEN 'ok'
               WHEN n.session_day IS NOT NULL AND (n.reason_code IN ('window_passed', 'outage') OR n.reason_code LIKE 'input\_unfillable:%') THEN 'unfillable'
               WHEN n.session_day IS NOT NULL AND n.reason_code = 'partial' THEN 'partial'
               WHEN n.session_day IS NOT NULL
                    AND (n.status <> 'done' OR n.error_code <> '' OR n.reason_code IN ('expired', 'crashed_repeatedly'))
                    THEN 'expired'
               ELSE 'no_value'
           END AS state,
           (n.session_day IS NOT NULL AND n.reason_code = 'missed_window') AS missed
    FROM expected e
    LEFT JOIN first_present f
      ON f.dataset_id = e.dataset_id AND f.subject_key = e.subject_key
    LEFT JOIN ops.capture_present p
      ON p.session_day = e.session_day AND p.dataset_id = e.dataset_id AND p.subject_key = e.subject_key
    LEFT JOIN newest_run n
      ON n.session_day = e.session_day AND n.dataset_id = e.dataset_id AND n.subject_key = e.subject_key
)
SELECT session_day,
       dataset_id,
       (count(*) FILTER (WHERE state <> 'n_a'))::int          AS keys,
       (count(*) FILTER (WHERE state = 'ok'))::int            AS ok,
       (count(*) FILTER (WHERE state = 'no_value'))::int      AS no_value,
       (count(*) FILTER (WHERE state = 'expired'))::int       AS expired,
       (count(*) FILTER (WHERE state = 'missing'))::int       AS missing,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'missing'))[1:20],
                ARRAY[]::text[])                              AS missing_keys,
       (count(*) FILTER (WHERE state = 'n_a'))::int           AS n_a,
       (count(*) FILTER (WHERE state = 'partial'))::int       AS partial,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'no_value' AND missed))[1:20],
                ARRAY[]::text[])                              AS missed_keys,
       (count(*) FILTER (WHERE state = 'unfillable'))::int    AS unfillable,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'unfillable'))[1:20],
                ARRAY[]::text[])                              AS unfillable_keys
FROM keyed
GROUP BY session_day, dataset_id;

-- +goose Down
-- Back to the 0098 definition: only the reasons that count as unfillable change.
CREATE OR REPLACE VIEW rd.coverage_day_r1 AS
WITH expected AS (
    SELECT DISTINCT session_day, dataset_id, subject_key
    FROM ops.capture_expected_key
),
first_present AS (
    SELECT dataset_id, subject_key, min(session_day) AS first_day
    FROM ops.capture_present
    WHERE status = 'present'
    GROUP BY dataset_id, subject_key
),
newest_run AS (
    SELECT DISTINCT ON (r.session_day, r.dataset_id, r.subject_key)
           r.session_day, r.dataset_id, r.subject_key, r.status, r.error_code, r.reason_code
    FROM ops.capture_run r
    JOIN ops.capture_present p
      ON p.session_day = r.session_day AND p.dataset_id = r.dataset_id AND p.subject_key = r.subject_key
    WHERE p.status = 'no_value'
    ORDER BY r.session_day, r.dataset_id, r.subject_key, r.finished_at DESC NULLS FIRST, r.run_id DESC
),
keyed AS (
    SELECT e.session_day, e.dataset_id, e.subject_key,
           CASE
               WHEN f.first_day IS NOT NULL AND e.session_day < f.first_day THEN 'n_a'
               WHEN p.status IS NULL THEN 'missing'
               WHEN p.status = 'present' THEN 'ok'
               WHEN n.session_day IS NOT NULL AND n.reason_code IN ('window_passed', 'outage') THEN 'unfillable'
               WHEN n.session_day IS NOT NULL AND n.reason_code = 'partial' THEN 'partial'
               WHEN n.session_day IS NOT NULL
                    AND (n.status <> 'done' OR n.error_code <> '' OR n.reason_code IN ('expired', 'crashed_repeatedly'))
                    THEN 'expired'
               ELSE 'no_value'
           END AS state,
           (n.session_day IS NOT NULL AND n.reason_code = 'missed_window') AS missed
    FROM expected e
    LEFT JOIN first_present f
      ON f.dataset_id = e.dataset_id AND f.subject_key = e.subject_key
    LEFT JOIN ops.capture_present p
      ON p.session_day = e.session_day AND p.dataset_id = e.dataset_id AND p.subject_key = e.subject_key
    LEFT JOIN newest_run n
      ON n.session_day = e.session_day AND n.dataset_id = e.dataset_id AND n.subject_key = e.subject_key
)
SELECT session_day,
       dataset_id,
       (count(*) FILTER (WHERE state <> 'n_a'))::int          AS keys,
       (count(*) FILTER (WHERE state = 'ok'))::int            AS ok,
       (count(*) FILTER (WHERE state = 'no_value'))::int      AS no_value,
       (count(*) FILTER (WHERE state = 'expired'))::int       AS expired,
       (count(*) FILTER (WHERE state = 'missing'))::int       AS missing,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'missing'))[1:20],
                ARRAY[]::text[])                              AS missing_keys,
       (count(*) FILTER (WHERE state = 'n_a'))::int           AS n_a,
       (count(*) FILTER (WHERE state = 'partial'))::int       AS partial,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'no_value' AND missed))[1:20],
                ARRAY[]::text[])                              AS missed_keys,
       (count(*) FILTER (WHERE state = 'unfillable'))::int    AS unfillable,
       COALESCE((array_agg(subject_key ORDER BY subject_key) FILTER (WHERE state = 'unfillable'))[1:20],
                ARRAY[]::text[])                              AS unfillable_keys
FROM keyed
GROUP BY session_day, dataset_id;

