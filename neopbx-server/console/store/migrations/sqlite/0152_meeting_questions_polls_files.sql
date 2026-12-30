-- Files in a meeting's chat, questions and polls (docs/meetings.md, #508),
-- and meetings whose participants do not see each other's names.

ALTER TABLE meetings ADD COLUMN hide_names INTEGER NOT NULL DEFAULT 0;

-- A hash of the key a browser keeps for one session, so that a guest who
-- joins again is the same person. '' is a browser that sent none.
ALTER TABLE meeting_participants ADD COLUMN guest_key TEXT NOT NULL DEFAULT '';

-- When the session of a message ended, from when the chat's retention
-- counts; NULL while it goes on. Those of the sessions before get theirs here.
ALTER TABLE meeting_messages ADD COLUMN ended_at TEXT;

UPDATE meeting_messages SET ended_at = COALESCE((SELECT MAX(p.left_at) FROM meeting_participants p
    WHERE p.meeting_id = meeting_messages.meeting_id AND p.session = meeting_messages.session), created_at)
WHERE session < (SELECT m.session FROM meetings m WHERE m.id = meeting_messages.meeting_id);

-- A file in the chat of a session, kept under meeting-files/<token> in the
-- data folder until the session ends. Its message carries its name.
CREATE TABLE meeting_files (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    token TEXT NOT NULL UNIQUE,
    meeting_id INTEGER NOT NULL REFERENCES meetings (id) ON DELETE CASCADE,
    session INTEGER NOT NULL,
    message_id INTEGER NOT NULL REFERENCES meeting_messages (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    media_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX meeting_files_meeting ON meeting_files (meeting_id, session);

CREATE INDEX meeting_files_message ON meeting_files (message_id);

-- A question to who runs the meeting. state is open, answered or dismissed;
-- answer is what an organiser wrote, '' when it was answered aloud.
CREATE TABLE meeting_questions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    meeting_id INTEGER NOT NULL REFERENCES meetings (id) ON DELETE CASCADE,
    session INTEGER NOT NULL,
    participant_id INTEGER REFERENCES meeting_participants (id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    body TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'open',
    answer TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    ended_at TEXT
);

CREATE INDEX meeting_questions_meeting ON meeting_questions (meeting_id, session);

-- Who else wants a question answered.
CREATE TABLE meeting_question_votes (
    question_id INTEGER NOT NULL REFERENCES meeting_questions (id) ON DELETE CASCADE,
    participant_id INTEGER NOT NULL REFERENCES meeting_participants (id) ON DELETE CASCADE,
    PRIMARY KEY (question_id, participant_id)
);

-- A poll of a session. state is open or closed; voters is how many voted,
-- written as it is closed.
CREATE TABLE meeting_polls (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    meeting_id INTEGER NOT NULL REFERENCES meetings (id) ON DELETE CASCADE,
    session INTEGER NOT NULL,
    question TEXT NOT NULL,
    several INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'open',
    voters INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    ended_at TEXT
);

CREATE INDEX meeting_polls_meeting ON meeting_polls (meeting_id, session);

-- The answers of a poll, with how many chose each. Nothing here or
-- elsewhere says who chose what.
CREATE TABLE meeting_poll_options (
    poll_id INTEGER NOT NULL REFERENCES meeting_polls (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    text TEXT NOT NULL,
    votes INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (poll_id, position)
);

-- Who has voted in an open poll, so that nobody votes twice: without a time, and WITHOUT
-- ROWID, so the rows lie in the order of the participants, not of the votes.
CREATE TABLE meeting_poll_voters (
    poll_id INTEGER NOT NULL REFERENCES meeting_polls (id) ON DELETE CASCADE,
    participant_id INTEGER NOT NULL REFERENCES meeting_participants (id) ON DELETE CASCADE,
    PRIMARY KEY (poll_id, participant_id)
) WITHOUT ROWID;
