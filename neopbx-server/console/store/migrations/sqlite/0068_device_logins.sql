ALTER TABLE devices ADD COLUMN login_generation INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN login_change TEXT NOT NULL DEFAULT '' CHECK (login_change IN ('', 'retire', 'publish'));
ALTER TABLE devices ADD COLUMN login_changed_at TEXT;
CREATE INDEX devices_login_pending ON devices (login_changed_at) WHERE login_change <> '';
