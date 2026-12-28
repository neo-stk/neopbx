// @vitest-environment node
/**
 * The Discord pages' logic (lib/discord/discord.ts): channel names as the
 * bot sees them, a test's sentence, who gets into a channel and what the
 * channel sheet saves.
 */
import { describe, expect, test } from 'vitest';
import type { DiscordChannel, DiscordTestResult } from '../../../src/lib/api/discord.ts';
import {
	accessLines,
	channelForm,
	channelInput,
	parseCallers,
	testSentence,
	voiceLabel
} from '../../../src/lib/discord/discord.ts';

// t shows the key and its values, so a test sees which text was picked.
const t = (key: string, values?: Record<string, string | number>) =>
	values
		? `${key}(${Object.entries(values)
				.map(([k, v]) => `${k}=${v}`)
				.join(';')})`
		: key;

const channel: DiscordChannel = {
	id: '7',
	department_id: '2',
	bot_id: '1',
	guild_id: '1200000000000000001',
	guild_name: 'Fernhill IT',
	channel_id: '1300000000000000001',
	channel_name: 'Support',
	number: '850',
	name: 'Support',
	inside_everyone: false,
	inside_department_ids: [],
	outside_anyone: false,
	outside_people: false,
	callers: [],
	has_pin: false,
	show_caller_name: false,
	max_minutes: 180,
	alone_seconds: 0,
	fallback: null,
	welcome: 'standard',
	waiting: 'music' as const,
	music_class: '',
	mute_hint: true,
	created_at: '2026-12-01T10:00:00Z',
	updated_at: '2026-12-01T10:00:00Z',
	calls: 0,
	connected: false
};

describe('voiceLabel', () => {
	test('a channel the bot sees goes by its name', () => {
		expect(
			voiceLabel({ id: '100000000000000042', name: 'Support', configured_id: '', hidden: false }, t)
		).toBe('Support');
	});
	test('a hidden channel goes by its id, never by the placeholder Discord sends', () => {
		const label = voiceLabel({ id: '100000000000000042', name: '', configured_id: '', hidden: true }, t);
		expect(label).toBe('discord.channel_hidden(end=0042)');
	});
});

describe('testSentence', () => {
	test('a passed test names the channel', () => {
		expect(testSentence({ ok: true, reason: '', missing: [] }, 'Support', t)).toEqual({
			ok: true,
			text: 'discord.test_ok(channel=Support)'
		});
	});
	test('missing permissions are named in Discord words', () => {
		const r = testSentence(
			{ ok: false, reason: 'missing_permissions', missing: ['view_channel', 'speak'] },
			'Support',
			t
		);
		expect(r.ok).toBe(false);
		expect(r.text).toBe(
			'discord.test_missing_permissions(channel=Support;missing=discord.perm_view_channel and discord.perm_speak)'
		);
	});
	test('a reason the page does not know reads as voice unreachable', () => {
		const unknown = { ok: false, reason: 'something_new', missing: [] } as unknown as DiscordTestResult;
		expect(testSentence(unknown, 'Support', t).text).toBe(
			'discord.test_voice_unreachable(channel=Support;missing=)'
		);
	});
});

describe('accessLines', () => {
	const dept = (id: string) => `D${id}`;
	test('by default only the own department gets in, and nobody from outside', () => {
		expect(accessLines(channel, dept, t)).toEqual([
			'discord.inside_own',
			'discord.outside_line(who=discord.outside_nobody)'
		]);
	});
	test('departments, own mobiles and a list with a PIN', () => {
		const c = {
			...channel,
			inside_department_ids: ['2', '3'],
			outside_people: true,
			callers: ['+493023125001'],
			has_pin: true
		};
		expect(accessLines(c, dept, t)).toEqual([
			'discord.inside_departments(departments=D2 and D3)',
			'discord.outside_line(who=discord.outside_with_pin(who=discord.outside_people and discord.outside_callers(count=1)))'
		]);
	});
	test('everyone inside wins over a department list', () => {
		expect(accessLines({ ...channel, inside_everyone: true, inside_department_ids: ['3'] }, dept, t)[0]).toBe(
			'discord.inside_everyone'
		);
	});
	test('anyone from outside stands for the list and own mobiles, with the PIN', () => {
		const c = {
			...channel,
			outside_anyone: true,
			outside_people: true,
			callers: ['+493023125001'],
			has_pin: true
		};
		expect(accessLines(c, dept, t)[1]).toBe(
			'discord.outside_line(who=discord.outside_with_pin(who=discord.outside_anyone))'
		);
	});
	test('a PIN without anyone from outside does not open the channel', () => {
		expect(accessLines({ ...channel, has_pin: true }, dept, t)[1]).toBe(
			'discord.outside_line(who=discord.outside_nobody)'
		);
	});
});

describe('the channel sheet', () => {
	test('callers split on lines, commas and semicolons', () => {
		expect(parseCallers(' +493023125001\n\n+493023125002, +493023125003;')).toEqual([
			'+493023125001',
			'+493023125002',
			'+493023125003'
		]);
	});
	test('a channel saves back unchanged and keeps its PIN', () => {
		const c = {
			...channel,
			inside_department_ids: ['3'],
			callers: ['+493023125001'],
			has_pin: true,
			max_minutes: 30,
			alone_seconds: 45,
			fallback: { kind: 'queue', id: '1' },
			welcome: 'announcement.3',
			waiting: 'ringing' as const,
			mute_hint: false
		};
		const body = channelInput(channelForm(c, '2'));
		expect(body).toEqual({
			department_id: '2',
			bot_id: '1',
			guild_id: '1200000000000000001',
			channel_id: '1300000000000000001',
			number: '850',
			name: 'Support',
			inside_everyone: false,
			inside_department_ids: ['3'],
			outside_anyone: false,
			outside_people: false,
			callers: ['+493023125001'],
			show_caller_name: false,
			max_minutes: 30,
			alone_seconds: 45,
			fallback: { kind: 'queue', id: '1' },
			welcome: 'announcement.3',
			waiting: 'ringing',
			music_class: '',
			mute_hint: false
		});
		expect('pin' in body).toBe(false);
	});
	test('a new PIN is sent, and removing sends an empty one', () => {
		const f = channelForm(channel, '2');
		expect(channelInput({ ...f, pin: ' 582946 ' }).pin).toBe('582946');
		expect(channelInput({ ...f, pin: '582946', remove_pin: true }).pin).toBe('');
	});
	test('departments are only sent when the sheet limits to them', () => {
		const f = { ...channelForm(channel, '2'), inside_department_ids: ['3'] };
		expect(channelInput({ ...f, inside: 'everyone' }).inside_department_ids).toEqual([]);
		expect(channelInput({ ...f, inside: 'everyone' }).inside_everyone).toBe(true);
		expect(channelInput({ ...f, inside: 'departments' }).inside_department_ids).toEqual(['3']);
	});
	test('minutes that are not a number are sent as -1 for the server to refuse', () => {
		expect(channelInput({ ...channelForm(null, '2'), max_minutes: 'abc' }).max_minutes).toBe(-1);
	});
});
