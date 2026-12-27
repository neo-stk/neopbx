-- Where a phone is and whom an emergency call from there is told to
-- (docs/calling.md, Emergency calls): one row per site, and the row without a
-- site for the main office, whose phones are at no site. location is the
-- address as JSON, '{}' for none; extensions and addresses are JSON arrays of
-- the people who are called and get a message, and of mail addresses. chat_id
-- is the group chat the messages go to, 0 before the first.
CREATE TABLE emergency_places (
    site_id BIGINT UNIQUE REFERENCES sites (id) ON DELETE CASCADE,
    location TEXT NOT NULL DEFAULT '{}',
    extensions TEXT NOT NULL DEFAULT '[]',
    addresses TEXT NOT NULL DEFAULT '[]',
    chat_id BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX emergency_places_main ON emergency_places ((site_id IS NULL)) WHERE site_id IS NULL;

-- Where one phone is when its site's address does not say it: a floor and a
-- room there, or an address of its own.
CREATE TABLE emergency_device_places (
    device_id BIGINT PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    location TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

-- Whether a line sends the caller's location with an emergency call: 0 or 1,
-- off until somebody turns it on, since not every provider takes one.
ALTER TABLE trunks ADD COLUMN emergency_location INTEGER NOT NULL DEFAULT 0;
