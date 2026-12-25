-- When the maker's authority ends that a phone's factory certificate is from, as
-- of its last fetch with a valid one (#3155): Admin Home names the phones beforehand,
-- also once NeoPBX has the maker's next authority. Empty until such a fetch; it
-- counts while certified_mac is the phone's MAC address.
ALTER TABLE phones ADD COLUMN certificate_ends TEXT NOT NULL DEFAULT '';
