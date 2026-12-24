-- The hosts a phone's last files named that it reaches over TLS, separated by
-- spaces (#2986): a certificate that names another host waits until no phone
-- uses the old one. Empty until the next fetch; the server notes its hosts of
-- now for phones that fetched before, at its start.
ALTER TABLE phones ADD COLUMN last_fetch_hosts TEXT NOT NULL DEFAULT '';
