-- The inbound rule that picked where a call from outside went (#538);
-- empty when the number's own destination or the trunk's default did, and
-- for calls from before.
ALTER TABLE calls ADD COLUMN inbound_rule_id TEXT NOT NULL DEFAULT '';

-- The tags call flows gave calls, for the reports' tag filter (#1004).
CREATE INDEX call_segments_tag ON call_segments (detail) WHERE kind = 'tag';
