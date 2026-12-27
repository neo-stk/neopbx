/**
 * Discord voice channels callers can dial (docs/discord.md). Shapes as in
 * openapi.json (DiscordBot, DiscordBotPage, DiscordServerPage,
 * DiscordVoiceChannelPage, DiscordRolePage, DiscordChannel, DiscordChannelPage,
 * DiscordChannelCalls, DiscordTestResult).
 *
 *   GET    /api/discord/bots                              the bots (integration.view)
 *   POST   /api/discord/bots                              connect a bot (step-up for sessions)
 *   PATCH  /api/discord/bots/{id}                         rename, replace the token (step-up)
 *   DELETE /api/discord/bots/{id}                         remove with its channels (step-up)
 *   POST   /api/discord/bots/{id}/test                    join a channel for a few seconds
 *   GET    /api/discord/servers                           the servers the bots are in (discord.edit)
 *   GET    /api/discord/servers/{bot}/{guild}/channels    a server's voice channels
 *   GET    /api/discord/servers/{bot}/{guild}/roles       a server's roles
 *   GET    /api/discord/sounds/{sound}                    a standard sound as WAV
 *   GET    /api/discord/channels                          the channels callers can dial
 *   POST   /api/discord/channels                          set one up
 *   PATCH  /api/discord/channels/{id}                     change it and who gets in
 *   DELETE /api/discord/channels/{id}                     remove it
 *   GET    /api/discord/channels/{id}/calls               the callers in it now
 *   POST   /api/discord/channels/{id}/end                 end its calls
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { Destination } from './trunks.ts';
import { pageOf } from './users.ts';

export const BOT_STATES = ['connecting', 'connected', 'refused', 'offline'] as const;
export type BotState = (typeof BOT_STATES)[number];

export const DiscordServerRef = v.object({ id: v.string(), name: v.string() });

export const DiscordBot = v.object({
	id: v.string(),
	name: v.string(),
	state: v.picklist(BOT_STATES),
	username: v.string(),
	user_id: v.string(),
	application_id: v.string(),
	invite_url: v.string(),
	servers: v.array(DiscordServerRef),
	created_at: v.string(),
	updated_at: v.string()
});
export type DiscordBot = v.InferOutput<typeof DiscordBot>;
export const DiscordBotPage = pageOf(DiscordBot);

export const DiscordServer = v.object({
	bot_id: v.string(),
	bot_name: v.string(),
	id: v.string(),
	name: v.string()
});
export type DiscordServer = v.InferOutput<typeof DiscordServer>;
export const DiscordServerPage = pageOf(DiscordServer);

export const DiscordVoiceChannel = v.object({
	id: v.string(),
	name: v.string(),
	configured_id: v.string(),
	hidden: v.boolean()
});
export type DiscordVoiceChannel = v.InferOutput<typeof DiscordVoiceChannel>;
export const DiscordVoiceChannelPage = pageOf(DiscordVoiceChannel);

export const DiscordRole = v.object({ id: v.string(), name: v.string(), mentionable: v.boolean() });
export type DiscordRole = v.InferOutput<typeof DiscordRole>;
export const DiscordRolePage = pageOf(DiscordRole);

/** What a caller hears until they enter a channel */
export const WAITING = ['music', 'ringing', 'none'] as const;
export type Waiting = (typeof WAITING)[number];

export const DiscordChannel = v.object({
	id: v.string(),
	department_id: v.string(),
	bot_id: v.string(),
	guild_id: v.string(),
	guild_name: v.string(),
	channel_id: v.string(),
	channel_name: v.string(),
	number: v.string(),
	name: v.string(),
	inside_everyone: v.boolean(),
	inside_department_ids: v.array(v.string()),
	outside_anyone: v.boolean(),
	outside_people: v.boolean(),
	callers: v.array(v.string()),
	has_pin: v.boolean(),
	show_caller_name: v.boolean(),
	max_minutes: v.number(),
	alone_seconds: v.number(),
	fallback: v.nullable(Destination),
	/** standard, none or the key of an announcement */
	welcome: v.string(),
	waiting: v.picklist(WAITING),
	music_class: v.string(),
	mute_hint: v.boolean(),
	message: v.boolean(),
	/** A role of the server, "" for none */
	ping_role: v.string(),
	/** A role of the server, the server's id for everyone, "" for nobody */
	control_role: v.string(),
	show_number: v.boolean(),
	/** standard, none or the key of an announcement */
	sound_join: v.string(),
	sound_leave: v.string(),
	sound_ring: v.string(),
	created_at: v.string(),
	updated_at: v.string(),
	calls: v.number(),
	connected: v.boolean()
});
export type DiscordChannel = v.InferOutput<typeof DiscordChannel>;
export const DiscordChannelPage = pageOf(DiscordChannel);
export type DiscordChannelPage = v.InferOutput<typeof DiscordChannelPage>;

export const DiscordCall = v.object({
	call_id: v.string(),
	name: v.string(),
	number: v.string(),
	extension_id: v.string(),
	muted: v.boolean(),
	joined_at: v.string()
});
export const DiscordChannelCalls = v.object({
	connected: v.boolean(),
	waiting: v.number(),
	calls: v.array(DiscordCall)
});
export type DiscordChannelCalls = v.InferOutput<typeof DiscordChannelCalls>;

export const TEST_REASONS = [
	'',
	'token_refused',
	'bot_off',
	'not_in_server',
	'no_channel',
	'missing_permissions',
	'channel_busy',
	'channel_full',
	'join_timeout',
	'voice_unreachable'
] as const;
export const BOT_PERMISSIONS = [
	'view_channel',
	'connect',
	'speak',
	'change_nickname',
	'send_messages'
] as const;
export const DiscordTestResult = v.object({
	ok: v.boolean(),
	reason: v.picklist(TEST_REASONS),
	missing: v.array(v.picklist(BOT_PERMISSIONS))
});
export type DiscordTestResult = v.InferOutput<typeof DiscordTestResult>;

/** What a create or change of a channel sends; missing keeps a value */
export interface ChannelInput {
	department_id?: string;
	bot_id?: string;
	guild_id?: string;
	channel_id?: string;
	number?: string;
	name?: string;
	inside_everyone?: boolean;
	inside_department_ids?: string[];
	outside_anyone?: boolean;
	outside_people?: boolean;
	callers?: string[];
	/** 4 to 12 digits; "" removes it */
	pin?: string;
	show_caller_name?: boolean;
	max_minutes?: number;
	alone_seconds?: number;
	/** null for none */
	fallback?: Destination | null;
	welcome?: string;
	waiting?: Waiting;
	music_class?: string;
	mute_hint?: boolean;
	message?: boolean;
	ping_role?: string;
	control_role?: string;
	show_number?: boolean;
	sound_join?: string;
	sound_leave?: string;
	sound_ring?: string;
}

const bot = (id: string) => `/api/discord/bots/${encodeURIComponent(id)}`;
const channel = (id: string) => `/api/discord/channels/${encodeURIComponent(id)}`;

export function listBots(signal?: AbortSignal): Promise<DiscordBot[]> {
	return api(wrapped(DiscordBotPage), '/api/discord/bots', { signal }).then((p) => p.items);
}

export function connectBot(body: { name?: string; token: string }): Promise<DiscordBot> {
	return api(wrapped(DiscordBot), '/api/discord/bots', { method: 'POST', body });
}

export function updateBot(id: string, body: { name?: string; token?: string }): Promise<DiscordBot> {
	return api(wrapped(DiscordBot), bot(id), { method: 'PATCH', body });
}

export function removeBot(id: string): Promise<unknown> {
	return api(Ok, bot(id), { method: 'DELETE' });
}

export function testBot(id: string, guildId: string, channelId: string): Promise<DiscordTestResult> {
	return api(wrapped(DiscordTestResult), `${bot(id)}/test`, {
		method: 'POST',
		body: { guild_id: guildId, channel_id: channelId }
	});
}

export function listServers(signal?: AbortSignal): Promise<DiscordServer[]> {
	return api(wrapped(DiscordServerPage), '/api/discord/servers', { signal }).then((p) => p.items);
}

const server = (botId: string, guildId: string) =>
	`/api/discord/servers/${encodeURIComponent(botId)}/${encodeURIComponent(guildId)}`;

/** The standard sounds, by what they are for */
export type DiscordSound = 'join' | 'leave' | 'ring';
export const soundPath = (sound: DiscordSound) => `/api/discord/sounds/${sound}`;

export function listRoles(botId: string, guildId: string, signal?: AbortSignal): Promise<DiscordRole[]> {
	return api(wrapped(DiscordRolePage), `${server(botId, guildId)}/roles`, { signal }).then((p) => p.items);
}

export function listVoiceChannels(
	botId: string,
	guildId: string,
	signal?: AbortSignal
): Promise<DiscordVoiceChannel[]> {
	return api(wrapped(DiscordVoiceChannelPage), `${server(botId, guildId)}/channels`, { signal }).then(
		(p) => p.items
	);
}

export function listChannels(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<DiscordChannelPage> {
	return api(wrapped(DiscordChannelPage), '/api/discord/channels', { query: { ...query }, signal });
}

export function createChannel(body: ChannelInput): Promise<DiscordChannel> {
	return api(wrapped(DiscordChannel), '/api/discord/channels', { method: 'POST', body });
}

export function updateChannel(id: string, body: ChannelInput): Promise<DiscordChannel> {
	return api(wrapped(DiscordChannel), channel(id), { method: 'PATCH', body });
}

export function deleteChannel(id: string): Promise<unknown> {
	return api(Ok, channel(id), { method: 'DELETE' });
}

export function channelCalls(id: string, signal?: AbortSignal): Promise<DiscordChannelCalls> {
	return api(wrapped(DiscordChannelCalls), `${channel(id)}/calls`, { signal });
}

export function endChannel(id: string): Promise<unknown> {
	return api(Ok, `${channel(id)}/end`, { method: 'POST' });
}
