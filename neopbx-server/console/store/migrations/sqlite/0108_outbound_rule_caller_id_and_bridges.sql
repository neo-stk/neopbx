-- What the calls an outbound rule takes show: '' the extension's own
-- number where the line has it, else the line's main number, as before;
-- 'main' the line's main number; 'number' the number in caller_id (E.164).
ALTER TABLE outbound_rules ADD COLUMN shown TEXT NOT NULL DEFAULT '';
ALTER TABLE outbound_rules ADD COLUMN caller_id TEXT NOT NULL DEFAULT '';

-- Whether the other side of a bridge may place outside calls over this
-- server's lines (#443). Off, for every bridge there is too.
ALTER TABLE bridges ADD COLUMN outside_calls INTEGER NOT NULL DEFAULT 0;
