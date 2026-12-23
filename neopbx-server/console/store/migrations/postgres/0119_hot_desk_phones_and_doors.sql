-- What a shared phone calls while nobody is logged in (#454), door
-- stations with the code that opens the door and a camera (#1197, #1198),
-- and the DECT hardware ID of a handset (#1279).

-- emergency: only emergency numbers and the hot desking code; all: what
-- the home extension may call. Phones shared before keep what they had.
ALTER TABLE hotdesk_devices ADD COLUMN idle_calls TEXT NOT NULL DEFAULT 'all';

-- The IPUI of a handset on a Yealink multi-cell DECT system, 10 letters and
-- digits in upper case, '' for none. phones.ipui is handset 1's.
ALTER TABLE phone_handsets ADD COLUMN ipui TEXT NOT NULL DEFAULT '';
ALTER TABLE phones ADD COLUMN ipui TEXT NOT NULL DEFAULT '';
-- The IPUIs in the last file the phone fetched, with a space between them:
-- the next file tells the manager to drop the ones that are gone.
ALTER TABLE phones ADD COLUMN last_fetch_ipuis TEXT NOT NULL DEFAULT '';

-- A door station: an extension whose station opens a door when it hears
-- the code during a call. code and camera_password are sealed with a key
-- made from the server secret and never answered. open_key is the key a
-- person presses in the call. outside lets the phone number a listed
-- person's call goes on to open it too.
CREATE TABLE doors (
    extension_id BIGINT PRIMARY KEY REFERENCES extensions (id) ON DELETE CASCADE,
    code TEXT NOT NULL DEFAULT '',
    open_key TEXT NOT NULL DEFAULT '#',
    tones TEXT NOT NULL DEFAULT 'rfc4733',
    outside INTEGER NOT NULL DEFAULT 0,
    camera_url TEXT NOT NULL DEFAULT '',
    camera_user TEXT NOT NULL DEFAULT '',
    camera_password TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

-- The extensions whose people may open the door and see its camera.
-- account_id is whose the extension was when it was listed or given on by
-- somebody who may set the door up, NULL for nobody's. The extension opens
-- the door only while it is still theirs; it keeps the id of a deleted
-- account, so it is no reference.
CREATE TABLE door_people (
    door_id BIGINT NOT NULL REFERENCES doors (extension_id) ON DELETE CASCADE,
    extension_id BIGINT NOT NULL REFERENCES extensions (id) ON DELETE CASCADE,
    account_id BIGINT,
    PRIMARY KEY (door_id, extension_id)
);

CREATE INDEX door_people_extension ON door_people (extension_id);
