-- Outside calls the other side of a bridge places here (#2641): how many
-- minutes of them a day, 0 for no limit of the bridge's own, and how many at
-- once. A bridge that has them on already goes on with its department's or the
-- server's limits (0) until somebody sets them; Admin Home asks for it.
ALTER TABLE bridges ADD COLUMN outside_daily_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bridges ADD COLUMN outside_call_limit INTEGER NOT NULL DEFAULT 3;
UPDATE bridges SET outside_call_limit = 0 WHERE outside_calls = 1;

-- The person a webhook's events about what people do go by (#2629): sent only
-- while they may see it. The event log names who made or changed a webhook
-- last; without an entry nobody is known, and the webhook goes on until somebody saves it.
ALTER TABLE webhooks ADD COLUMN presence_by INTEGER;
UPDATE webhooks SET presence_by = (SELECT a.actor_id FROM audit_log a WHERE a.target_type = 'webhook' AND a.action IN ('webhook.created', 'webhook.updated')
    AND a.target_id = CAST(webhooks.id AS TEXT) AND a.actor_id IS NOT NULL ORDER BY a.id DESC LIMIT 1);
