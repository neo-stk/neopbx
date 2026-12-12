-- A phone's identity on fetches (decision P98): the MAC address a phone
-- proved with its maker's factory certificate, after which every fetch of
-- that phone needs the certificate, and a mark on a fetch whose
-- identification changed since the phone's last fetch.
ALTER TABLE phones ADD COLUMN certified_mac TEXT NOT NULL DEFAULT '';
ALTER TABLE phone_fetches ADD COLUMN identity_changed INTEGER NOT NULL DEFAULT 0;
