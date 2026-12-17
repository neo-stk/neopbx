-- The live chat counts its waiting chats from the open web conversations
-- (widget.Waiting, #1070): on the public config, the challenge and every
-- new chat. Without this index the count read every conversation the
-- server keeps; with it, only the open web ones.
CREATE INDEX chat_conversations_open_web ON chat_conversations (id) WHERE channel = 'web' AND state <> 'closed';
