// @vitest-environment node
/**
 * The call pages' logic (lib/calls) with answers recorded from a seeded
 * server (tests/fixtures/calls): the call log's view and query, the
 * timeline of a call, the live list following the console's events, and
 * the overview's words and order.
 */
import fs from 'node:fs';
import path from 'node:path';
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { wrapped } from '../../../src/lib/api/client.ts';
import {
	Call,
	CallFilters,
	CallPage,
	LiveCallPage,
	Overview,
	type LiveCall
} from '../../../src/lib/api/calls.ts';
import {
	OUTCOME_KEY,
	RESULT_KEY,
	SEGMENT_KEY,
	callLogQuery,
	callLogViewFromParams,
	callLogViewSearch,
	filtered,
	namesFrom,
	outcomeTone,
	timeline
} from '../../../src/lib/calls/calllog.ts';
import {
	applyEvent,
	isCallEvent,
	mapOf,
	mayHangUp,
	ordered,
	runningSeconds,
	sideText,
	stateOf
} from '../../../src/lib/calls/live.ts';
import { devicesInOrder, linkWords, reloadsOverview, trunksUp } from '../../../src/lib/calls/overview.ts';
import { dispatch, onConsoleEvents } from '../../../src/lib/shell/live-events.svelte.ts';

const dir = path.resolve(__dirname, '../../fixtures/calls');
const read = <S extends v.GenericSchema>(name: string, schema: S): v.InferOutput<S> =>
	v.parse(wrapped(schema), JSON.parse(fs.readFileSync(path.join(dir, `${name}.json`), 'utf8')));

describe('the call log view', () => {
	test('reads the address and leaves out what does not read', () => {
		const view = callLogViewFromParams(
			new URLSearchParams('direction=inbound&outcome=busy&from=2026-12-01&to=yesterday&page=3&extension=7')
		);
		expect(view).toMatchObject({
			direction: 'inbound',
			outcome: 'busy',
			from: '2026-12-01',
			to: '',
			page: 3,
			extension: '7'
		});
		expect(callLogViewFromParams(new URLSearchParams('direction=sideways&outcome=x&page=-2'))).toMatchObject({
			direction: '',
			outcome: '',
			page: 1
		});
	});

	test('writes the address back and knows when it filters', () => {
		const view = callLogViewFromParams(new URLSearchParams('number=231&page=2'));
		expect(callLogViewSearch(view)).toBe('?number=231&page=2');
		expect(callLogViewSearch({ ...view, number: '', page: 1 })).toBe('');
		expect(filtered(view)).toBe(true);
		expect(filtered({ ...view, number: '' })).toBe(false);
	});

	test('asks for whole days and the server names of the filters', () => {
		const q = callLogQuery(
			callLogViewFromParams(
				new URLSearchParams('from=2026-12-01&to=2026-12-01&trunk=1&department=4&extension=9')
			)
		);
		expect(q.trunk_id).toBe('1');
		expect(q.department_id).toBe('4');
		expect(q.extension_id).toBe('9');
		expect(Date.parse(q.to ?? '') - Date.parse(q.from ?? '')).toBe(24 * 3600 * 1000);
	});
});

describe('the words of a call', () => {
	test('every outcome has a text and a tone', () => {
		expect(outcomeTone('answered')).toBe('good');
		expect(outcomeTone('no_answer')).toBe('warning');
		expect(outcomeTone('trunks_failed')).toBe('danger');
		expect(OUTCOME_KEY.trunks_failed).toBe('calls.outcome_trunks_failed');
	});

	test('a call voicemail took has its outcome, segment and results in English', () => {
		const en = JSON.parse(
			fs.readFileSync(
				path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
				'utf8'
			)
		) as { calls: Record<string, string> };
		const text = (key: string | undefined) => en.calls[(key ?? '').replace(/^calls\./, '')];
		expect(outcomeTone('voicemail')).toBe('warning');
		expect(text(OUTCOME_KEY.voicemail)).toBe('Voicemail');
		expect(text(SEGMENT_KEY.voicemail)).toBe('Voicemail');
		expect(text(RESULT_KEY.message)).toBe('left a message');
		for (const result of ['box_full', 'operator', 'call_back', 'call_back_refused'])
			expect(text(RESULT_KEY[result])).toBeTruthy();
	});

	test('a call into a Discord channel has its outcome, segment and results in English', () => {
		const en = JSON.parse(
			fs.readFileSync(
				path.resolve(__dirname, '../../../../neopbx-server/console/static/files/lang/en.json'),
				'utf8'
			)
		) as Record<string, Record<string, string>>;
		const text = (key: string | undefined) => {
			const [group, name] = (key ?? '').split('.');
			return en[group ?? '']?.[name ?? ''];
		};
		expect(text(OUTCOME_KEY.discord_refused)).toBe('Not let into Discord');
		expect(text(SEGMENT_KEY.discord_channel)).toBe('Discord channel');
		// engine/discord.go: discordReason and Leave
		for (const result of ['left', 'busy', 'full', 'unavailable', 'removed', 'lost', 'time_up', 'ended'])
			expect(text(RESULT_KEY[result]), result).toBeTruthy();
		// The filter keeps the outcome from the address
		expect(callLogViewFromParams(new URLSearchParams('outcome=discord_refused')).outcome).toBe(
			'discord_refused'
		);
	});

	test('names come from the filter choices and stay empty for the rest', () => {
		const names = namesFrom(read('filters', CallFilters));
		expect(names.extension('3')).toBe('202 Lea Brandt');
		expect(names.trunk('1')).toBe('Main line');
		expect(names.department('999')).toBe('');
	});
});

describe('the timeline of a call', () => {
	test('puts the ringing and the talk on one scale from the start', () => {
		const call = read('call-answered', Call);
		const line = timeline(call);
		expect(line.length).toBe(256_000);
		const [ring, talk] = line.segments;
		expect(ring).toMatchObject({ what: 'ring', start: 0, end: 4000, offset: 0, result: 'answered' });
		expect(ring?.width).toBeCloseTo((4000 / 256_000) * 100, 5);
		expect(talk?.offset).toBeCloseTo(ring?.width ?? 0, 5);
		expect((talk?.offset ?? 0) + (talk?.width ?? 0)).toBeCloseTo(100, 5);
		const callee = line.legs.find((l) => l.what === 'callee');
		expect(callee?.answered).toBe(4000);
		expect(callee?.ringing).toBe(300);
	});

	test('a moment still gets a visible bar, and a call without steps none', () => {
		const call = read('call', Call);
		const line = timeline(call);
		expect(line.segments).toHaveLength(1);
		expect(line.segments[0]?.width).toBe(100);
		expect(timeline({ ...call, segments: [], legs: [] })).toMatchObject({ segments: [], legs: [] });
	});

	test('leaves out the steps inside a call flow, which can be 200', () => {
		const call = read('call', Call);
		const [first] = call.segments ?? [];
		if (!first) throw new Error('the call has no segment');
		const step = { ...first, kind: 'call_flow_node', detail: 'menu:main', result: '1' };
		expect(timeline({ ...call, segments: [first, step] }).segments).toHaveLength(1);
	});
});

describe('the live calls', () => {
	const page = read('live', LiveCallPage);
	const first = page.items[0] as LiveCall;

	test('an event adds, replaces and removes a call', () => {
		let calls = mapOf([]);
		const started = applyEvent(calls, { type: 'call.started', call: { ...first, state: 'routing' } });
		expect(started.kind).toBe('changed');
		if (started.kind === 'changed') calls = started.calls;
		const held = applyEvent(calls, { type: 'call.held', call: { ...first, on_hold: true } });
		if (held.kind !== 'changed') throw new Error('held changed nothing');
		expect(held.calls.get(first.id)?.on_hold).toBe(true);
		expect(stateOf(held.calls.get(first.id) as LiveCall).key).toBe('live_calls.state_on_hold');
		const ended = applyEvent(held.calls, { type: 'call.ended', call: { ...first, state: 'ended' } });
		if (ended.kind !== 'changed') throw new Error('ended changed nothing');
		expect(ended.calls.size).toBe(0);
		// The end of a call nobody showed changes nothing
		expect(applyEvent(ended.calls, { type: 'call.ended', call: first }).kind).toBe('none');
	});

	test('a resync or a change of the link loads again, a broken call is ignored', () => {
		expect(applyEvent(new Map(), { type: 'resync' }).kind).toBe('resync');
		expect(applyEvent(new Map(), { type: 'pbx.link', link: { connected: false } }).kind).toBe('resync');
		expect(applyEvent(new Map(), { type: 'call.started', call: { id: 'x' } }).kind).toBe('none');
		expect(applyEvent(new Map(), { type: 'device.registration' }).kind).toBe('none');
		expect(isCallEvent({ type: 'extension.presence' })).toBe(false);
		expect(isCallEvent({ type: 'call.transferred' })).toBe(true);
	});

	test('the list is oldest first and the timer counts from the answer', () => {
		const list = ordered(mapOf(page.items));
		expect(list.map((c) => c.started_at)).toEqual([...page.items.map((c) => c.started_at)].sort());
		const answered = list.find((c) => c.answered_at) as LiveCall;
		const at = Date.parse(answered.answered_at ?? '');
		expect(runningSeconds(answered, at + 65_500)).toBe(65);
		expect(runningSeconds({ ...answered, answered_at: null, started_at: 'never' }, at)).toBe(0);
	});

	test('a side is its name with the extension, or the number alone', () => {
		expect(sideText({ name: 'Mira Novak', extension: '300', number: '300' })).toEqual({
			name: 'Mira Novak',
			detail: '300'
		});
		expect(sideText({ name: '', extension: '', number: '+493023125990' })).toEqual({
			name: '+493023125990',
			detail: ''
		});
	});

	test('a call may be ended by its own side or with call.control in its department', () => {
		const call = { ...first, department_id: '4' };
		expect(mayHangUp(call, '', () => false)).toBe(false);
		expect(mayHangUp(call, call.from.extension_id, () => false)).toBe(true);
		expect(mayHangUp(call, '', (d) => d === '4')).toBe(true);
	});
});

describe('the console socket', () => {
	test('a batch reaches the listeners one event at a time, in order', () => {
		const got: string[] = [];
		const off = onConsoleEvents((e) => got.push(e.type));
		dispatch({
			type: 'batch',
			events: [{ type: 'call.started' }, { type: 'nonsense' }, 7, { type: 'call.ended' }]
		});
		dispatch({ type: 'resync' });
		off();
		expect(got).toEqual(['call.started', 'nonsense', 'call.ended', 'resync']);
	});
});

describe('the overview', () => {
	const owner = read('overview', Overview);
	const user = read('overview-user', Overview);

	test('says how the link is and counts the trunks that are up', () => {
		expect(linkWords(owner)).toMatchObject({ key: 'home.link_up', tone: 'good' });
		expect(linkWords({ ...owner, asterisk: 'off' }).key).toBe('home.link_off');
		expect(trunksUp(owner.trunks ?? [])).toEqual({ up: 0, on: 0 });
		expect(
			trunksUp([
				{ id: '1', name: 'a', enabled: true, state: 'up', registration: 'Registered', calls_up: 0 },
				{ id: '2', name: 'b', enabled: true, state: 'down', registration: 'Rejected', calls_up: 0 },
				{ id: '3', name: 'c', enabled: false, state: 'off', registration: '', calls_up: 0 }
			])
		).toEqual({ up: 1, on: 2 });
	});

	test('lists the devices that need a look first', () => {
		const devices = devicesInOrder(owner.devices ?? []);
		const firstRegistered = devices.findIndex((d) => d.registered);
		expect(firstRegistered).toBeGreaterThan(0);
		expect(devices.slice(0, firstRegistered).every((d) => d.enabled && !d.registered)).toBe(true);
		expect(user.trunks).toBeNull();
		expect(user.devices?.every((d) => d.extension === '301')).toBe(true);
	});

	test('loads again after the events that change it', () => {
		expect(reloadsOverview('device.registration')).toBe(true);
		expect(reloadsOverview('call.ringing')).toBe(false);
	});
});

describe('the recorded answers read through the console schemas', () => {
	test.each([
		['calls', CallPage],
		['call', Call],
		['call-answered', Call],
		['live', LiveCallPage],
		['filters', CallFilters],
		['overview', Overview],
		['overview-user', Overview]
	] as [string, v.GenericSchema][])('%s', (name, schema) => {
		expect(() => read(name, schema)).not.toThrow();
	});
});
