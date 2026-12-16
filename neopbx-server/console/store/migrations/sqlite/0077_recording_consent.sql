-- The numbers of the callers whose yes in a call flow covers a recording
-- the flow started, as a JSON list, set when the recording starts (#1770).
-- Empty for a recording a rule or a person started.
ALTER TABLE recordings ADD COLUMN consent_numbers TEXT NOT NULL DEFAULT '[]';
