// @vitest-environment node
/**
 * The map's layout over the seeded order line, the ready-made flows, many
 * random flows (loops, ways that meet, steps no call reaches) and a flow of
 * 300 steps: every step stands once, nothing overlaps, no line runs through
 * a step or lies on another step's line, and every way is drawn.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import templatesJSON from '../../fixtures/callflows/templates.json';
import { CallFlowDetail, Catalogue, Template, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import { optionalPorts, shapeOf } from '../../../src/lib/callflows/lanes.ts';
import { END_H, END_W, layoutOf, STEP_H, STEP_W, type MapLayout } from '../../../src/lib/callflows/layout.ts';
import { portsOf, targetOf } from '../../../src/lib/callflows/model.ts';
import { randomFlow } from './random-flow.ts';

const cat = v.parse(Catalogue, catalogueJSON);
const order = v.parse(CallFlowDetail, detailJSON).draft;
const templates = v.parse(v.array(Template), (templatesJSON as { data: { items: unknown[] } }).data.items);

const draw = (doc: FlowDocument) => layoutOf(shapeOf(doc, cat), (l) => 40 + 10 * l.ports.join().length);

interface Box {
	name: string;
	x: number;
	y: number;
	w: number;
	h: number;
}
const boxes = (m: MapLayout): Box[] => [
	...m.steps.map((s) => ({ name: s.id, x: s.x, y: s.y, w: STEP_W, h: STEP_H })),
	...m.ends.map((e) => ({ name: e.key, x: e.x, y: e.y, w: END_W, h: END_H }))
];

interface Piece {
	to: string;
	from: string;
	a: [number, number];
	b: [number, number];
}
const pieces = (m: MapLayout): Piece[] =>
	m.wires.flatMap((w) =>
		w.points.slice(1).map((b, i) => ({
			to: w.lanes[0]!.to,
			from: w.lanes[0]!.from,
			a: w.points[i]!,
			b
		}))
	);

/** What is wrong with a map, in words; [] when nothing is */
function faults(doc: FlowDocument): string[] {
	const m = draw(doc);
	const out: string[] = [];
	const bs = boxes(m).sort((p, q) => p.x - q.x);
	bs.forEach((p, i) => {
		for (const q of bs.slice(i + 1)) {
			if (q.x >= p.x + p.w) break;
			if (p.y < q.y + q.h && q.y < p.y + p.h) out.push(`${p.name} overlaps ${q.name}`);
		}
	});
	const ps = pieces(m);
	for (const p of ps) {
		const [x1, x2] = [Math.min(p.a[0], p.b[0]), Math.max(p.a[0], p.b[0])];
		const [y1, y2] = [Math.min(p.a[1], p.b[1]), Math.max(p.a[1], p.b[1])];
		for (const b of bs)
			if (x1 < b.x + b.w && x2 > b.x && y1 < b.y + b.h && y2 > b.y)
				out.push(`the line ${p.from} to ${p.to} runs through ${b.name}`);
	}
	// Lines to different steps may cross, never lie on each other; the fan of one step is one line
	const flat = (dir: 0 | 1) => {
		const by = new Map<number, Piece[]>();
		for (const p of ps)
			if (p.a[dir] === p.b[dir] && p.a[1 - dir] !== p.b[1 - dir])
				by.set(p.a[dir], [...(by.get(p.a[dir]) ?? []), p]);
		const other = (1 - dir) as 0 | 1;
		for (const list of by.values())
			for (const [i, p] of list.entries())
				for (const q of list.slice(i + 1)) {
					if (p.to === q.to || p.from === q.from) continue;
					const lo = Math.max(Math.min(p.a[other], p.b[other]), Math.min(q.a[other], q.b[other]));
					const hi = Math.min(Math.max(p.a[other], p.b[other]), Math.max(q.a[other], q.b[other]));
					if (hi - lo > 1) out.push(`the lines to ${p.to} and ${q.to} lie on each other`);
				}
	};
	flat(0);
	flat(1);
	for (const list of [m.wires, m.spots, m.ends])
		if (new Set(list.map((x) => x.key)).size !== list.length) out.push('two parts have one key');
	const stood = m.steps.map((s) => s.id).sort();
	const want = doc.nodes.map((n) => n.id).sort();
	if (stood.join() !== want.join()) out.push(`stands: ${stood.join()}`);
	// Every way that leads somewhere is on a line and in a +
	const ways = new Set(
		m.spots.filter((s) => s.key.startsWith('add:')).flatMap((s) => s.ways.map((w) => `${w.from}:${w.port}`))
	);
	const open = new Set(
		m.ends.filter((e) => e.kind === 'open').flatMap((e) => e.lane.ports.map((p) => `${e.lane.from}:${p}`))
	);
	for (const n of doc.nodes)
		for (const p of portsOf(n, cat)) {
			const to = doc.nodes.some((x) => x.id === targetOf(doc, n.id, p));
			const k = `${n.id}:${p}`;
			if (to ? !ways.has(k) : !optionalPorts(n, cat).has(p) && !open.has(k))
				out.push(`the way ${k} is not drawn`);
		}
	for (const b of bs)
		if (b.x < 0 || b.y < 0 || b.x + b.w > m.width || b.y + b.h > m.height)
			out.push(`${b.name} is off the map`);
	return out;
}

describe('the map', () => {
	test('draws the order line: the ways side by side, the shared step below them', () => {
		expect(faults(order)).toEqual([]);
		const at = new Map(draw(order).steps.map((s) => [s.id, s]));
		expect(at.get('start')!.x).toBe(at.get('ask')!.x);
		expect(at.get('wait')!.x).toBeLessThan(at.get('goodbye')!.x);
		// Four ways lead to the agent: it stands once, below all of them
		for (const id of ['shipped', 'shop', 'on_its_way', 'goodbye'])
			expect(at.get('agent')!.y).toBeGreaterThan(at.get(id)!.y);
	});

	test('draws every ready-made flow without a fault', () => {
		for (const x of templates) expect(faults(x.document), x.id).toEqual([]);
	});

	test('draws any flow without a fault', () => {
		for (let seed = 1; seed <= 1500; seed++) expect(faults(randomFlow(seed)), `flow ${seed}`).toEqual([]);
	});

	test('draws 300 steps without a fault', () => {
		for (const seed of [1, 2, 3]) expect(faults(randomFlow(seed, 300))).toEqual([]);
	});

	test('a way back to an earlier step ends in a mark that names it, not in a line across the map', () => {
		const back = {
			...order,
			edges: order.edges.map((e) => (e.port === 'timeout' ? { ...e, to: 'ask' } : e))
		};
		const m = draw(back);
		expect(m.ends.find((e) => e.lane.ports.includes('timeout'))).toMatchObject({
			kind: 'back',
			lane: { to: 'ask' }
		});
		expect(faults(back)).toEqual([]);
	});

	test('steps no call reaches stand beside the flow', () => {
		const lost = { ...order, edges: order.edges.filter((e) => e.port !== 'timeout') };
		const m = draw(lost);
		const bye = m.steps.find((s) => s.id === 'goodbye')!;
		expect(m.unreached!.x).toBeLessThanOrEqual(bye.x);
		for (const s of m.steps) if (s.id !== 'goodbye') expect(s.x + STEP_W).toBeLessThan(m.unreached!.x);
	});
});
