-- Announcements an admin records under a name of their own and picks where
-- prompts are picked (#2331, docs/prompts.md). A department keeps its
-- announcements: it cannot be deleted while it has some.
CREATE TABLE announcements (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    department_id INTEGER NOT NULL REFERENCES departments (id),
    name TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX announcements_name ON announcements (department_id, lower(name));

-- One recording per announcement and language; the language '' plays for
-- every language without a recording of its own. folder is the recording's
-- folder under the media folder, as in prompt_recordings.
CREATE TABLE announcement_recordings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    announcement_id INTEGER NOT NULL REFERENCES announcements (id) ON DELETE CASCADE,
    language TEXT NOT NULL,
    folder TEXT NOT NULL,
    original_name TEXT NOT NULL,
    original_type TEXT NOT NULL,
    original_bytes INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    uploaded_by INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX announcement_recordings_language ON announcement_recordings (announcement_id, language);

-- The prompt set an IVR menu speaks with; none takes the sound packs (#337).
ALTER TABLE ivr_menus ADD COLUMN prompt_set_id INTEGER REFERENCES prompt_sets (id) ON DELETE SET NULL;

-- A forwarding exception by the office hours of the extension's department
-- ('' for days and times of its own, 'office_hours', 'out_of_office',
-- 'break', 'holiday'), one that leaves holidays out, and one that rings the
-- extension when its target does not answer (#322).
ALTER TABLE forward_exceptions ADD COLUMN hours_when TEXT NOT NULL DEFAULT '';
ALTER TABLE forward_exceptions ADD COLUMN skip_holidays INTEGER NOT NULL DEFAULT 0;
ALTER TABLE forward_exceptions ADD COLUMN rebound INTEGER NOT NULL DEFAULT 0;

-- A status that follows the office hours of the extension's department:
-- the status of each state, the state last applied, and whether the office
-- hours set the status the extension has now (#322).
ALTER TABLE extension_status ADD COLUMN hours_follow INTEGER NOT NULL DEFAULT 0;
ALTER TABLE extension_status ADD COLUMN hours_open TEXT NOT NULL DEFAULT 'available';
ALTER TABLE extension_status ADD COLUMN hours_closed TEXT NOT NULL DEFAULT 'dnd';
ALTER TABLE extension_status ADD COLUMN hours_break TEXT NOT NULL DEFAULT 'away';
ALTER TABLE extension_status ADD COLUMN hours_applied TEXT NOT NULL DEFAULT '';
ALTER TABLE extension_status ADD COLUMN hours_set INTEGER NOT NULL DEFAULT 0;
