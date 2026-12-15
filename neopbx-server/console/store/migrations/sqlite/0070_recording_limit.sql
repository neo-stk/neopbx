-- Where the file of a recording ends when it stopped while the call went
-- on, in milliseconds from the file's start (0: the whole file). Saved
-- when the stop is asked for, so a server that restarts before Asterisk's
-- copy is complete still cuts the file there.
ALTER TABLE recordings ADD COLUMN limit_ms INTEGER NOT NULL DEFAULT 0;
