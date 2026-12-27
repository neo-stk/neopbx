-- Where a call goes that reached a Discord channel without a call flow, when
-- the channel cannot be reached or nobody is there (docs/discord.md); empty
-- tells the caller why and ends the call. alone_seconds is how long a caller
-- stays with nobody from Discord in the channel, 0 without end.
ALTER TABLE discord_channels ADD COLUMN fallback_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE discord_channels ADD COLUMN fallback_id TEXT NOT NULL DEFAULT '';
ALTER TABLE discord_channels ADD COLUMN alone_seconds INTEGER NOT NULL DEFAULT 0;
