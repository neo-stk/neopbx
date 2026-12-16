-- A site's own country for emergency numbers and its phones' tones
-- (ISO 3166-1 alpha-2, "AT"); empty takes the server's (P156).
ALTER TABLE sites ADD COLUMN country TEXT NOT NULL DEFAULT '';
