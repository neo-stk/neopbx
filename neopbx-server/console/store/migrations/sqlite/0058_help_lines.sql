-- Calls to help lines (decision P86): the call keeps its place in the
-- journal, but its number is stored nowhere. help_line marks such a call;
-- its to_number, to_name, outside_number and the trunk leg's number stay
-- empty. Calls written before this keep what they had.
ALTER TABLE calls ADD COLUMN help_line INTEGER NOT NULL DEFAULT 0;
