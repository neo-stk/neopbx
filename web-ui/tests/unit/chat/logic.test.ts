// @vitest-environment node
import { describe, expect, test } from 'vitest';
import {
	authorAvatar,
	canDelete,
	canEdit,
	compareIds,
	conversationSub,
	conversationTitle,
	dayBreaks,
	deliveryKey,
	newestId,
	noticeMinutesValue,
	prependPage,
	previewText,
	startsGroup,
	systemText,
	typingText,
	upsertMessage,
	withOnline
} from '../../../src/lib/chat/logic.ts';
import { conv, msg } from './fixtures.ts';

const t = (key: string, params?: Record<string, string | number>) =>
	params
		? `${key}(${Object.entries(params)
				.map(([k, v]) => `${k}=${v}`)
				.join(',')})`
		: key;

describe('the order of a thread', () => {
	test('ids compare as numbers written as text', () => {
		expect(compareIds('9', '10')).toBeLessThan(0);
		expect(compareIds('100', '99')).toBeGreaterThan(0);
		expect(compareIds('42', '42')).toBe(0);
	});

	test('a message goes into its place, and a newer copy replaces it', () => {
		let list = [msg('1'), msg('3')];
		list = upsertMessage(list, msg('2'));
		expect(list.map((m) => m.id)).toEqual(['1', '2', '3']);
		list = upsertMessage(list, msg('2', { body: 'changed' }));
		expect(list.map((m) => m.body)).toEqual(['Hello', 'changed', 'Hello']);
		expect(list).toHaveLength(3);
	});

	test("the server's copy takes the place of the sender's pending one", () => {
		let list = [msg('5'), msg('pending-c-1', { client_id: 'c-1' })];
		list = upsertMessage(list, msg('6', { client_id: 'c-1' }));
		expect(list.map((m) => m.id)).toEqual(['5', '6']);
		// A message of someone else arriving meanwhile stays before the pending one
		list = upsertMessage([msg('5'), msg('pending-c-2', { client_id: 'c-2' })], msg('6'));
		expect(list.map((m) => m.id)).toEqual(['5', '6', 'pending-c-2']);
		expect(newestId(list)).toBe('6');
	});

	test('an older page joins in front without doubles', () => {
		const list = prependPage([msg('4'), msg('5')], [msg('2'), msg('3'), msg('4')]);
		expect(list.map((m) => m.id)).toEqual(['2', '3', '4', '5']);
	});
});

describe('who may change a message', () => {
	const now = Date.parse('2026-12-06T09:30:00.000Z');
	test('the author, within the window, of a message not deleted', () => {
		expect(canEdit(msg('1'), '2', now)).toBe(true);
		expect(canEdit(msg('1'), '3', now)).toBe(false);
		expect(canEdit(msg('1'), '2', Date.parse('2026-12-06T10:00:01.000Z'))).toBe(false);
		expect(canEdit(msg('1', { deleted: true }), '2', now)).toBe(false);
		expect(canEdit(msg('1', { editable_until: null }), '2', now)).toBe(false);
	});

	test('the author deletes, a moderator too, nobody a system line, and an SMS that went out stays', () => {
		expect(canDelete(msg('1'), '2', false)).toBe(true);
		expect(canDelete(msg('1'), '3', false)).toBe(false);
		expect(canDelete(msg('1'), '3', true)).toBe(true);
		expect(canDelete(msg('1', { author: { kind: 'system', id: '', name: '' } }), '2', true)).toBe(false);
		expect(canDelete(msg('1', { direction: 'out', delivery: 'sent' }), '2', false)).toBe(false);
		expect(canDelete(msg('1', { direction: 'out', delivery: 'queued' }), '2', false)).toBe(true);
		expect(canDelete(msg('pending-x'), '2', true)).toBe(false);
	});
});

describe('the look of a thread', () => {
	test('a day break before the first message of each day', () => {
		const list = [msg('1'), msg('2'), msg('3', { created_at: '2026-12-07T08:00:00.000Z' })];
		const breaks = dayBreaks(list, (iso) => iso.slice(0, 10));
		expect([...breaks]).toEqual(['1', '3']);
	});

	test('messages of one author within five minutes are one group', () => {
		const a = msg('1');
		expect(startsGroup(undefined, a)).toBe(true);
		expect(startsGroup(a, msg('2', { created_at: '2026-12-06T09:04:00.000Z' }))).toBe(false);
		expect(startsGroup(a, msg('2', { created_at: '2026-12-06T09:06:00.000Z' }))).toBe(true);
		expect(startsGroup(a, msg('2', { author: { kind: 'account', id: '3', name: 'Ada' } }))).toBe(true);
		expect(startsGroup(a, msg('2', { system: { code: 'taken', vars: {} } }))).toBe(true);
	});

	test('who types, until their time ends', () => {
		const typing = new Map([
			['2', { name: 'Ben', until: 2000 }],
			['3', { name: 'Ada', until: 500 }]
		]);
		expect(typingText(typing, 1000, t)).toBe('chat.typing_one(name=Ben)');
		expect(typingText(typing, 100, t)).toBe('chat.typing_many(count=2)');
		expect(typingText(typing, 3000, t)).toBe('');
	});
});

describe('the words of a list', () => {
	test('a system line in the reader language, an unknown code as it is', () => {
		expect(systemText({ code: 'taken', vars: { name: 'Ben' } }, t)).toBe('chat.system.taken(name=Ben)');
		expect(systemText({ code: 'new_thing', vars: {} }, t)).toBe('new_thing');
	});

	test('the preview names the author except in a direct conversation', () => {
		const last = {
			id: '9',
			author_name: 'Ada',
			text: 'Hi',
			system: null,
			files: 0,
			deleted: false,
			created_at: '2026-12-06T09:00:00.000Z'
		};
		expect(previewText(conv({ last_message: last }), t)).toBe('chat.preview_by(name=Ada,text=Hi)');
		expect(previewText(conv({ kind: 'direct', last_message: last }), t)).toBe('Hi');
		expect(previewText(conv({ last_message: { ...last, deleted: true } }), t)).toBe('chat.message_deleted');
		expect(previewText(conv({ kind: 'direct', last_message: { ...last, text: '', files: 2 } }), t)).toBe(
			'chat.files_count(count=2)'
		);
		expect(previewText(conv(), t)).toBe('');
	});

	test('the line of a conversation with a customer says where it waits or who has it', () => {
		const ext = conv({
			kind: 'external',
			channel_address: '+493023125005',
			state: 'waiting',
			destination_name: '600 Support line'
		});
		expect(conversationSub(ext, t)).toBe('chat.sms_via(number=+49 30 23125 005), 600 Support line');
		// A queue's chat says whom it is offered to (#523).
		const ben = { id: '2', username: 'ben', name: 'Ben Schulz' };
		expect(conversationSub({ ...ext, offered_to: ben, offered_to_me: true }, t)).toBe(
			'chat.sms_via(number=+49 30 23125 005), 600 Support line, chat.offered_to_you'
		);
		expect(conversationSub({ ...ext, offered_to: ben }, t)).toBe(
			'chat.sms_via(number=+49 30 23125 005), 600 Support line, chat.offered_to(name=Ben Schulz)'
		);
		expect(
			conversationSub(
				{ ...ext, state: 'active', assignee: { id: '2', username: 'ben', name: 'Ben Schulz' } },
				t
			)
		).toBe('chat.sms_via(number=+49 30 23125 005), chat.taken_by(name=Ben Schulz)');
		expect(conversationSub(conv(), t)).toBe('chat.members_count(count=4)');
	});

	test('a customer known only by their number has it written as a number', () => {
		expect(conversationTitle({ kind: 'external', title: '+493023125821' })).toBe('+49 30 23125 821');
		expect(conversationTitle({ kind: 'external', title: 'Frieda Lorenz' })).toBe('Frieda Lorenz');
		expect(conversationTitle({ kind: 'group', title: '2026' })).toBe('2026');
	});
});

describe('withOnline (#524)', () => {
	const members = [
		{ id: '3', name: 'Mira Novak', online: true },
		{ id: '5', name: 'Ben Schulz', online: false }
	];
	const event = (account_id: unknown, online: unknown) => ({
		type: 'chat.online',
		chat: { account_id, online }
	});

	test('a person coming online or going changes only their row', () => {
		const next = withOnline(members, event('5', true));
		expect(next.map((m) => m.online)).toEqual([true, true]);
		expect(next[0]).toBe(members[0]);
		expect(withOnline(next, event('3', false)).map((m) => m.online)).toEqual([false, true]);
	});

	test('anything else leaves the very list', () => {
		expect(withOnline(members, event('5', false))).toBe(members);
		expect(withOnline(members, event('9', true))).toBe(members);
		expect(withOnline(members, { type: 'chat.typing', chat: { account_id: '5', online: true } })).toBe(
			members
		);
		expect(withOnline(members, event(5, true))).toBe(members);
		expect(withOnline(members, event('5', 'yes'))).toBe(members);
		expect(withOnline(members, null)).toBe(members);
	});
});

describe('authorAvatar (#1102)', () => {
	test('an account by its id, so its picture loads; a contact by name, a number by the person glyph', () => {
		expect(authorAvatar({ kind: 'account', id: '5', name: 'Ben Schulz' })).toEqual({
			id: '5',
			display_name: 'Ben Schulz'
		});
		expect(authorAvatar({ kind: 'contact', id: '9', name: 'Greta Lindqvist' })).toBe('Greta Lindqvist');
		expect(authorAvatar({ kind: 'contact', id: '9', name: '+49 30 23125 821' })).toBe('');
		expect(authorAvatar({ kind: 'contact', id: '9', name: '030 23125 821' })).toBe('');
	});
});

describe('the supervisor notice of an SMS number', () => {
	test('takes 0 or 1 to 1440 minutes and nothing else', () => {
		expect(noticeMinutesValue('0')).toBe(0);
		expect(noticeMinutesValue(' 15 ')).toBe(15);
		expect(noticeMinutesValue('1')).toBe(1);
		expect(noticeMinutesValue('1440')).toBe(1440);
		for (const bad of ['', '1441', '-1', '1.5', 'ten', '15m']) expect(noticeMinutesValue(bad)).toBeNull();
	});
});

test('a message that may have gone out does not say "Not delivered"', () => {
	expect(deliveryKey(msg('1', { delivery: 'failed', delivery_error: 'seven: code 202' }))).toBe(
		'chat.delivery.failed'
	);
	expect(deliveryKey(msg('1', { delivery: 'failed', delivery_error: 'outcome_unknown' }))).toBe(
		'chat.delivery.unknown'
	);
	expect(deliveryKey(msg('1'))).toBe('');
});
