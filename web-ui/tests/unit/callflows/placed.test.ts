// @vitest-environment node
/**
 * Steps placed by hand (placed.ts): old places are never taken for one,
 * what hangs under a step comes along, and every line still leads from its
 * step to where the document says.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import templatesJSON from '../../fixtures/callflows/templates.json';
import { CallFlowDetail, Catalogue, Template, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import { insertStep, moveStep } from '../../../src/lib/callflows/edits.ts';
import { shapeOf } from '../../../src/lib/callflows/lanes.ts';
import { layoutOf, STEP_H, STEP_W } from '../../../src/lib/callflows/layout.ts';
import { exportText, parseImport } from '../../../src/lib/callflows/model.ts';
import { arrange, comesAlong, offsetsOf, placeBy, tidy } from '../../../src/lib/callflows/placed.ts';
import { randomFlow } from './random-flow.ts';

const cat = v.parse(Catalogue, catalogueJSON);
const order = v.parse(CallFlowDetail, detailJSON).draft;
const templates = v.parse(v.array(Template), (templatesJSON as { data: { items: unknown[] } }).data.items);

function draw(doc: FlowDocument) {
	const shape = shapeOf(doc, cat);
	const own = layoutOf(shape, (l) => 40 + 10 * l.ports.join().length);
	return { shape, own, map: arrange(own, shape, offsetsOf(doc)) };
}
const at = (doc: FlowDocument) => new Map(draw(doc).map.steps.map((s) => [s.id, s]));

describe('old places', () => {
	const chain = (place: (i: number) => { x: number; y: number }): FlowDocument => ({
		...order,
		nodes: Array.from({ length: 300 }, (_, i) => ({ ...order.nodes[1]!, id: `n${i}`, ...place(i) })),
		edges: []
	});
	const flows: [string, FlowDocument][] = [
		['the seeded flow', order],
		...templates.map((x): [string, FlowDocument] => [x.id, x.document]),
		// frommenu.go puts the steps of a row 280 apart, the editor up to 1.2.1 each 160 below the last
		['a menu turned into a flow', chain((i) => ({ x: 40 + 280 * i, y: 40 }))],
		['a long flow of an older editor', chain((i) => ({ x: 40, y: 40 + 160 * i }))]
	];
	test.each(flows)('%s: nothing counts as placed by hand', (_, doc) => {
		expect(offsetsOf(doc).size).toBe(0);
		const { own, map } = draw(doc);
		expect(map).toBe(own);
		expect(tidy(doc)).toEqual(doc);
	});
});

test('a step placed by hand stands there again after an export and an import; tidy puts it back', () => {
	const doc = placeBy(order, 'goodbye', { x: -310, y: 95 });
	const back = parseImport(exportText(doc))!;
	const before = at(order).get('goodbye')!;
	expect(at(back).get('goodbye')).toMatchObject({ x: before.x - 310, y: before.y + 95 });
	expect(at(tidy(back))).toEqual(at(order));
});

test('what hangs under a step comes along and nothing else moves', () => {
	const own = at(order);
	const now = at(placeBy(order, 'shop', { x: 60, y: 40 }));
	const along = comesAlong(shapeOf(order, cat), 'shop');
	expect([...along].sort()).toEqual(['on_its_way', 'shipped', 'shop']);
	for (const [id, s] of own)
		expect(now.get(id), id).toEqual(along.has(id) ? { id, x: s.x + 60, y: s.y + 40 } : s);
});

test('a new step after one placed by hand, and a step moved onto a line, stand where the line has room', () => {
	const doc = placeBy(order, 'wait', { x: 200, y: 0 });
	const play = cat.components.find((c) => c.type === 'play')!;
	const added = insertStep(doc, cat, [{ from: 'wait', port: 'next' }], play);
	expect(offsetsOf(added.doc).has(added.id)).toBe(false);
	const moved = moveStep(doc, cat, 'wait', [{ from: 'ask', port: 'timeout' }]);
	expect(offsetsOf(moved).size).toBe(0);
});

test('in any flow, wherever steps are placed, every line leads from its step to the step it is for', () => {
	for (let seed = 1; seed <= 600; seed++) {
		let doc = randomFlow(seed);
		doc.nodes.forEach((n, i) => {
			const far = ((seed * 7919 + i * 104729) % 1600) - 800;
			if ((seed + i) % 3 === 0 && n.type !== 'start')
				doc = placeBy(doc, n.id, { x: far, y: ((far * 31) % 900) - 200 });
		});
		const { shape, map } = draw(doc);
		const steps = new Map(map.steps.map((s) => [s.id, s]));
		const wires = map.wires;
		expect(new Set(wires.map((w) => w.key)).size, `flow ${seed}: keys`).toBe(wires.length);
		for (const lane of [...shape.lanes.values()].flat()) {
			const own = wires.filter((w) => w.lanes.includes(lane));
			const from = steps.get(lane.from)!;
			const starts = own.some(
				(w) => w.points[0]![0] === from.x + STEP_W / 2 && w.points[0]![1] === from.y + STEP_H
			);
			expect(starts, `flow ${seed}: ${lane.key} starts at its step`).toBe(true);
			if (lane.kind !== 'child' && lane.kind !== 'join') continue;
			const to = steps.get(lane.to)!;
			const ends = own.some((w) => w.points.at(-1)![0] === to.x + STEP_W / 2 && w.points.at(-1)![1] === to.y);
			expect(ends, `flow ${seed}: ${lane.key} ends at ${lane.to}`).toBe(true);
			// The pieces of a line meet: each begins where another piece ends or at the step
			for (const w of own) {
				const [x, y] = w.points[0]!;
				const joined =
					(x === from.x + STEP_W / 2 && y === from.y + STEP_H) ||
					own.some((o) => o !== w && o.points.some((p) => p[0] === x && Math.abs(p[1] - y) < 1));
				expect(joined, `flow ${seed}: ${w.key} hangs in the air`).toBe(true);
			}
		}
		for (const w of wires)
			w.points.slice(1).forEach((b, i) => {
				const a = w.points[i]!;
				expect(a[0] === b[0] || a[1] === b[1], `flow ${seed}: ${w.key} runs askew`).toBe(true);
			});
	}
});
