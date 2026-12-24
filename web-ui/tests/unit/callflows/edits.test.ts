// @vitest-environment node
/**
 * What a person does to a flow: adding, moving, removing, copying and
 * pasting steps and sending lines elsewhere, on the seeded order line, the
 * ready-made flows and many random flows, with the check that nothing else
 * in the document changes and no step is lost.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import templatesJSON from '../../fixtures/callflows/templates.json';
import { CallFlowDetail, Catalogue, Template, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import {
	along,
	canMove,
	changes,
	copySteps,
	ensureVariable,
	goesOn,
	insertStep,
	leftOpen,
	moveStep,
	onlyFrom,
	parseFragment,
	pasteSteps,
	reachable,
	removeStep,
	send
} from '../../../src/lib/callflows/edits.ts';
import { shapeOf, waysOf, type Way } from '../../../src/lib/callflows/lanes.ts';
import { targetOf } from '../../../src/lib/callflows/model.ts';
import { randomFlow } from './random-flow.ts';

const cat = v.parse(Catalogue, catalogueJSON);
const order = v.parse(CallFlowDetail, detailJSON).draft;
const templates = v.parse(v.array(Template), (templatesJSON as { data: { items: unknown[] } }).data.items);
const comp = (type: string) => cat.components.find((c) => c.type === type)!;
const at = (from: string, ...ports: string[]): Way[] => ports.map((port) => ({ from, port }));

/** The document without some steps and their ways */
const rest = (doc: FlowDocument, ids: string[]) => ({
	...doc,
	nodes: doc.nodes.filter((n) => !ids.includes(n.id)),
	edges: doc.edges.filter((e) => !ids.includes(e.from) && !ids.includes(e.to))
});

/** A document with its lists in one order and no places, to compare two */
const normal = (d: FlowDocument) => ({
	...d,
	nodes: d.nodes.map((n) => ({ ...n, x: 0, y: 0 })).sort((a, b) => a.id.localeCompare(b.id)),
	edges: [...d.edges].sort((a, b) => `${a.from}|${a.port}`.localeCompare(`${b.from}|${b.port}`)),
	variables: [...d.variables].sort((a, b) => a.name.localeCompare(b.name))
});

describe('adding', () => {
	test('a step on a line keeps what came after it as its way on', () => {
		const { doc, id } = insertStep(order, cat, at('start', 'next'), comp('play'));
		expect(targetOf(doc, 'start', 'next')).toBe(id);
		expect(targetOf(doc, id, 'next')).toBe('ask');
		const others = (d: FlowDocument) => ({ ...rest(d, [id]), edges: rest(d, [id, 'start']).edges });
		expect(others(doc)).toEqual(others(order));
	});

	test('a step whose ways part sends each on to what came after', () => {
		const { doc, id } = insertStep(order, cat, at('start', 'next'), comp('office_hours'));
		for (const port of ['open', 'closed', 'break', 'holiday']) expect(targetOf(doc, id, port)).toBe('ask');
	});

	test('a step on a line of several ways takes all of them', () => {
		const { doc: open, id: hours } = insertStep(order, cat, at('start', 'next'), comp('office_hours'));
		const { doc, id } = insertStep(open, cat, at(hours, 'closed', 'break', 'holiday'), comp('disconnect'));
		for (const port of ['closed', 'break', 'holiday']) expect(targetOf(doc, hours, port)).toBe(id);
		expect(targetOf(doc, hours, 'open')).toBe('ask');
	});

	test('a transfer does not go on to what came after it once the call is over', () => {
		const transfer = { ...comp('transfer'), ports: [{ name: 'after_call', optional: true }] };
		const withAfter = {
			...cat,
			components: cat.components.map((c) => (c.type === 'transfer' ? transfer : c))
		};
		const { doc, id } = insertStep(order, withAfter, at('start', 'next'), transfer);
		expect(targetOf(doc, id, 'after_call')).toBe('');
	});
});

describe('removing', () => {
	test('a step in the middle joins what is left', () => {
		const doc = removeStep(order, 'wait');
		expect(targetOf(doc, 'ask', 'valid')).toBe('shop');
		expect(rest(doc, ['wait', 'ask'])).toEqual(rest(order, ['wait', 'ask']));
	});

	test('a step whose ways part takes what follows only from it, and the way goes on where they all led', () => {
		expect([...onlyFrom(order, 'shop')].sort()).toEqual(['on_its_way', 'shipped', 'shop']);
		const doc = removeStep(order, 'shop');
		expect(doc.nodes.map((n) => n.id)).toEqual(['start', 'ask', 'wait', 'agent', 'goodbye']);
		expect(targetOf(doc, 'wait', 'next')).toBe('agent');
		expect(targetOf(doc, 'ask', 'invalid')).toBe('agent');
	});

	test('a step several ways lead to names the ways it leaves open', () => {
		expect(
			leftOpen(order, 'agent')
				.map((w) => `${w.from}.${w.port}`)
				.sort()
		).toEqual(['ask.invalid', 'shipped.else', 'shop.error']);
		expect(leftOpen(order, 'wait')).toEqual([]);
	});

	test('the start stays', () => expect(removeStep(order, 'start')).toBe(order));

	test('in any flow: what stays keeps its settings and its ways, and leftOpen names every way that opens', () => {
		for (let seed = 1; seed <= 1500; seed++) {
			const doc = randomFlow(seed);
			for (const n of doc.nodes.slice(1)) {
				const { steps, next } = along(doc, n.id);
				const open = new Set(leftOpen(doc, n.id).map((w) => `${w.from}.${w.port}`));
				const after = removeStep(doc, n.id);
				expect(after.nodes).toEqual(doc.nodes.filter((x) => !steps.has(x.id)));
				for (const e of doc.edges.filter((x) => !steps.has(x.from))) {
					const now = targetOf(after, e.from, e.port);
					const want = !steps.has(e.to) ? e.to : open.has(`${e.from}.${e.port}`) ? '' : next;
					expect(now, `flow ${seed}: ${e.from}.${e.port} without ${n.id}`).toBe(want);
				}
			}
		}
	});
});

describe('moving', () => {
	test('a step with one way on goes alone; both places join', () => {
		const doc = moveStep(order, cat, 'wait', at('start', 'next'));
		expect(targetOf(doc, 'start', 'next')).toBe('wait');
		expect(targetOf(doc, 'wait', 'next')).toBe('ask');
		expect(targetOf(doc, 'ask', 'valid')).toBe('shop');
		expect(doc.nodes).toEqual(order.nodes);
	});

	test('a step whose ways part goes with what follows only from it', () => {
		const doc = moveStep(order, cat, 'shop', at('ask', 'timeout'));
		expect(targetOf(doc, 'ask', 'timeout')).toBe('shop');
		expect(targetOf(doc, 'shop', 'ok')).toBe('shipped');
		// Its ways to the agent go on to what stood at the new place
		expect(targetOf(doc, 'shop', 'error')).toBe('goodbye');
		expect(targetOf(doc, 'shipped', 'else')).toBe('goodbye');
		expect(targetOf(doc, 'wait', 'next')).toBe('agent');
	});

	test('not onto its own ways, nor where it stands, nor the start', () => {
		expect(canMove(order, 'shop', at('shipped', 'else'))).toBe(false);
		expect(canMove(order, 'shop', at('wait', 'next'))).toBe(false);
		expect(canMove(order, 'start', at('wait', 'next'))).toBe(false);
		expect(canMove(order, 'goodbye', at('wait', 'next'))).toBe(true);
	});

	test('in any flow: no step is lost, no setting changes, and the step stands where it was put', () => {
		for (let seed = 1; seed <= 600; seed++) {
			const doc = randomFlow(seed);
			const lines = [...shapeOf(doc, cat).lanes.values()].flat().map(waysOf);
			for (const n of doc.nodes.slice(1))
				for (const line of lines) {
					if (!canMove(doc, n.id, line)) continue;
					const after = moveStep(doc, cat, n.id, line);
					expect(after.nodes).toBe(doc.nodes);
					for (const w of line) expect(targetOf(after, w.from, w.port), `flow ${seed}: ${n.id}`).toBe(n.id);
					expect(new Set(after.edges.map((e) => `${e.from}|${e.port}`)).size).toBe(after.edges.length);
				}
		}
	});

	test('a line sent to another step leads there with all its ways', () => {
		const doc = send(order, at('ask', 'invalid', 'timeout'), 'shop');
		expect(targetOf(doc, 'ask', 'invalid')).toBe('shop');
		expect(targetOf(doc, 'ask', 'timeout')).toBe('shop');
		expect(reachable(doc).has('goodbye')).toBe(false);
	});
});

describe('copying and pasting', () => {
	test('steps go into another flow with free ids, their variables and the way on', () => {
		const frag = copySteps(order, 'ask')!;
		expect(frag.variables.map((x) => x.name).sort()).toEqual(['order', 'state', 'status']);
		expect(parseFragment(JSON.stringify(frag))).toEqual(frag);
		const menu = templates.find((x) => x.id === 'menu')!.document;
		const { doc, id } = pasteSteps(menu, cat, at('menu', '1'), frag);
		expect(id).toBe('ask');
		expect(targetOf(doc, 'menu', '1')).toBe('ask');
		// The menu has a goodbye of its own
		expect(targetOf(doc, 'ask', 'timeout')).toBe('goodbye_2');
		expect(doc.variables.map((x) => x.name)).toEqual(['order', 'status', 'state']);
	});

	test('a copied step alone goes on to what came after its new place', () => {
		const { doc, id } = pasteSteps(order, cat, at('start', 'next'), copySteps(order, 'wait')!);
		expect(id).toBe('wait_2');
		expect(targetOf(doc, 'start', 'next')).toBe('wait_2');
		expect(targetOf(doc, 'wait_2', 'next')).toBe('ask');
	});

	test('a cut pasted where it was gives the flow back', () => {
		for (const id of ['wait', 'shop']) {
			const line = order.edges.filter((e) => e.to === id).map((e) => ({ from: e.from, port: e.port }));
			const frag = copySteps(order, id, '1')!;
			expect(normal(pasteSteps(removeStep(order, id), cat, line, frag, '1').doc)).toEqual(normal(order));
		}
	});

	test('a cut step several ways led to takes all of them back in its own flow', () => {
		const frag = copySteps(order, 'agent', '1')!;
		const cut = removeStep(order, 'agent');
		const line = at('ask', 'invalid');
		expect(normal(pasteSteps(cut, cat, line, frag, '1').doc)).toEqual(normal(order));
		expect(targetOf(pasteSteps(cut, cat, line, frag, '2').doc, 'shop', 'error')).toBe('');
	});

	test('whether a call goes on after copied steps', () => {
		expect(goesOn(cat, copySteps(order, 'wait')!)).toBe(true);
		expect(goesOn(cat, copySteps(order, 'shop')!)).toBe(true);
		expect(goesOn(cat, copySteps(order, 'goodbye')!)).toBe(false);
		expect(goesOn(cat, copySteps(order, 'ask')!)).toBe(false);
	});

	test('steps that lead on to several others keep those ways in their own flow only', () => {
		const two = send(order, at('shipped', 'else'), 'goodbye');
		const frag = copySteps(two, 'shop', '1')!;
		const line = at('start', 'next');
		const own = pasteSteps(two, cat, line, frag, '1').doc;
		expect(targetOf(own, 'shop_2', 'error')).toBe('agent');
		expect(targetOf(own, 'shipped_2', 'else')).toBe('goodbye');
		const other = pasteSteps(two, cat, line, frag, '2').doc;
		expect(targetOf(other, 'shop_2', 'error')).toBe('ask');
		expect(targetOf(other, 'shipped_2', 'else')).toBe('');
	});

	test('spoken text brings a variable along only in a {{template}} (#1058)', () => {
		const say = (text: string): FlowDocument => ({
			...order,
			nodes: order.nodes.map((n) => (n.id === 'goodbye' ? { ...n, config: { prompts: [{ text }] } } : n))
		});
		expect(copySteps(say('Your order is on its way'), 'goodbye')!.variables.map((x) => x.name)).toEqual([]);
		expect(copySteps(say('Order {{order}} is on its way'), 'goodbye')!.variables.map((x) => x.name)).toEqual([
			'order'
		]);
	});

	test('fragments that are no steps are refused', () => {
		expect(parseFragment('nope')).toBeNull();
		expect(parseFragment(JSON.stringify({ format: 'neopbx.call_flow', version: 1 }))).toBeNull();
		const frag = copySteps(order, 'ask')!;
		expect(parseFragment(JSON.stringify({ ...frag, root: 'missing' }))).toBeNull();
		expect(
			parseFragment(JSON.stringify({ ...frag, nodes: [...frag.nodes, { ...frag.nodes[0], type: 'start' }] }))
		).toBeNull();
	});

	test('a variable is added once and only with a valid name', () => {
		const doc = ensureVariable(order, 'message');
		expect(doc.variables.at(-1)).toEqual({ name: 'message', type: 'string', default: '' });
		expect(ensureVariable(doc, 'message')).toBe(doc);
		expect(ensureVariable(doc, 'Bad name')).toBe(doc);
	});
});

describe('changes', () => {
	test('names steps added, removed, changed and led elsewhere, not moved on the map', () => {
		let doc = insertStep(order, cat, at('start', 'next'), comp('play')).doc;
		doc = removeStep(doc, 'wait');
		doc = {
			...doc,
			nodes: doc.nodes.map((n) =>
				n.id === 'agent'
					? { ...n, config: { ...n.config, number: '201' } }
					: n.id === 'goodbye'
						? { ...n, x: n.x + 80 }
						: n
			)
		};
		const list = changes(order, doc).map((c) => `${c.kind} ${c.node?.id ?? ''}`);
		expect(list.sort()).toEqual(
			['added play', 'changed agent', 'moved ask', 'moved start', 'removed wait'].sort()
		);
		expect(changes(order, order)).toEqual([]);
	});
});
