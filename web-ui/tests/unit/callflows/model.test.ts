// @vitest-environment node
/**
 * The designer's logic without DOM, with the catalogue and the order line
 * recorded from a seeded server (tests/fixtures/callflows).
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import listJSON from '../../fixtures/callflows/list.json';
import runJSON from '../../fixtures/callflows/run.json';
import versionsJSON from '../../fixtures/callflows/versions.json';
import {
	CallFlowDetail,
	CallFlowPage,
	Catalogue,
	Run,
	VersionPage,
	type FlowDocument,
	type FlowNode
} from '../../../src/lib/api/callflows.ts';
import {
	addNode,
	asksReach,
	connect,
	defaultsOf,
	exportName,
	exportText,
	findingsOfField,
	newNodeId,
	parseImport,
	placeFor,
	portsOf,
	pruneEdges,
	targetOf,
	updateNode,
	withReach
} from '../../../src/lib/callflows/model.ts';

const catalogue = v.parse(Catalogue, catalogueJSON);
const detail = v.parse(CallFlowDetail, detailJSON);
const doc: FlowDocument = detail.draft;
const comp = (type: string) => {
	const c = catalogue.components.find((x) => x.type === type);
	if (!c) throw new Error(type);
	return c;
};
const node = (id: string, type: string, config: Record<string, unknown>, x = 0, y = 0): FlowNode => ({
	id,
	type,
	label: '',
	x,
	y,
	config
});

describe('the recorded answers', () => {
	test('read through the console schemas', () => {
		expect(v.parse(CallFlowPage, listJSON).items.map((f) => f.number)).toEqual(['870', '871', '872']);
		expect(v.parse(VersionPage, versionsJSON).items.length).toBeGreaterThan(0);
		expect(v.parse(Run, runJSON).result).toBe('disconnect');
		expect(catalogue.components.map((c) => c.type)).toContain('http_request');
	});
});

describe('ports', () => {
	test('a menu offers its keys in keypad order before its fixed outputs', () => {
		const n = node('m', 'menu', { options: ['#', '2', '1', '*'] });
		expect(portsOf(n, catalogue)).toEqual(['1', '2', '*', '#', 'timeout', 'invalid']);
	});

	test('a condition offers its branches, then otherwise', () => {
		const n = node('c', 'condition', {
			branches: [
				{ id: 'vip', when: 'true' },
				{ id: 'late', when: 'false' }
			]
		});
		expect(portsOf(n, catalogue)).toEqual(['vip', 'late', 'else']);
	});

	test('the order line has the outputs the server knows', () => {
		const shop = doc.nodes.find((n) => n.id === 'shop');
		expect(shop && portsOf(shop, catalogue)).toEqual(['ok', 'error']);
	});
});

describe('edits', () => {
	test('a new node takes its component defaults, and a free id', () => {
		const { doc: next, id } = addNode(doc, comp('menu'), placeFor(doc, 'ask'));
		const added = next.nodes.find((n) => n.id === id);
		expect(id).toBe('menu');
		expect(added?.config).toMatchObject({
			options: ['1', '2'],
			timeout_seconds: 5,
			repeats: 2,
			max_invalid: 3,
			prompts: []
		});
		expect(next.nodes.length).toBe(doc.nodes.length + 1);
		expect(newNodeId(next, 'menu')).toBe('menu_2');
	});

	test('defaults give every list setting an empty list and every destination null', () => {
		expect(defaultsOf(comp('http_request'))).toMatchObject({
			method: 'GET',
			headers: [],
			extract: [],
			timeout_ms: 3000
		});
		expect(defaultsOf(comp('transfer'))).toMatchObject({
			target: 'destination',
			destination: null,
			number: ''
		});
		expect(defaultsOf(comp('webhook_event'))).toEqual({ event: '', variables: [] });
		expect(defaultsOf(comp('send_sms'))).toEqual({ to: '{{caller.number}}', text: '' });
	});

	test('connecting a port replaces its edge, and an empty target takes it away', () => {
		let next = connect(doc, 'ask', 'timeout', 'agent');
		expect(targetOf(next, 'ask', 'timeout')).toBe('agent');
		expect(next.edges.filter((e) => e.from === 'ask' && e.port === 'timeout').length).toBe(1);
		next = connect(next, 'ask', 'timeout', '');
		expect(targetOf(next, 'ask', 'timeout')).toBe('');
	});

	test('edges of a key that went are pruned', () => {
		let d: FlowDocument = { ...doc, nodes: [...doc.nodes, node('m', 'menu', { options: ['1', '2'] })] };
		d = connect(connect(d, 'm', '1', 'agent'), 'm', '2', 'goodbye');
		d = pruneEdges(updateNode(d, 'm', { config: { options: ['1'] } }), catalogue);
		expect(targetOf(d, 'm', '1')).toBe('agent');
		expect(d.edges.some((e) => e.from === 'm' && e.port === '2')).toBe(false);
	});
});

describe('findings', () => {
	test('are found for a setting and its parts', () => {
		const fs = [
			{ severity: 'error', code: 'x', node_id: 'ask', field: 'prompts.0.vars', params: {}, message: 'm1' },
			{ severity: 'warning', code: 'y', node_id: 'ask', field: 'prompts_extra', params: {}, message: 'm2' },
			{ severity: 'error', code: 'z', node_id: '', field: 'limits', params: {}, message: 'm3' }
		] as const;
		expect(findingsOfField([...fs], 'ask', 'prompts').map((f) => f.message)).toEqual(['m1']);
	});
});

describe('import and export', () => {
	test('an export reads back as the same document', () => {
		expect(parseImport(exportText(doc))).toEqual(doc);
	});

	test('anything else is refused', () => {
		expect(parseImport('not json')).toBeNull();
		expect(parseImport('[]')).toBeNull();
		expect(parseImport('{"format":"other","nodes":[],"edges":[]}')).toBeNull();
		for (const entry of ['null', '"start"', '7', '[]']) {
			expect(parseImport(`{"format":"neopbx.call_flow","nodes":[${entry}],"edges":[]}`)).toBeNull();
			expect(parseImport(`{"format":"neopbx.call_flow","nodes":[],"edges":[${entry}]}`)).toBeNull();
		}
	});

	test('a partial document gets the members it lacks', () => {
		const d = parseImport('{"format":"neopbx.call_flow","nodes":[],"edges":[]}');
		expect(d).toMatchObject({
			version: 1,
			time_zone: '',
			variables: [],
			fallback: null,
			limits: { max_steps: 0 }
		});
	});

	test('a step without a label, a place or settings gets empty ones', () => {
		const d = parseImport(
			'{"format":"neopbx.call_flow","nodes":[{"id":"start","type":"start"}],"edges":[],"limits":{"max_steps":9}}'
		);
		expect(d?.nodes).toEqual([node('start', 'start', {})]);
		expect(d?.limits).toEqual({ max_steps: 9, max_seconds: 0, max_requests: 0, max_mails: 0, max_calls: 0 });
	});

	test('the file name carries the number and a safe name', () => {
		expect(exportName('870', 'Order line / Bestell-Hotline')).toBe(
			'call-flow-870-order-line-bestell-hotline.json'
		);
		expect(exportName('871', '***')).toBe('call-flow-871.json');
	});
});

describe('what a step may reach', () => {
	test('is asked for only where the number is filled in during the call', () => {
		const to = (number: string) => ({ target: 'number', number });
		expect(asksReach('transfer', to('{{pin}}'))).toBe(true);
		expect(asksReach('transfer', to('201'))).toBe(false);
		expect(asksReach('transfer', { target: 'destination', number: '{{pin}}' })).toBe(false);
		expect(asksReach('make_call', { number: '{{ caller.number }}' })).toBe(false);
		expect(asksReach('make_call', { number: '0{{pin}}' })).toBe(true);
		expect(asksReach('send_sms', { number: '{{pin}}' })).toBe(false);
	});

	test('starts with internal numbers, stays as chosen, and goes with the number', () => {
		const typed = (before: Record<string, unknown>, number: string) =>
			withReach('transfer', before, { ...before, number });
		const step = defaultsOf(comp('transfer'));
		expect(step).not.toHaveProperty('reach');
		const fresh = typed({ ...step, target: 'number' }, '{{pin}}');
		expect(fresh.reach).toBe('internal');
		expect(typed({ ...fresh, reach: 'outside' }, '0{{pin}}').reach).toBe('outside');
		expect(typed(fresh, '201')).not.toHaveProperty('reach');
		// A step from before the setting has none until somebody chooses
		expect(typed({ target: 'number', number: '{{pin}}' }, '0{{pin}}')).not.toHaveProperty('reach');
	});
});
