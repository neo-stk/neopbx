// @vitest-environment node
/**
 * The logic of the Lines pages (src/lib/lines/lines.ts): a line's state in
 * words, a connection test's sentence, the calls of a line from the live
 * events and an outgoing rule as a sentence, with the real English texts.
 */
import { describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { EmergencyCaller, EmergencyRoute } from '../../../src/lib/api/callrules.ts';
import type { LineState } from '../../../src/lib/api/trunks.ts';
import {
	emergencyLinesText,
	TEST_RESULT,
	changesState,
	emergencySiteCallerText,
	emergencyStatement,
	historyKey,
	lineWords,
	ruleSentence,
	sinceKey,
	sinceKind,
	testWords,
	withCalls
} from '../../../src/lib/lines/lines.ts';

/** The English text of a key, with its values filled in */
function t(key: string, values: Record<string, string> = {}): string {
	let x: unknown = en;
	for (const part of key.split('.')) x = (x as Record<string, unknown>)?.[part];
	if (typeof x !== 'string') throw new Error(`no text for ${key}`);
	return x.replace(/\{(\w+)\}/g, (_, k: string) => values[k] ?? `{${k}}`);
}

const state = (s: Partial<LineState>): LineState => ({
	trunk_id: '1',
	state: 'up',
	reason: 'registered',
	since: '2026-12-08T06:02:00.000Z',
	since_at_least: false,
	calls_up: 0,
	server: '',
	server_since: null,
	...s
});

describe('a line in words', () => {
	test.each([
		[{ state: 'up', reason: 'registered' }, 'Registered', 'good', ''],
		[{ state: 'up', reason: 'reached' }, 'Connected', 'good', ''],
		[{ state: 'down', reason: 'rejected' }, 'Down', 'danger', 'The provider refused the sign-in'],
		[{ state: 'down', reason: 'not_registered' }, 'Down', 'danger', 'No answer to the sign-in'],
		[{ state: 'down', reason: 'unreachable' }, 'Down', 'danger', 'The provider does not answer'],
		[{ state: 'off', reason: '' }, 'Off', 'neutral', ''],
		[
			{ state: 'no_engine', reason: 'engine_off' },
			'Not known',
			'neutral',
			'The phone engine is off on this server'
		],
		[
			{ state: 'no_engine', reason: 'engine_lost' },
			'Not known',
			'warning',
			'The phone engine is not connected'
		],
		[
			{ state: 'up', reason: 'not_checked' },
			'Not checked',
			'neutral',
			'The line does not sign in, and nothing checks whether the provider answers'
		],
		[{ state: 'waiting', reason: '' }, 'Waiting for the phone engine', 'waiting', ''],
		[{ state: 'testing', reason: '' }, 'Testing', 'waiting', '']
	])('%o is %s', (s, label, tone, reason) => {
		const w = lineWords(state(s));
		expect(t(w.key)).toBe(label);
		expect(w.tone).toBe(tone);
		expect(w.reasonKey ? t(w.reasonKey) : '').toBe(reason);
	});

	test('while it loads it is checking', () => {
		expect(t(lineWords(null).key)).toBe('Checking');
	});

	test('red only for a line that is down', () => {
		for (const s of ['up', 'off', 'waiting', 'no_engine'])
			expect(lineWords(state({ state: s, reason: '' })).tone).not.toBe('danger');
	});
});

describe('what a connection test found', () => {
	test('every result the server names has a sentence that names the address where it helps', () => {
		for (const [result, w] of Object.entries(TEST_RESULT)) {
			expect(testWords(result)).toBe(w);
			expect(t(w.key, { host: 'sip.provider.example.com' })).not.toContain('{');
		}
		expect(t(testWords('rejected').key)).toContain('user name and the password');
		expect(t(testWords('no_answer').key, { host: 'sip.provider.example.com' })).toContain(
			'does not answer at sip.provider.example.com'
		);
		expect(testWords('rejected').tone).toBe('error');
		expect(testWords('signed_in').tone).toBe('ok');
		// The answer has not come within the test's time: said plainly, not as a failure
		expect(t(testWords('still_trying').key, { host: 'sip.provider.example.com' })).toContain(
			'has not answered the new sign-in yet'
		);
		expect(testWords('still_trying').tone).toBe('neutral');
	});

	test('a result it does not know says the test could not run', () => {
		expect(t(testWords('something_new').key)).toBe('The test could not run.');
	});
});

describe('the live events', () => {
	test('a trunk.calls event changes the calls of its line only', () => {
		const states = [state({ trunk_id: '1' }), state({ trunk_id: '2', calls_up: 1 })];
		const next = withCalls(states, { type: 'trunk.calls', trunk: { id: '2', calls_up: 3, state: 'up' } });
		expect(next.map((s) => s.calls_up)).toEqual([0, 3]);
		expect(next[0]).toBe(states[0]);
		expect(states[1]!.calls_up).toBe(1);
	});

	test('an event about another line, or without a count, changes nothing', () => {
		const states = [state({ trunk_id: '1', calls_up: 2 })];
		expect(withCalls(states, { type: 'trunk.calls', trunk: { id: '9', calls_up: 5 } })).toEqual(states);
		expect(withCalls(states, { type: 'trunk.calls', trunk: { id: '1' } })).toEqual(states);
		expect(withCalls(states, { type: 'trunk.calls' })).toEqual(states);
	});

	test('a change of state, of the phone engine or a resync loads the states again', () => {
		expect(changesState('trunk.state')).toBe(true);
		expect(changesState('trunk.testing')).toBe(true);
		expect(changesState('pbx.link')).toBe(true);
		expect(changesState('resync')).toBe(true);
		expect(changesState('trunk.calls')).toBe(false);
		expect(changesState('call.started')).toBe(false);
	});
});

describe("a line's history", () => {
	test("a change down says why by the rule of the line's state", () => {
		expect(t(historyKey({ state: 'up', reason: '' }))).toBe('Back up');
		expect(t(historyKey({ state: 'down', reason: 'rejected' }))).toBe(
			'Went down: the provider refused the sign-in'
		);
		expect(t(historyKey({ state: 'down', reason: 'unreachable' }))).toBe(
			'Went down: the provider does not answer'
		);
		expect(t(historyKey({ state: 'down', reason: 'not_registered' }))).toBe(
			'Went down: no answer to the sign-in'
		);
		expect(t(historyKey({ state: 'down', reason: '' }))).toBe('Went down');
	});
});

describe('since when', () => {
	test('the time alone on its own day, else the date as well', () => {
		const now = new Date('2026-12-08T15:00:00');
		expect(sinceKind(new Date('2026-12-08T06:02:00').toISOString(), now)).toBe('time');
		expect(sinceKind(new Date('2026-12-07T23:59:00').toISOString(), now)).toBe('dateTime');
	});

	test('"since at least" when the server cannot tell when the state began', () => {
		expect(t(sinceKey('lines.down_since', true))).toBe('Down since at least');
		expect(t(sinceKey('lines.up_since', true))).toBe('Up since at least');
		expect(t(sinceKey('lines.since', true))).toBe('since at least');
		expect(t(sinceKey('lines.down_since', false))).toBe('Down since');
	});
});

describe('an outgoing rule as a sentence', () => {
	const names: Record<string, string> = { '1': 'Main line', '2': 'Backup line' };
	const name = (id: string) => names[id] ?? id;

	test('numbers with a prefix go out over their lines in order', () => {
		expect(ruleSentence({ prefix: '00', trunk_ids: ['1', '2'] }, name, t)).toBe(
			'Numbers starting with 00 go out over Main line, then Backup line'
		);
	});

	test('a rule without a prefix speaks of every number', () => {
		expect(ruleSentence({ prefix: '', trunk_ids: ['2'] }, name, t)).toBe(
			'Every number goes out over Backup line'
		);
	});

	test('a rule without lines says the numbers are refused', () => {
		expect(ruleSentence({ prefix: '0', trunk_ids: [] }, name, t)).toBe(
			'Numbers starting with 0 have no line to go out over and are refused'
		);
		expect(ruleSentence({ prefix: '', trunk_ids: [] }, name, t)).toBe(
			'Every number has no line to go out over and is refused'
		);
	});
});

describe('what an emergency call does', () => {
	const names: Record<string, string> = { '1': 'Main line', '2': 'Backup line', '3': 'Sales line' };
	const lineName = (id: string) => names[id] ?? id;
	const deptName = (id: string) => ({ '7': 'Sales', '8': 'Support' })[id] ?? id;
	const phone = (n: string) => n;
	const tn = (one: string, other: string, count: number, values: Record<string, string> = {}) =>
		t(count === 1 ? one : other, { count: String(count), ...values });
	const route = (r: Partial<EmergencyRoute>): EmergencyRoute => ({
		department_id: '',
		lines: [],
		hidden_lines: 0,
		caller_id: '',
		gap: '',
		...r
	});
	const caller = (c: Partial<EmergencyCaller>): EmergencyCaller => ({
		extension_id: '20',
		extension: '202',
		name: 'Ole',
		department_id: '1',
		device_id: '',
		device_name: '',
		caller_id: '+493023125005',
		...c
	});

	test("names a line's second server after it, or first while the line runs on it (#2359)", () => {
		const text = emergencyLinesText(
			{
				lines: [
					{ trunk_id: '1', caller_id: '', last_resort: false, second_server: 'after' },
					{ trunk_id: '2', caller_id: '', last_resort: false, second_server: 'first' },
					{ trunk_id: '3', caller_id: '', last_resort: false }
				]
			},
			lineName,
			t,
			tn
		);
		expect(text).toBe(
			[
				t('lines.emergency_second_after', { line: 'Main line' }),
				t('lines.emergency_second_first', { line: 'Backup line' }),
				'Sales line'
			].join(t('lines.rule_then'))
		);
		expect(text).toContain('Main line and its second server');
		expect(text).toContain('Backup line (its second server first)');
	});

	test('the server route alone is one plain sentence', () => {
		const s = emergencyStatement(
			{
				numbers: ['110', '112'],
				routes: [
					route({
						lines: [
							{ trunk_id: '1', caller_id: '+493023125000', last_resort: false },
							{ trunk_id: '2', caller_id: '+493023125000', last_resort: false }
						],
						caller_id: '+493023125000'
					})
				],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.top).toBe(
			'An emergency call to 110 or 112 goes out over Main line, then Backup line and shows +493023125000 as the caller.'
		);
		expect(s.departments).toEqual([]);
	});

	test('departments and callers of their own are their own sentences, and the top says unless', () => {
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [
					route({
						lines: [
							{ trunk_id: '1', caller_id: '+493023125000', last_resort: false },
							{ trunk_id: '', caller_id: '', last_resort: false },
							{ trunk_id: '', caller_id: '', last_resort: false }
						]
					}),
					route({
						department_id: '7',
						lines: [
							{ trunk_id: '3', caller_id: '+493023125100', last_resort: false },
							{ trunk_id: '1', caller_id: '+493023125100', last_resort: false }
						],
						caller_id: '+493023125100',
						gap: 'trunk_off'
					})
				],
				callers: [
					caller({}),
					caller({ device_id: '5', device_name: 'Door phone', caller_id: '+493023125006' })
				]
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.top).toBe(
			'An emergency call to 112 goes out over Main line, then 2 lines you cannot see and shows the number of the line it takes as the caller, unless its department or extension has its own setting below.'
		);
		expect(s.departments).toEqual([
			{
				id: '7',
				name: 'Sales',
				text: 'Calls from Sales go out over Sales line, then Main line and show +493023125100.',
				lastResort: '',
				outgoingOff: '',
				hiding: '',
				off: 'The line chosen for Sales is off, so its calls take the other lines in this order.'
			}
		]);
		expect(s.callers.map((c) => c.text)).toEqual([
			'Ole (202) shows +493023125005.',
			'Door phone of Ole (202) shows +493023125006.'
		]);
	});

	test("other companies' lines are named as a last resort, also when the person cannot see them", () => {
		const hop = (trunk_id: string, last_resort = false) => ({ trunk_id, caller_id: '', last_resort });
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [
					route({ lines: [hop('2', true), hop('', true)] }),
					route({ department_id: '7', lines: [hop('3'), hop('1'), hop('2', true), hop('', true)] }),
					route({ department_id: '8', lines: [hop('3'), hop('', true)] })
				],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.topLastResort).toBe(
			"No line of the caller's company is on, so the call takes lines of other companies. The emergency service may then see the number of the line it takes."
		);
		expect(s.departments.map((d) => d.lastResort)).toEqual([
			'As a last resort the call takes Backup line, then 1 line you cannot see, lines of other companies. The emergency service may then see the number of the line it takes.',
			"As a last resort the call takes 1 line you cannot see, a line of another company. The emergency service may then see that line's number."
		]);
	});

	test('a line that cannot send the emergency caller ID is named under its route (P42a)', () => {
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [
					route({
						lines: [
							{ trunk_id: '1', caller_id: '+493023125099', last_resort: false, hides_caller_id: true },
							{ trunk_id: '2', caller_id: '+493023125099', last_resort: false }
						]
					}),
					route({ department_id: '7', lines: [{ trunk_id: '2', caller_id: '', last_resort: false }] })
				],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.topHiding).toBe(
			`${lineName('1')} cannot send the emergency caller ID: emergency calls over it show the line's own number.`
		);
		expect(s.departments.map((d) => d.hiding)).toEqual(['']);
	});

	test("a route without other companies' lines says nothing about them", () => {
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [route({ lines: [{ trunk_id: '1', caller_id: '', last_resort: false }] })],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.topLastResort).toBe('');
	});

	test('lines with outgoing calls off are named as tried only when every other line failed', () => {
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [
					route({
						lines: [
							{ trunk_id: '1', caller_id: '+493023125000', last_resort: false },
							{ trunk_id: '2', caller_id: '+493023125000', last_resort: false, outgoing_off: true }
						],
						caller_id: '+493023125000'
					}),
					route({
						department_id: '7',
						lines: [
							{ trunk_id: '3', caller_id: '+493023125100', last_resort: false },
							{ trunk_id: '1', caller_id: '+493023125100', last_resort: false, outgoing_off: true },
							{ trunk_id: '2', caller_id: '+493023125100', last_resort: false, outgoing_off: true }
						],
						caller_id: '+493023125100'
					})
				],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.topOutgoingOff).toBe(
			'A line with outgoing calls off comes last: the call takes Backup line only when every other line failed.'
		);
		expect(s.topLastResort).toBe('');
		expect(s.departments.map((d) => d.outgoingOff)).toEqual([
			'Lines with outgoing calls off come last: the call takes Main line, then Backup line only when every other line failed.'
		]);
	});

	test('when every line has outgoing calls off, the page says emergency calls still go out over them', () => {
		const s = emergencyStatement(
			{
				numbers: ['112'],
				routes: [
					route({
						lines: [
							{ trunk_id: '1', caller_id: '', last_resort: false, outgoing_off: true },
							{ trunk_id: '2', caller_id: '', last_resort: false, outgoing_off: true }
						]
					})
				],
				callers: []
			},
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.topOutgoingOff).toBe(
			'Every line has outgoing calls off: emergency calls still go out over them.'
		);
	});

	test('no line on leaves the top empty', () => {
		const s = emergencyStatement(
			{ numbers: ['112'], routes: [route({ gap: 'none' })], callers: [] },
			lineName,
			deptName,
			phone,
			t,
			tn
		);
		expect(s.top).toBe('');
	});
});

describe('what a phone at a site shows on emergency calls', () => {
	const dept = (id: string) => ({ '7': 'Sales' })[id] ?? id;
	const phone = (n: string) => n;
	const site = { site_id: '3', name: 'Hamburg', department_id: '7', caller_id: '+494066969900' };

	test('names the number and where it comes from', () => {
		expect(emergencySiteCallerText({ ...site, source: 'site' }, dept, phone, t)).toBe(
			"Phones at Hamburg show +494066969900 on emergency calls, the site's own number, unless the phone or its extension has one of its own."
		);
		expect(emergencySiteCallerText({ ...site, source: 'department' }, dept, phone, t)).toBe(
			'Phones at Hamburg show +494066969900 on emergency calls, the number of Sales, unless the phone or its extension has one of its own.'
		);
		expect(emergencySiteCallerText({ ...site, source: 'server' }, dept, phone, t)).toBe(
			"Phones at Hamburg show +494066969900 on emergency calls, the server's number, unless the phone or its extension has one of its own."
		);
		expect(emergencySiteCallerText({ ...site, caller_id: '', source: '' }, dept, phone, t)).toBe(
			'Phones at Hamburg show the number of the line each emergency call takes, unless the phone or its extension has one of its own.'
		);
	});
});
