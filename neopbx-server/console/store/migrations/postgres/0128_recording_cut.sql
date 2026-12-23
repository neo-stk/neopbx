-- Where and why the file of a recorded conference room ends early (#2795):
-- 'notice_missed' when what was recorded before someone heard the notice
-- was cut, 'halted' when the same person missed it three times; '' for
-- none. cut_from is where the file ends. cut_to is the end of what was cut:
-- NULL when nothing was, or when the server did not see the end.
ALTER TABLE recordings ADD COLUMN cut_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE recordings ADD COLUMN cut_from TIMESTAMPTZ;
ALTER TABLE recordings ADD COLUMN cut_to TIMESTAMPTZ;
