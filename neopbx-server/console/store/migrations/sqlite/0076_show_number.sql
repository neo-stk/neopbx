-- Whether an extension's outside calls show its number (#1873):
-- 'department' takes the department's default, 'always' and 'never'
-- decide for the extension. *31# and #31# still decide for one call, and
-- an emergency call always carries the number.
ALTER TABLE extensions ADD COLUMN show_number TEXT NOT NULL DEFAULT 'department';

-- The department's default for its extensions: 1 hides the number on
-- their outside calls.
ALTER TABLE departments ADD COLUMN hide_number INTEGER NOT NULL DEFAULT 0;
