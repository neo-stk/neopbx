-- A website visitor's file in the live chat (#616): the visitor session
-- that uploaded it, while the session is kept. Its uploader_id stays
-- empty. A file the visitor did not send is swept after a day like any
-- other upload; when the session goes, the column is emptied and the file
-- stays with its message until the message or the sweep removes it.
ALTER TABLE chat_files ADD COLUMN widget_session_id INTEGER REFERENCES chat_widget_sessions (id) ON DELETE SET NULL;

CREATE INDEX chat_files_widget_session ON chat_files (widget_session_id);
