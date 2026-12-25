-- Where a phone is and whom an emergency call from there is told to
-- (docs/calling.md, Emergency calls): one row per site, and the row without a
-- site for the main office, whose phones are at no site. location is the
-- address as JSON, '{}' for none; extensions and addresses are JSON arrays of
-- the people who are called and get a message, and of mail addresses.
CREATE TABLE emergency_places (
    site_id BIGINT UNIQUE REFERENCES sites (id) ON DELETE CASCADE,
    location TEXT NOT NULL DEFAULT '{}',
    extensions TEXT NOT NULL DEFAULT '[]',
    addresses TEXT NOT NULL DEFAULT '[]',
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
