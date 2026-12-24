-- What a phone got at its last fetch, beyond when: the authorities of the
-- server's certificate, by their SHA-256 (#110), and a mark of the
-- configuration a DECT base took as a whole (#1619). Both are empty until the
-- next fetch. config_waiting_since is when the server first saw that the
-- base's configuration is another one by now, NULL while it is not.
ALTER TABLE phones ADD COLUMN last_fetch_authorities TEXT NOT NULL DEFAULT '';
ALTER TABLE phones ADD COLUMN last_fetch_config TEXT NOT NULL DEFAULT '';
ALTER TABLE phones ADD COLUMN config_waiting_since TIMESTAMPTZ;
