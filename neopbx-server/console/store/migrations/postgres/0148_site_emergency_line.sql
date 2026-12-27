-- The emergency line of a site's own (#2868) as JSON, '' for none: the device's
-- address and port on the site's network, its user, the password sealed, and how
-- many calls it takes at once.
ALTER TABLE sites ADD COLUMN emergency_line TEXT NOT NULL DEFAULT '';
