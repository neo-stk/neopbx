-- Whether the other side of a bridge sees on its phones' keys if an
-- extension here is free, ringing or busy (#445). Off, for every bridge
-- there is too.
ALTER TABLE bridges ADD COLUMN share_presence INTEGER NOT NULL DEFAULT 0;
