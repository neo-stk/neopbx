-- A website visitor's file in the live chat (#616): the visitor session
-- that uploaded it, while the session is kept. Its uploader_id stays
-- empty. A file the visitor did not send is swept after 30 minutes; when
-- the session goes, the column is emptied and the file stays with its
-- message until the message or the sweep removes it.
ALTER TABLE chat_files ADD COLUMN widget_session_id INTEGER REFERENCES chat_widget_sessions (id) ON DELETE SET NULL;

CREATE INDEX chat_files_widget_session ON chat_files (widget_session_id);

-- How many MB of files a widget's visitors may upload in 24 hours
-- together; 0 takes no files.
ALTER TABLE chat_widgets ADD COLUMN visitor_files_mb_per_day INTEGER NOT NULL DEFAULT 200;
