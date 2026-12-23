-- Recording transcripts per queue and per extension (#602): server follows
-- the server's setting, on and off override it.
ALTER TABLE queues ADD COLUMN recording_transcripts TEXT NOT NULL DEFAULT 'server';
ALTER TABLE extensions ADD COLUMN recording_transcripts TEXT NOT NULL DEFAULT 'server';

-- The queues the call had gone through when the recording started, as a
-- JSON list of ids, and whether the call was an emergency call or a call
-- to a help line by its end: such a recording never gets a transcript.
ALTER TABLE recordings ADD COLUMN queue_ids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE recordings ADD COLUMN no_transcript INTEGER NOT NULL DEFAULT 0;
-- Whether a waiting transcript was queued by a setting (1) and not asked
-- for: turning the setting off stops it, also after a restart.
ALTER TABLE recordings ADD COLUMN transcript_auto INTEGER NOT NULL DEFAULT 0;

-- The sentiment score of a call (#601): 1 (very negative) to 5 (very
-- positive), NULL without one. It goes with its row, so with its recording.
ALTER TABLE speech_results ADD COLUMN sentiment_state TEXT NOT NULL DEFAULT 'none';
ALTER TABLE speech_results ADD COLUMN sentiment_score INTEGER;
ALTER TABLE speech_results ADD COLUMN sentiment_error TEXT NOT NULL DEFAULT '';
