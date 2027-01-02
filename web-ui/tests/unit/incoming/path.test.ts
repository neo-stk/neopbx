/**
 * The words of a number's path and the live events that change it
 * (src/lib/incoming), with the English texts.
 */
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { IncomingPath, IncomingStep } from '../../../src/lib/api/incoming.ts';
import { setStrings, t } from '#lib/i18n/i18n.svelte.ts';
import { relevantEvent } from '../../../src/lib/incoming/live.ts';
import { editHref, nextText, optionText, rows, sentence, stepText } from '../../../src/lib/incoming/path.ts';
import { weekSummary } from '../../../src/lib/officehours/hours.ts';

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));

const step = (s: Partial<IncomingStep>): IncomingStep => ({
	kind: 'extension',
	id: '',
	number: '',
	name: '',
	hidden: false,
	offline: false,
	during: null,
	elsewhere: false,
	when: '',
	after_seconds: 0,
	reason: '',
	keys: null,
	...s
});

const path = (p: Partial<IncomingPath>): IncomingPath => ({
	did_id: '1',
	number: '+493023125100',
	name: 'Main number',
	department_id: '1',
	trunk_id: '1',
	schedule: null,
	open: [],
	closed: null,
	break: null,
	holiday: null,
	caller_rules: 0,
	fax_detect: false,
	...p
});

const clara = step({ id: '1', number: '200', name: 'Clara Fernhill' });
const menu = step({
	kind: 'ivr_menu',
	id: '4',
	number: '800',
	name: 'Main menu',
	keys: [
		{ key: '1', step: step({ kind: 'queue', id: '2', number: '700', name: 'Support line' }) },
		{ key: '0', step: step({ kind: 'ring_group', id: '3', number: '600', name: 'Front desk' }) }
	]
});

describe('the steps of a path', () => {
	test('name a destination with its number, a box and a menu by name', () => {
		expect(stepText(clara, t)).toBe('Clara Fernhill 200');
		expect(stepText(menu, t)).toBe('Main menu');
		expect(stepText(step({ kind: 'voicemail', id: '9', number: '590', name: 'Main' }), t)).toBe(
			'Shared voicemail: Main'
		);
		expect(stepText(step({ kind: 'personal_voicemail', id: '9', name: 'Lukas Meyer' }), t)).toBe(
			"Lukas Meyer's voicemail"
		);
		expect(stepText(step({ kind: 'external_number', number: '+493023125990' }), t)).toBe(
			'Outside number +49 30 23125 990'
		);
	});

	test('tell only the kind of a destination the person may not see', () => {
		expect(stepText(step({ kind: 'ivr_menu', hidden: true }), t)).toBe('Menu you cannot see');
		expect(stepText(step({ kind: 'some_new_kind', hidden: true }), t)).toBe('some_new_kind you cannot see');
	});

	test('say why a number refuses calls', () => {
		expect(stepText(step({ kind: 'refuse', reason: 'line_off' }), t)).toBe('Line off, calls are refused');
		expect(stepText(step({ kind: 'refuse', reason: 'not_set' }), t)).toBe('Not set, calls are refused');
		expect(stepText(step({ kind: 'refuse', reason: '' }), t)).toBe('Calls are refused');
	});

	test('say how the call gets to the next step', () => {
		const box = step({ kind: 'personal_voicemail', id: '9', name: 'Clara Fernhill' });
		expect(nextText({ ...box, when: 'no_answer', after_seconds: 20 }, t)).toBe(
			"After 20 s, Clara Fernhill's voicemail"
		);
		expect(nextText({ ...box, when: 'at_once' }, t)).toBe("Straight to Clara Fernhill's voicemail");
		expect(nextText(step({ kind: 'end', when: 'no_answer', after_seconds: 30 }), t)).toBe(
			'After 30 s, The call ends'
		);
		// The menu plays again before it gives up, so its wait for a key is no time to promise
		expect(nextText({ ...box, when: 'no_key', after_seconds: 5 }, t)).toBe("Clara Fernhill's voicemail");
	});

	test('a menu key that sends the call nowhere says what it does', () => {
		expect(optionText({ action: 'repeat', language: '' }, t)).toBe('Play the menu again');
		expect(optionText({ action: 'end_call', language: '' }, t)).toBe('Hang up');
		expect(optionText({ action: 'language', language: 'en' }, t)).toMatch(/^Language English/);
	});
});

describe('the lines of a path', () => {
	test('one line, Always, for a number without office hours', () => {
		const r = rows(path({ open: [clara, step({ kind: 'end', when: 'no_answer', after_seconds: 30 })] }), t);
		expect(r).toHaveLength(1);
		expect(r[0]).toMatchObject({ cond: 'always', first: { text: 'Clara Fernhill 200', tone: 'main' } });
		expect(r[0]?.next?.text).toBe('After 30 s, The call ends');
	});

	test('open hours and outside them, a break only when it differs', () => {
		const p = path({
			schedule: { id: '1', name: 'Berlin office', state: 'open', hidden: false },
			open: [
				menu,
				step({ kind: 'extension', id: '1', name: 'Clara Fernhill', when: 'no_key', after_seconds: 5 })
			],
			closed: [step({ kind: 'voicemail', id: '9', name: 'Main' })],
			break: [clara]
		});
		const r = rows(p, t);
		expect(r.map((x) => x.cond)).toEqual(['open', 'closed', 'break']);
		// A menu shows its keys, not the step without a key
		expect(r[0]?.branches).toEqual([
			{ key: '1', text: 'Support line 700' },
			{ key: '0', text: 'Front desk 600' }
		]);
		expect(r[0]?.next).toBeNull();
		expect(sentence(r[0]!, t)).toBe('Open hours: Main menu, 1 for Support line 700, 0 for Front desk 600');
	});

	test('a number with office hours that change nothing says Open hours', () => {
		const p = path({ schedule: { id: '1', name: '', state: '', hidden: true }, open: [clara] });
		expect(rows(p, t).map((x) => x.cond)).toEqual(['open']);
	});

	test('an offline person and a refused number stand out', () => {
		expect(rows(path({ open: [{ ...clara, offline: true }] }), t)[0]?.first).toEqual({
			text: 'Clara Fernhill 200 (offline)',
			tone: 'warn'
		});
		expect(rows(path({ open: [step({ kind: 'refuse', reason: 'line_off' })] }), t)[0]?.first.tone).toBe(
			'danger'
		);
	});

	test('the first step says what the path depends on, in a few words', () => {
		const text = (x: Parameters<typeof step>[0]) => rows(path({ open: [step(x)] }), t)[0]!.first;
		const queue = { kind: 'queue', id: '2', name: 'Support', number: '700' };
		const hours = (name: string) => ({ id: '3', name, state: 'open', hidden: !name });
		expect(text({ ...queue, offline: true })).toEqual({ text: 'Support 700 (nobody on duty)', tone: 'warn' });
		expect(text({ ...queue, during: hours('Summer hours') })).toEqual({
			text: 'Support 700 (only during Summer hours)',
			tone: 'main'
		});
		expect(text({ ...queue, during: hours('') }).text).toBe('Support 700 (only at some times)');
		expect(text({ ...clara, offline: true, elsewhere: true }).text).toBe(
			'Clara Fernhill 200 (offline, not every call)'
		);
		// Both at once: the one that is true for either
		expect(text({ ...queue, during: hours('Summer hours'), elsewhere: true }).text).toBe(
			'Support 700 (not every call)'
		);
		expect(text(queue).text).toBe('Support 700');
	});

	test('link each part to the page where it is changed', () => {
		expect(editHref('ivr_menu', '4')).toBe('/admin/incoming-calls/menus/4');
		expect(editHref('extension', '1')).toBe('/admin/people/extensions/1');
		expect(editHref('queue', '2')).toBe('/admin/incoming-calls/queues');
		expect(editHref('ivr_menu', '')).toBeNull();
		expect(editHref('end', 'x')).toBeNull();
	});
});

describe('live events', () => {
	const paths = [
		path({ trunk_id: '1', open: [{ ...clara, offline: true }] }),
		path({ trunk_id: '2', open: [menu] })
	];
	test('a person on a path who comes online reloads it, a change that keeps them offline does not', () => {
		const ev = (state: string, id = '1') => ({ type: 'extension.presence', extension: { id, state } });
		expect(relevantEvent(ev('idle'), paths)).toBe(true);
		expect(relevantEvent(ev('offline'), paths)).toBe(false);
		expect(relevantEvent(ev('idle', '99'), paths)).toBe(false);
	});

	test('a queue on a path reloads it when its first agent comes or the last one leaves', () => {
		const queue = step({ kind: 'queue', id: '5', offline: true });
		const ev = (agents?: Record<string, number>, id = '5') => ({
			type: 'queue.changed',
			queue: { id, agents }
		});
		const on = [path({ open: [queue] })];
		expect(relevantEvent(ev({ available: 1, logged_out: 2 }), on)).toBe(true);
		expect(relevantEvent(ev({ available: 0, on_break: 1, logged_out: 2 }), on)).toBe(false);
		expect(relevantEvent(ev({ available: 1 }, '6'), on)).toBe(false);
		expect(relevantEvent(ev(), on)).toBe(false);
		expect(relevantEvent(ev({ busy: 1 }), [path({ open: [{ ...queue, offline: false }] })])).toBe(false);
	});

	test("a status of a person on a path, a number's line and resync reload; other events do not", () => {
		expect(relevantEvent({ type: 'extension.status', status: { extension_id: '1' } }, paths)).toBe(true);
		expect(relevantEvent({ type: 'extension.status', status: { extension_id: '7' } }, paths)).toBe(false);
		expect(relevantEvent({ type: 'trunk.state', trunk: { id: '2' } }, paths)).toBe(true);
		expect(relevantEvent({ type: 'trunk.state', trunk: { id: '3' } }, paths)).toBe(false);
		expect(relevantEvent({ type: 'resync' }, paths)).toBe(true);
		expect(relevantEvent({ type: 'call.ringing', call: {} }, paths)).toBe(false);
	});
});

describe('a week in one line', () => {
	const day = (i: number) => ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'][i] ?? '';
	test('groups days with the same hours and leaves out closed days', () => {
		const hours = ['monday', 'tuesday', 'wednesday', 'thursday'].map((d) => ({
			day: d as 'monday',
			start: '08:30',
			end: '17:30'
		}));
		hours.push({ day: 'friday' as 'monday', start: '08:30', end: '15:00' });
		expect(weekSummary(hours, day, t)).toBe('Mon to Thu 08:30 to 17:30, Fri 08:30 to 15:00');
		expect(weekSummary([], day, t)).toBe('');
		expect(weekSummary([{ day: 'sunday', start: '10:00', end: '24:00' }], day, t)).toBe('Sun 10:00 to 00:00');
	});
});
