-- The files of a visitor's message in the visitor's own copy (#616): their
-- names and sizes as JSON ([{"name": "router.png", "size_bytes": 70}]),
-- empty for a message without files. The widget shows them by name; the
-- files themselves stay with the chat's message.
ALTER TABLE chat_widget_messages ADD COLUMN files TEXT NOT NULL DEFAULT '';
