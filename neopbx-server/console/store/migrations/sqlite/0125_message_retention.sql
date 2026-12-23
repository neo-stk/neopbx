-- Messages callers left in a call flow have a retention of their own, 30 days
-- (#2827). Those that followed the recordings' setting take it, counted from
-- when they were recorded; one a recording rule keeps for a number of days of
-- its own stays that long. None goes earlier than 30 days.
UPDATE recordings SET keep_until = strftime('%Y-%m-%dT%H:%M:%fZ', started_at, '+30 days')
WHERE reason = 'call_flow_message' AND (keep_until IS NULL
    OR keep_until < strftime('%Y-%m-%dT%H:%M:%fZ', started_at, '+30 days')
    OR NOT EXISTS (SELECT 1 FROM recording_rules w WHERE w.retention_days > 0
        AND ABS(julianday(recordings.keep_until) - julianday(recordings.started_at) - w.retention_days) < 0.1));
