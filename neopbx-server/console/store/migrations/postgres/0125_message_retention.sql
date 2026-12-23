-- Messages callers left in a call flow have a retention of their own, 30 days
-- (#2827). Those that followed the recordings' setting take it, counted from
-- when they were recorded; one a recording rule keeps for a number of days of
-- its own stays that long. None goes earlier than 30 days.
UPDATE recordings SET keep_until = started_at + INTERVAL '720 hours'
WHERE reason = 'call_flow_message' AND (keep_until IS NULL
    OR keep_until < started_at + INTERVAL '720 hours'
    OR NOT EXISTS (SELECT 1 FROM recording_rules w WHERE w.retention_days > 0
        AND ABS(EXTRACT(EPOCH FROM (recordings.keep_until - recordings.started_at)) / 86400 - w.retention_days) < 0.1));
