// @vitest-environment node
/**
 * A tried call played as it goes: the server answers with the whole call,
 * and the part shown ends at the first question nobody has answered yet.
 * The traces are the server's (order line, 2026-12-24).
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import detailJSON from '../../fixtures/callflows/detail.json';
import { CallFlowDetail, type FlowNode, type TraceEvent } from '../../../src/lib/api/callflows.ts';
import { scriptOf, upTo, type Answer, type Caller } from '../../../src/lib/callflows/try.ts';

const order = v.parse(CallFlowDetail, detailJSON).draft;
const nodes = new Map(order.nodes.map((n) => [n.id, n]));
const own = (type: string, id: string, config: FlowNode['config'] = {}): FlowNode => ({
	id,
	type,
	label: '',
	x: 0,
	y: 0,
	config
});

/** "ask said flow.enter_digits" as an event */
const trace = (lines: string[], types = nodes): TraceEvent[] =>
	lines.map((l) => {
		const [node_id = '', event = '', detail = ''] = l.split(' ');
		return {
			at: '',
			node_id,
			type: types.get(node_id)?.type ?? '',
			event: event as TraceEvent['event'],
			port: event === 'port' ? detail : '',
			detail
		};
	});
const seen = (events: TraceEvent[], given: Answer[], live = false, by = nodes) => {
	const r = upTo(events, { get: (id) => (id === '1' ? by : undefined) }, '1', given, live);
	return { last: r.events.length, ask: r.ask && `${r.ask.kind} ${r.ask.node.id}` };
};
const keys = (k: string): Answer => ({ kind: 'keys', keys: k });

const nothing = trace([
	'start entered',
	'start port next',
	'ask entered',
	'ask said flow.enter_digits',
	'ask said flow.enter_digits',
	'ask said flow.enter_digits',
	'ask port timeout',
	'goodbye entered',
	'goodbye said general.goodbye',
	'goodbye end disconnect'
]);

describe('the part of a call shown', () => {
	test('ends where the flow first waits for a key', () => {
		expect(seen(nothing, [])).toEqual({ last: 4, ask: 'input ask' });
	});

	test('a menu asks again after a wrong key, also one that says nothing, until it gives up', () => {
		const menu = (id: string) => own('menu', id, { options: ['1'], repeats: 1, max_invalid: 2 });
		const by = new Map([
			['m', menu('m')],
			['bye', own('disconnect', 'bye')]
		]);
		const silent = trace(['m entered', 'm heard 9', 'm port timeout', 'bye entered'], by);
		expect(seen(silent, [], false, by)).toEqual({ last: 2, ask: 'menu m' });
		expect(seen(silent, [keys('9')], false, by)).toEqual({ last: 2, ask: 'menu m' });
		expect(seen(silent, [keys('9'), keys('9')], false, by).ask).toBeNull();
		expect(seen(silent, [keys(''), keys('9')], false, by).ask).toBe('menu m');
		expect(seen(silent, [keys(''), keys('')], false, by).ask).toBeNull();
		expect(seen(silent, [keys('1')], false, by).ask).toBeNull();
		const spoken = trace(
			['m entered', 'm said a', 'm heard 9', 'm said a', 'm said a', 'm port timeout'],
			by
		);
		expect(seen(spoken, [keys('9')], false, by)).toEqual({ last: 4, ask: 'menu m' });
	});

	test('the key that ends an entry, alone, counts as none', () => {
		const by = new Map([['i', own('input', 'i', { stop_key: '#', repeats: 1 })]]);
		const events = trace(['i entered', 'i said a', 'i heard #', 'i said a', 'i port timeout'], by);
		expect(seen(events, [keys('#')], false, by)).toEqual({ last: 4, ask: 'input i' });
		expect(seen(events, [keys('#'), keys('#')], false, by).ask).toBeNull();
	});

	test('pressing nothing goes on to the next time it asks, and past the last one', () => {
		expect(seen(nothing, [keys('')])).toEqual({ last: 5, ask: 'input ask' });
		expect(seen(nothing, [keys(''), keys('')])).toEqual({ last: 6, ask: 'input ask' });
		expect(seen(nothing, [keys(''), keys(''), keys('')])).toEqual({ last: nothing.length, ask: null });
	});

	const entered = trace([
		'start entered',
		'ask entered',
		'ask said flow.enter_digits',
		'ask heard 4711#',
		'ask port valid',
		'wait entered',
		'wait said flow.please_wait',
		'wait port next',
		'shop entered',
		'shop request GET',
		'shop port error',
		'agent entered',
		'agent end transfer'
	]);

	test("asks for another system's answer when the call is at the request, not before", () => {
		expect(seen(entered, [])).toEqual({ last: 3, ask: 'input ask' });
		expect(seen(entered, [keys('4711#')])).toEqual({ last: 9, ask: 'request shop' });
		expect(seen(entered, [keys('4711#')], true)).toEqual({ last: entered.length, ask: null });
		const answer: Answer = { kind: 'request', node: 'shop', status: 200, body: '{}', fail: false };
		expect(seen(entered, [keys('4711#'), answer])).toEqual({ last: entered.length, ask: null });
	});

	test('a request made twice takes two answers; office hours one for every step that checks them', () => {
		const by = new Map([
			['h1', own('office_hours', 'h1', { schedule_id: '1' })],
			['h2', own('office_hours', 'h2', { schedule_id: '1' })],
			['r', own('http_request', 'r')]
		]);
		const events = trace(
			[
				'h1 entered',
				'h1 port open',
				'r entered',
				'r port ok',
				'h2 entered',
				'h2 port open',
				'r entered',
				'r port ok'
			],
			by
		);
		const open: Answer = { kind: 'hours', id: '1', state: 'open' };
		const answer: Answer = { kind: 'request', node: 'r', status: 200, body: '', fail: false };
		expect(seen(events, [], false, by)).toEqual({ last: 1, ask: 'hours h1' });
		expect(seen(events, [open], false, by)).toEqual({ last: 3, ask: 'request r' });
		expect(seen(events, [open, answer], false, by)).toEqual({ last: 7, ask: 'request r' });
		expect(seen(events, [open, answer, answer], false, by).ask).toBeNull();
	});

	test('each visit to a Discord channel takes an answer of its own, and the script names them by step', () => {
		const by = new Map([
			['d', own('discord', 'd')],
			['p', own('play', 'p')]
		]);
		const events = trace(
			['d entered', 'd port no_answer', 'p entered', 'p port next', 'd entered', 'd port ended'],
			by
		);
		const nobody: Answer = { kind: 'discord', node: 'd', end: 'no_answer' };
		const over: Answer = { kind: 'discord', node: 'd', end: 'ended' };
		expect(seen(events, [], false, by)).toEqual({ last: 1, ask: 'discord d' });
		expect(seen(events, [nobody], false, by)).toEqual({ last: 5, ask: 'discord d' });
		expect(seen(events, [nobody, over], false, by).ask).toBeNull();
		const caller: Caller = { number: '', did: '', when: '', source: 'draft' };
		expect(scriptOf(caller, [nobody, over]).discord).toEqual([
			{ node_id: 'd', end: 'no_answer' },
			{ node_id: 'd', end: 'ended' }
		]);
	});

	test('the questions of a flow this one runs are its own, also where a step has the same id', () => {
		const parent = new Map([
			['ask', own('play', 'ask')],
			['sub', own('sub_flow', 'sub', { flow_id: '2' })],
			['m', own('menu', 'm', { options: ['1'] })]
		]);
		const child = new Map([
			['ask', own('menu', 'ask', { options: ['1'] })],
			['h', own('office_hours', 'h', { schedule_id: '7' })]
		]);
		const at = (lines: string[], steps: Map<string, FlowNode>) => trace(lines, steps);
		const events = [
			...at(['ask entered', 'ask port next', 'sub entered'], parent),
			{ ...at(['sub end'], parent)[0]!, detail: 'sub_flow: 2' },
			...at(['ask entered', 'ask said a', 'ask port 1', 'h entered', 'h port open'], child),
			{ ...at(['h end'], child)[0]!, detail: 'went_back: 1' },
			...at(['sub port done', 'm entered', 'm said b', 'm port 1'], parent)
		];
		const flows = { get: (id: string) => (id === '1' ? parent : id === '2' ? child : undefined) };
		const ask = (given: Answer[]) => {
			const r = upTo(events, flows, '1', given, false);
			const last = r.events.at(-1)!;
			return r.ask && `${r.ask.kind} ${last.flow}/${r.ask.node.id}`;
		};
		expect(ask([])).toBe('menu 2/ask');
		expect(ask([keys('1')])).toBe('hours 2/h');
		const open: Answer = { kind: 'hours', id: '7', state: 'open' };
		expect(ask([keys('1'), open])).toBe('menu 1/m');
		expect(ask([keys('1'), open, keys('1')])).toBeNull();
	});
});

test('the script holds the keys in order, stays on the phone at a recording, and leaves out what nobody set', () => {
	const caller: Caller = { number: ' +493023125017 ', did: '', when: '', source: 'draft' };
	const script = scriptOf(caller, [
		{ kind: 'hours', id: '1', state: '' },
		keys('2'),
		{ kind: 'record', how: 'speak' },
		{ kind: 'queue', id: '7', look: 'busy' },
		{ kind: 'record', how: 'hang_up' }
	]);
	expect(script).toMatchObject({
		caller_number: '+493023125017',
		inputs: ['2', ''],
		hours: {},
		queues: { '7': { free: 0, logged_in: 1 } },
		recordings: ['speak', 'speak']
	});
	expect(script.did).toBeUndefined();
	// Requests go out for real only when that one call asks for it
	expect(script.live_requests).toBe(false);
	expect(scriptOf(caller, [], true).live_requests).toBe(true);
	// Each recording has its own answer (#3041)
	const answers = [
		{ kind: 'record', how: 'speak' },
		{ kind: 'record', how: 'silent' }
	] as const;
	expect(scriptOf(caller, answers).recordings).toEqual(['speak', 'silent']);
});
