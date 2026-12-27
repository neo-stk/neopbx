-- A sign-out during an emergency call (docs/web-caller.md): since ending_at the
-- session carries the phone socket of ending_device alone and answers as signed
-- out everywhere else, until the server ends it after the call.
ALTER TABLE sessions ADD COLUMN ending_at TIMESTAMPTZ;
ALTER TABLE sessions ADD COLUMN ending_device TEXT NOT NULL DEFAULT '';
