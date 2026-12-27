/**
 * The logic of the Discord pages (docs/discord.md): a bot's connection in
 * words, what a channel test found, who gets into a channel, and the form
 * of the channel sheet with what a save sends.
 */

import { formatNumber, formatWords } from '#lib/i18n/format.ts';
import type { Destination } from '#lib/api/trunks.ts';
import type {
	BotState,
	ChannelInput,
	DiscordChannel,
	DiscordRole,
	DiscordTestResult,
	DiscordVoiceChannel,
	Waiting
} from '#lib/api/discord.ts';

export const BOT_STATE_KEY: Readonly<Record<BotState, string>> = {
	connected: 'discord.state_connected',
	connecting: 'discord.state_connecting',
	refused: 'discord.state_refused',
	offline: 'discord.state_offline'
};

export const BOT_STATE_TONE: Readonly<Record<BotState, string>> = {
	connected: 'good',
	connecting: 'waiting',
	refused: 'danger',
	offline: 'warning'
};

/** The sentence of each reason a test fails for. */
export const TEST_REASON_KEY: Readonly<Record<string, string>> = {
	token_refused: 'discord.test_token_refused',
	bot_off: 'discord.test_bot_off',
	not_in_server: 'discord.test_not_in_server',
	no_channel: 'discord.test_no_channel',
	missing_permissions: 'discord.test_missing_permissions',
	channel_busy: 'discord.test_channel_busy',
	channel_full: 'discord.test_channel_full',
	join_timeout: 'discord.test_join_timeout',
	voice_unreachable: 'discord.test_voice_unreachable'
};

/** The words of the permissions the bot needs, as Discord names them. */
export const PERMISSION_KEY: Readonly<Record<string, string>> = {
	view_channel: 'discord.perm_view_channel',
	connect: 'discord.perm_connect',
	speak: 'discord.perm_speak',
	change_nickname: 'discord.perm_change_nickname',
	send_messages: 'discord.perm_send_messages'
};

type Translate = (key: string, values?: Record<string, string | number>) => string;

/** A voice channel's name in a list; Discord hides the name of one the
 * bot may not view, so that one is told apart by its id's end. */
export function voiceLabel(c: DiscordVoiceChannel, t: Translate): string {
	return c.hidden ? t('discord.channel_hidden', { end: c.id.slice(-4) }) : c.name;
}

/** What a test found, in one sentence. */
export function testSentence(
	r: DiscordTestResult,
	channel: string,
	t: Translate
): { ok: boolean; text: string } {
	const missing = formatWords(r.missing.map((m) => t(PERMISSION_KEY[m] ?? m)));
	if (r.ok && r.missing.length) return { ok: false, text: t('discord.test_ok_silent', { channel, missing }) };
	if (r.ok) return { ok: true, text: t('discord.test_ok', { channel }) };
	const key = TEST_REASON_KEY[r.reason] ?? 'discord.test_voice_unreachable';
	return { ok: false, text: t(key, { channel, missing }) };
}

/** The roles to pick from: nobody, everyone where that is a choice, the server's own ones, and
 * a saved one the bot does not see any more. null is a list that is still loading. */
export function roleOptions(
	roles: readonly DiscordRole[] | null,
	saved: string,
	t: Translate,
	use: 'ping' | 'control',
	guild: string
): { value: string; label: string }[] {
	const out = [{ value: '', label: t('discord.role_nobody') }];
	if (use === 'control' && guild) out.push({ value: guild, label: t('discord.role_everyone') });
	for (const r of roles ?? [])
		out.push({
			value: r.id,
			label: use === 'ping' && !r.mentionable ? t('discord.role_quiet', { role: r.name }) : r.name
		});
	if (!out.some((o) => o.value === saved))
		out.push({ value: saved, label: t(roles ? 'discord.role_unknown' : 'discord.loading') });
	return out;
}

/** Who gets into a channel, as short phrases: inside, then outside. */
export function accessLines(
	c: Pick<
		DiscordChannel,
		'inside_everyone' | 'inside_department_ids' | 'outside_anyone' | 'outside_people' | 'callers' | 'has_pin'
	>,
	departmentName: (id: string) => string,
	t: Translate
): string[] {
	const inside = c.inside_everyone
		? t('discord.inside_everyone')
		: c.inside_department_ids.length
			? t('discord.inside_departments', {
					departments: formatWords(c.inside_department_ids.map(departmentName))
				})
			: t('discord.inside_own');
	const outside: string[] = [];
	if (c.outside_anyone) outside.push(t('discord.outside_anyone'));
	else {
		if (c.outside_people) outside.push(t('discord.outside_people'));
		if (c.callers.length)
			outside.push(t('discord.outside_callers', { count: formatNumber(c.callers.length) }));
	}
	let out = outside.length ? formatWords(outside) : t('discord.outside_nobody');
	if (outside.length && c.has_pin) out = t('discord.outside_with_pin', { who: out });
	return [inside, t('discord.outside_line', { who: out })];
}

/** The numbers of a text area: one per line, or separated by commas or semicolons. */
export function parseCallers(text: string): string[] {
	return text
		.split(/[\n,;]+/)
		.map((s) => s.trim())
		.filter((s) => s !== '');
}

export type InsideMode = 'own' | 'departments' | 'everyone';

/** The sheet's fields. */
export interface ChannelForm {
	department_id: string;
	server: string; // "<bot id>/<guild id>"
	channel_id: string;
	number: string;
	name: string;
	inside: InsideMode;
	inside_department_ids: string[];
	outside_anyone: boolean;
	outside_people: boolean;
	callers: string;
	pin: string;
	remove_pin: boolean;
	show_caller_name: boolean;
	max_minutes: string;
	alone_seconds: string;
	fallback: Destination | null;
	welcome: string;
	waiting: Waiting;
	music_class: string;
	mute_hint: boolean;
	message: boolean;
	ping_role: string;
	control_role: string;
	show_number: boolean;
	sound_join: string;
	sound_leave: string;
	sound_ring: string;
}

/** The form for a new channel or a channel to change. */
export function channelForm(c: DiscordChannel | null, defaultDepartment: string): ChannelForm {
	if (!c)
		return {
			department_id: defaultDepartment,
			server: '',
			channel_id: '',
			number: '',
			name: '',
			inside: 'own',
			inside_department_ids: [],
			outside_anyone: false,
			outside_people: true,
			callers: '',
			pin: '',
			remove_pin: false,
			show_caller_name: false,
			max_minutes: '180',
			alone_seconds: '0',
			fallback: null,
			welcome: 'standard',
			waiting: 'music',
			music_class: '',
			mute_hint: true,
			message: true,
			ping_role: '',
			control_role: '',
			show_number: false,
			sound_join: 'standard',
			sound_leave: 'standard',
			sound_ring: 'none'
		};
	return {
		department_id: c.department_id,
		server: `${c.bot_id}/${c.guild_id}`,
		channel_id: c.channel_id,
		number: c.number,
		name: c.name,
		inside: c.inside_everyone ? 'everyone' : c.inside_department_ids.length ? 'departments' : 'own',
		inside_department_ids: [...c.inside_department_ids],
		outside_anyone: c.outside_anyone,
		outside_people: c.outside_people,
		callers: c.callers.join('\n'),
		pin: '',
		remove_pin: false,
		show_caller_name: c.show_caller_name,
		max_minutes: String(c.max_minutes),
		alone_seconds: String(c.alone_seconds),
		fallback: c.fallback,
		welcome: c.welcome,
		waiting: c.waiting,
		music_class: c.music_class,
		mute_hint: c.mute_hint,
		message: c.message,
		ping_role: c.ping_role,
		control_role: c.control_role,
		show_number: c.show_number,
		sound_join: c.sound_join,
		sound_leave: c.sound_leave,
		sound_ring: c.sound_ring
	};
}

/** What a save sends: all fields; the PIN only when it changes. */
export function channelInput(f: ChannelForm): ChannelInput {
	const [bot_id = '', guild_id = ''] = f.server.split('/');
	// What is no number is refused by the server, with the setting's own words
	const whole = (s: string) => {
		const n = Number.parseInt(s, 10);
		return Number.isFinite(n) ? n : -1;
	};
	const body: ChannelInput = {
		department_id: f.department_id,
		bot_id,
		guild_id,
		channel_id: f.channel_id,
		number: f.number.trim(),
		name: f.name.trim(),
		inside_everyone: f.inside === 'everyone',
		inside_department_ids: f.inside === 'departments' ? f.inside_department_ids : [],
		outside_anyone: f.outside_anyone,
		outside_people: f.outside_people,
		callers: parseCallers(f.callers),
		show_caller_name: f.show_caller_name,
		max_minutes: whole(f.max_minutes),
		alone_seconds: whole(f.alone_seconds),
		fallback: f.fallback,
		welcome: f.welcome,
		waiting: f.waiting,
		music_class: f.music_class,
		mute_hint: f.mute_hint,
		message: f.message,
		ping_role: f.ping_role,
		control_role: f.control_role,
		show_number: f.show_number,
		sound_join: f.sound_join,
		sound_leave: f.sound_leave,
		sound_ring: f.sound_ring
	};
	if (f.remove_pin) body.pin = '';
	else if (f.pin.trim() !== '') body.pin = f.pin.trim();
	return body;
}
