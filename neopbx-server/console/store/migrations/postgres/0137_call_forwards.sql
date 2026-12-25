-- The call forwards of a person (#3187), which lie over the exceptions and
-- the rules of the statuses: a target for all calls, for unanswered ones and
-- for the ones while the extension is busy, each on or off.
CREATE TABLE call_forwards (
    extension_id BIGINT NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    forward_case TEXT NOT NULL CHECK (forward_case IN ('all', 'no_answer', 'busy')),
    enabled INTEGER NOT NULL DEFAULT 0,
    target_kind TEXT NOT NULL,
    target_id TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (extension_id, forward_case)
);

-- Their dial codes. A code that one of an administrator's starts, or that
-- starts one, goes in switched off, as the first free of #*210#, #*211#
-- and so on, which none of the new codes starts (0108).
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.all',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*21*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*21*')) = '*21*') THEN (SELECT '#*21' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*21' || t.tail) ORDER BY t.i LIMIT 1) ELSE '*21*' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*21*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*21*')) = '*21*') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.all');
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.all_off',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#21', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#21')) = '#21') THEN (SELECT '#*21' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*21' || t.tail) ORDER BY t.i LIMIT 1) ELSE '#21' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#21', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#21')) = '#21') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.all_off');
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.no_answer',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*61*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*61*')) = '*61*') THEN (SELECT '#*61' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*61' || t.tail) ORDER BY t.i LIMIT 1) ELSE '*61*' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*61*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*61*')) = '*61*') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.no_answer');
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.no_answer_off',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#61', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#61')) = '#61') THEN (SELECT '#*61' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*61' || t.tail) ORDER BY t.i LIMIT 1) ELSE '#61' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#61', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#61')) = '#61') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.no_answer_off');
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.busy',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*68*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*68*')) = '*68*') THEN (SELECT '#*68' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*68' || t.tail) ORDER BY t.i LIMIT 1) ELSE '*68*' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*68*', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*68*')) = '*68*') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.busy');
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '0#' UNION ALL SELECT i + 1, CAST(i + 1 AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'forward.busy_off',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#68', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#68')) = '#68') THEN (SELECT '#*68' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#*68' || t.tail) ORDER BY t.i LIMIT 1) ELSE '#68' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('#68', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('#68')) = '#68') THEN 0 ELSE 1 END,
    '2026-12-25T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'forward.busy_off');
