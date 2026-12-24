// @vitest-environment node
/**
 * The flow as a list: the order line and the ready-made flows read from top
 * to bottom, folding, and over many random flows that every step is written
 * once and every line leads where the document says.
 */
import * as v from 'valibot';
import { expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import templatesJSON from '../../fixtures/callflows/templates.json';
import { CallFlowDetail, Catalogue, Template, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import { shapeOf } from '../../../src/lib/callflows/lanes.ts';
import { branchesAbove, listRows, visibleRows, type Row } from '../../../src/lib/callflows/list.ts';
import { targetOf } from '../../../src/lib/callflows/model.ts';
import { randomFlow } from './random-flow.ts';

const cat = v.parse(Catalogue, catalogueJSON);
const order = v.parse(CallFlowDetail, detailJSON).draft;
const templates = v.parse(v.array(Template), (templatesJSON as { data: { items: unknown[] } }).data.items);
const rowsOf = (doc: FlowDocument) => listRows(shapeOf(doc, cat));

/** A row as text: indentation, then what it is */
function show(r: Row): string {
	const pad = '  '.repeat(r.depth);
	switch (r.kind) {
		case 'step':
			return `${pad}${r.node.id}${r.meets ? ' (meets)' : ''}`;
		case 'branch':
			return `${pad}[${r.lane.ports.join('+')}]`;
		case 'jump':
			return `${pad}-> ${r.lane.to}`;
		case 'open':
			return `${pad}(open ${r.lane.ports.join('+')})`;
		case 'unreached':
			return `${pad}unreached`;
	}
}

test('the order line reads from top to bottom; the step where ways meet comes after the branches', () => {
	expect(rowsOf(order).map(show)).toEqual([
		'start',
		'ask',
		'  [valid]',
		'    wait',
		'    shop',
		'      [ok]',
		'        shipped',
		'          [shipped]',
		'            on_its_way',
		'          [else]',
		'            -> agent',
		'      [error]',
		'        -> agent',
		'  [invalid]',
		'    -> agent',
		'  [timeout]',
		'    goodbye',
		'agent (meets)'
	]);
});

test('a way that leads nowhere is an open row, and steps no call reaches come last', () => {
	const rows = rowsOf({ ...order, edges: order.edges.filter((e) => e.port !== 'timeout') }).map(show);
	expect(rows[rows.indexOf('  [timeout]') + 1]).toBe('    (open timeout)');
	expect(rows.slice(-2)).toEqual(['unreached', '  goodbye']);
});

test('folding a branch hides what is under it and nothing else', () => {
	const rows = rowsOf(order);
	expect(visibleRows(rows, new Set(['branch:ask:valid'])).map(show)).toEqual([
		'start',
		'ask',
		'  [valid]',
		'  [invalid]',
		'    -> agent',
		'  [timeout]',
		'    goodbye',
		'agent (meets)'
	]);
	expect(branchesAbove(rows, 'step:on_its_way')).toEqual([
		'branch:ask:valid',
		'branch:shop:ok',
		'branch:shipped:shipped'
	]);
	expect(branchesAbove(rows, 'step:agent')).toEqual([]);
});

test('every step is written once and every line leads where the document says, in any flow', () => {
	const flows = [order, ...templates.map((x) => x.document)];
	for (let seed = 1; seed <= 1500; seed++) flows.push(randomFlow(seed));
	for (const [i, doc] of flows.entries()) {
		const shape = shapeOf(doc, cat);
		const rows = listRows(shape);
		const steps = rows.flatMap((r) => (r.kind === 'step' ? [r.node.id] : []));
		expect([...steps].sort(), `flow ${i}`).toEqual(doc.nodes.map((n) => n.id).sort());
		expect(new Set(rows.map((r) => r.key)).size, `flow ${i}: keys`).toBe(rows.length);
		for (const lane of [...shape.lanes.values()].flat()) {
			for (const p of lane.ports) expect(targetOf(doc, lane.from, p)).toBe(lane.to);
			if (lane.kind === 'child') continue;
			const kind = lane.kind === 'open' ? 'open' : 'jump';
			expect(
				rows.filter((r) => r.key === `${kind}:${lane.key}`),
				`flow ${i}: ${lane.key}`
			).toHaveLength(1);
		}
	}
});
