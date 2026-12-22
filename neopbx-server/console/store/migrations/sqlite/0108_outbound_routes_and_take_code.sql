-- What the calls an outbound rule takes show: '' the extension's own
-- number where the line has it, else the line's main number, as before;
-- 'main' the line's main number; 'number' the number in caller_id (E.164).
ALTER TABLE outbound_rules ADD COLUMN shown TEXT NOT NULL DEFAULT '';
ALTER TABLE outbound_rules ADD COLUMN caller_id TEXT NOT NULL DEFAULT '';

-- Whether the other side of a bridge may place outside calls over this
-- server's lines (#443). Off, for every bridge there is too.
ALTER TABLE bridges ADD COLUMN outside_calls INTEGER NOT NULL DEFAULT 0;

-- The dial code that takes the person's own call from another of their
-- devices (#678). A code that *88 starts or that starts it (an
-- administrator's *8) keeps its place, and the new one goes in switched
-- off, as #88#.
INSERT INTO feature_codes (feature, code, enabled, updated_at)
SELECT 'call.take',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*88', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*88')) = '*88') THEN '#88#' ELSE '*88' END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr('*88', 1, length(f.code)) = f.code
        OR substr(f.code, 1, length('*88')) = '*88') THEN 0 ELSE 1 END,
    '2026-12-22T00:00:00.000Z'
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'call.take');
