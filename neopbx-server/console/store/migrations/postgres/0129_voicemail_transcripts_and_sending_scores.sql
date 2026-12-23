-- Voicemail transcripts per mailbox (#2843): server follows the server's
-- setting, on and off override it.
ALTER TABLE voicemail_boxes ADD COLUMN transcripts TEXT NOT NULL DEFAULT 'server';

-- no_transcript: a message of an emergency call, of a call that may be the
-- emergency service calling back, or of a help line never gets one.
-- transcript_auto: a waiting transcript was queued by a setting (1) and not
-- asked for, so turning the setting off stops it, also after a restart.
ALTER TABLE voicemail_messages ADD COLUMN no_transcript INTEGER NOT NULL DEFAULT 0;
ALTER TABLE voicemail_messages ADD COLUMN transcript_auto INTEGER NOT NULL DEFAULT 0;

-- The mood score of a call in the event call.record (#2844), off until
-- someone who may read the transcripts turns it on. A delivery that carried
-- a score names the department of its recording: who may read the delivery
-- goes by that too.
ALTER TABLE webhooks ADD COLUMN send_sentiment INTEGER NOT NULL DEFAULT 0;
ALTER TABLE webhook_deliveries ADD COLUMN sentiment_department_id BIGINT NOT NULL DEFAULT 0;

-- The same for the calls a lookup provider logs.
ALTER TABLE lookup_providers ADD COLUMN send_sentiment INTEGER NOT NULL DEFAULT 0;

-- Calls that wait for their score before a provider logs them: vars is the
-- call's values as the journal request names them, as JSON.
CREATE TABLE lookup_waiting_calls (
    provider_id BIGINT NOT NULL REFERENCES lookup_providers (id) ON DELETE CASCADE,
    call_id TEXT NOT NULL,
    department_id BIGINT NOT NULL,
    number TEXT NOT NULL,
    vars TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (provider_id, call_id)
);
