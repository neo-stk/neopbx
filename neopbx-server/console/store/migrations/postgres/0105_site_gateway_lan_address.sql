-- The gateway's address on the office's LAN, which it says with every
-- connection: the site page shows where phones connect to (#641). NULL
-- until the gateway connects next.
ALTER TABLE sites ADD COLUMN gateway_lan_address TEXT;
