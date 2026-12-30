-- What a meeting looks at together: a document (a PDF or a picture) or a
-- whiteboard, one at a time, and what people drew on it (docs/meetings.md, #508).

-- token names the document's file, meeting-files/<token> in the data folder,
-- '' for a whiteboard. page is the one everybody sees, from 1.
CREATE TABLE meeting_shown (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    meeting_id INTEGER NOT NULL UNIQUE REFERENCES meetings (id) ON DELETE CASCADE,
    session INTEGER NOT NULL,
    participant_id INTEGER REFERENCES meeting_participants (id) ON DELETE SET NULL,
    kind TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    token TEXT NOT NULL DEFAULT '',
    pages INTEGER NOT NULL DEFAULT 1,
    page INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

-- A line somebody drew on a page. shape is JSON: the colour, the width and the
-- points, in ten-thousandths of the page's width.
CREATE TABLE meeting_strokes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    shown_id INTEGER NOT NULL REFERENCES meeting_shown (id) ON DELETE CASCADE,
    page INTEGER NOT NULL,
    participant_id INTEGER REFERENCES meeting_participants (id) ON DELETE SET NULL,
    shape TEXT NOT NULL
);

CREATE INDEX meeting_strokes_page ON meeting_strokes (shown_id, page);
