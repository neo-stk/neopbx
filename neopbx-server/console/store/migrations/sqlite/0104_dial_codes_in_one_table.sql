-- Intercom and the office hours codes become rows of the dial code table,
-- so one check keeps every code from starting another (#395, P121).
--
-- Intercom: an existing installation keeps the code people dial today,
-- its saved code or *9; a fresh installation (no account yet) starts with
-- *90, which starts no other code. A saved code another feature holds
-- already goes in switched off, as #90#, or where that is taken too as the
-- first free of #900#, #901# and so on.
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '#' UNION ALL SELECT i + 1, CAST(i AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT 'intercom',
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = c.code) THEN (SELECT '#90' || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = '#90' || t.tail) ORDER BY t.i LIMIT 1) ELSE c.code END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = c.code) THEN 0 ELSE 1 END,
    '2026-12-21T00:00:00.000Z'
FROM (SELECT COALESCE((SELECT value FROM server_config WHERE key = 'paging.intercom_code'),
    CASE WHEN EXISTS (SELECT 1 FROM accounts) THEN '*9' ELSE '*90' END) AS code) c
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = 'intercom');

DELETE FROM server_config WHERE key = 'paging.intercom_code';

-- Office hours: the codes were fixed at *31*, *32* and *33*, which the
-- status codes *31, *32 and *33 start. Every installation moves to the
-- new defaults (P121). A new code that another code equals, starts or is
-- started by (an administrator's *5 for pick-up would take *51*7 as its
-- own) goes in switched off, as #51#, or #510# and so on.
INSERT INTO feature_codes (feature, code, enabled, updated_at)
WITH RECURSIVE spare_tails (i, tail) AS (SELECT 0, '#' UNION ALL SELECT i + 1, CAST(i AS TEXT) || '#' FROM spare_tails WHERE i < 100)
SELECT n.feature,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr(n.code, 1, length(f.code)) = f.code
        OR substr(f.code, 1, length(n.code)) = n.code) THEN (SELECT n.spare || t.tail FROM spare_tails t
            WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.code = n.spare || t.tail) ORDER BY t.i LIMIT 1) ELSE n.code END,
    CASE WHEN EXISTS (SELECT 1 FROM feature_codes f WHERE substr(n.code, 1, length(f.code)) = f.code
        OR substr(f.code, 1, length(n.code)) = n.code) THEN 0 ELSE 1 END,
    '2026-12-21T00:00:00.000Z'
FROM (SELECT 'officehours.open' AS feature, '*51*' AS code, '#51' AS spare
    UNION ALL SELECT 'officehours.closed', '*52*', '#52'
    UNION ALL SELECT 'officehours.resume', '*53*', '#53') n
WHERE NOT EXISTS (SELECT 1 FROM feature_codes f WHERE f.feature = n.feature);
