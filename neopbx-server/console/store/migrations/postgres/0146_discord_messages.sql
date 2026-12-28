-- What happens in Discord when a call comes to a channel (docs/discord.md).
-- message writes about it into the voice channel's own chat and notifies
-- ping_role; control_role may press the buttons under it, the server's own id
-- is everyone. The sounds are standard, none or the key of an announcement.
-- The channels there are stay silent; a new one gets its values from the
-- server.
ALTER TABLE discord_channels ADD COLUMN message INTEGER NOT NULL DEFAULT 0;
ALTER TABLE discord_channels ADD COLUMN ping_role TEXT NOT NULL DEFAULT '';
ALTER TABLE discord_channels ADD COLUMN control_role TEXT NOT NULL DEFAULT '';
ALTER TABLE discord_channels ADD COLUMN show_number INTEGER NOT NULL DEFAULT 0;
ALTER TABLE discord_channels ADD COLUMN sound_join TEXT NOT NULL DEFAULT 'none';
ALTER TABLE discord_channels ADD COLUMN sound_leave TEXT NOT NULL DEFAULT 'none';
ALTER TABLE discord_channels ADD COLUMN sound_ring TEXT NOT NULL DEFAULT 'none';

-- The messages of the calls that go on, with what they say once the call is
-- over: a server that stopped in between writes that when it is back.
CREATE TABLE discord_messages (
    bot_id BIGINT NOT NULL REFERENCES discord_bots (id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    closed TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (channel_id, message_id)
);
