-- The live chat widget's own icon (docs/live-chat.md): the picture an
-- admin gave the button on the website, as a square the server encoded
-- itself. version changes with the picture and names it in its address.
CREATE TABLE chat_widget_icons (
    widget_id BIGINT PRIMARY KEY NOT NULL REFERENCES chat_widgets (id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    content_type TEXT NOT NULL,
    data BYTEA NOT NULL,
    updated_at TEXT NOT NULL
);

-- Whether a person agreed to show their profile picture to visitors of the
-- company's websites. Nobody has until they say so.
ALTER TABLE accounts ADD COLUMN picture_on_websites INTEGER NOT NULL DEFAULT 0;
