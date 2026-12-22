-- Recording conference rooms and calling people into them
-- (docs/conferences.md, docs/recording.md).

-- A recording rule of one conference room (applies_to conference_room).
ALTER TABLE recording_rules ADD COLUMN conference_room_id INTEGER REFERENCES conference_rooms (id) ON DELETE CASCADE;

CREATE INDEX recording_rules_conference_room ON recording_rules (conference_room_id);

-- The conference room a recording holds, NULL for a recording of a call.
-- call_id is '' for a room: many calls are in it.
ALTER TABLE recordings ADD COLUMN conference_room_id INTEGER REFERENCES conference_rooms (id) ON DELETE SET NULL;

CREATE INDEX recordings_conference_room ON recordings (conference_room_id);

-- Whose rights a scheduled room calls its people with: the person who last
-- changed the list or the opening time, and their extension. called_out_for
-- is the opening time the list was called for last, so each opening calls
-- it once, also across a restart; call_out_problem says why it was not
-- called then, '' when it was.
ALTER TABLE conference_rooms ADD COLUMN call_out_account_id INTEGER REFERENCES accounts (id) ON DELETE SET NULL;

ALTER TABLE conference_rooms ADD COLUMN call_out_extension_id INTEGER REFERENCES extensions (id) ON DELETE SET NULL;

ALTER TABLE conference_rooms ADD COLUMN called_out_for TEXT;

ALTER TABLE conference_rooms ADD COLUMN call_out_problem TEXT NOT NULL DEFAULT '';

-- The people a scheduled room calls when it opens: an extension, or a
-- number as it was typed.
CREATE TABLE conference_call_list (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    room_id INTEGER NOT NULL REFERENCES conference_rooms (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    extension_id INTEGER REFERENCES extensions (id) ON DELETE CASCADE,
    number TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'participant'
);

CREATE INDEX conference_call_list_room ON conference_call_list (room_id);

CREATE INDEX conference_call_list_extension ON conference_call_list (extension_id);

-- How many people schedules called, for the limit per day. A deleted room
-- keeps its rows, so deleting one does not give the day's calls back.
CREATE TABLE conference_call_outs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    room_id INTEGER REFERENCES conference_rooms (id) ON DELETE SET NULL,
    department_id INTEGER REFERENCES departments (id) ON DELETE CASCADE,
    called_at TEXT NOT NULL,
    calls INTEGER NOT NULL
);

CREATE INDEX conference_call_outs_called ON conference_call_outs (called_at);

CREATE INDEX conference_call_outs_room ON conference_call_outs (room_id);

CREATE INDEX conference_call_outs_department ON conference_call_outs (department_id);
