-- Messages callers left in a call flow have a retention of their own, 30 days
-- (#2827). Nobody chose an earlier end for the ones that are there: each keeps
-- the end it was given, also none at all. Only one that the recordings'
-- setting would delete before 30 days stays that long. A rule's own days hold.
UPDATE recordings SET keep_until = strftime('%Y-%m-%dT%H:%M:%fZ', started_at, '+30 days')
WHERE reason = 'call_flow_message' AND keep_until < strftime('%Y-%m-%dT%H:%M:%fZ', started_at, '+30 days')
    AND NOT EXISTS (SELECT 1 FROM recording_rules w WHERE w.retention_days > 0
        AND ABS(julianday(recordings.keep_until) - julianday(recordings.started_at) - w.retention_days) < 0.1);
