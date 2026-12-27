-- What callers of a Discord channel hear (docs/discord.md). welcome is
-- standard, none or the key of an announcement; waiting is music (of
-- music_class, empty for the server's), ringing or none; mute_hint says how
-- to mute oneself.
ALTER TABLE discord_channels ADD COLUMN welcome TEXT NOT NULL DEFAULT 'standard';
ALTER TABLE discord_channels ADD COLUMN waiting TEXT NOT NULL DEFAULT 'music';
ALTER TABLE discord_channels ADD COLUMN music_class TEXT NOT NULL DEFAULT '';
ALTER TABLE discord_channels ADD COLUMN mute_hint INTEGER NOT NULL DEFAULT 1;
