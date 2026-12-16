/**
 * The flow as a story: rows drawn from the seeded order line and the
 * ready-made flows as a server records them, folding, and every edit the
 * story makes (adding, going on at, removing, copying and pasting) with
 * the check that it changes nothing else in the document.
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import catalogueJSON from '../../fixtures/callflows/components.json';
import detailJSON from '../../fixtures/callflows/detail.json';
import templatesJSON from '../../fixtures/callflows/templates.json';
import { CallFlowDetail, Catalogue, Template, type FlowDocument } from '../../../src/lib/api/callflows.ts';
import { targetOf } from '../../../src/lib/callflows/model.ts';
import {
	branchesAbove,
	changes,
	copySteps,
	ensureVariable,
	insertStep,
	jumpTo,
	onlyFrom,
	parseFragment,
	pasteSteps,
	removeStep,
	storyRows,
	visibleRows,
	wayInto,
	waysLeftOpen,
	type Row
} from '../../../src/lib/callflows/story.ts';

const cat = v.parse(Catalogue, catalogueJSON);
const order = v.parse(CallFlowDetail, detailJSON).draft;
const templates = v.parse(v.array(Template), (templatesJSON as { data: { items: unknown[] } }).data.items);
const comp = (type: string) => cat.components.find((c) => c.type === type)!;

/** A row as text: indentation, then what it is */
function show(r: Row): string {
	const pad = '  '.repeat(r.depth);
	switch (r.kind) {
		case 'step':
			return `${pad}${r.node.id}`;
		case 'branch':
			return `${pad}[${r.ports.join('+')}]`;
		case 'jump':
			return `${pad}-> ${r.to}`;
		case 'open':
			return `${pad}(open ${r.via.port})`;
		case 'unreached':
			return `${pad}unreached`;
	}
}

const story = (doc: FlowDocument) => storyRows(doc, cat).map(show);

describe('storyRows', () => {
	test('reads the order line top to bottom, shared steps once at their shallowest way', () => {
		expect(story(order)).toEqual([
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
			'    agent',
			'  [timeout]',
			'    goodbye'
		]);
	});

	test('ways that all lead to one step read as one way on', () => {
		const night = templates.find((x) => x.id === 'after_hours')!.document;
		const rows = story(night);
		// The mail goes on to the thanks whether it was sent or not
		expect(rows).toContain('        mail');
		const at = rows.indexOf('        mail');
		expect(rows[at + 1]).toBe('        -> thanks');
	});

	test('a way that leads nowhere is an open row, and steps no call reaches come last', () => {
		const doc = { ...order, edges: order.edges.filter((e) => !(e.from === 'ask' && e.port === 'timeout')) };
		const rows = story(doc);
		expect(rows).toContain('  [timeout]');
		expect(rows[rows.indexOf('  [timeout]') + 1]).toBe('    (open timeout)');
		expect(rows.slice(-2)).toEqual(['unreached', '  goodbye']);
	});

	test('every ready-made flow and the order line place every node exactly once', () => {
		for (const doc of [order, ...templates.map((x) => x.document)]) {
			const steps = storyRows(doc, cat).filter((r) => r.kind === 'step');
			expect(steps.map((r) => (r.kind === 'step' ? r.node.id : '')).sort()).toEqual(
				doc.nodes.map((n) => n.id).sort()
			);
		}
	});

	test('folding a branch hides what is under it and nothing else', () => {
		const rows = storyRows(order, cat);
		const valid = rows.find((r) => r.kind === 'branch' && r.port === 'valid')!;
		const shown = visibleRows(rows, new Set([valid.key])).map(show);
		expect(shown).toEqual([
			'start',
			'ask',
			'  [valid]',
			'  [invalid]',
			'    agent',
			'  [timeout]',
			'    goodbye'
		]);
		expect(branchesAbove(rows, 'step:on_its_way')).toEqual([
			'branch:ask:valid',
			'branch:shop:ok',
			'branch:shipped:shipped'
		]);
	});
});

/** The document without the changes an edit is allowed to make */
function rest(doc: FlowDocument, ids: string[]) {
	return {
		...doc,
		nodes: doc.nodes.filter((n) => !ids.includes(n.id)),
		edges: doc.edges.filter((e) => !ids.includes(e.from) && !ids.includes(e.to))
	};
}

describe('edits', () => {
	test('a step added between two keeps what came after it as its way on', () => {
		const { doc, id } = insertStep(order, cat, { from: 'start', port: 'next' }, comp('play'));
		expect(targetOf(doc, 'start', 'next')).toBe(id);
		expect(targetOf(doc, id, 'next')).toBe('ask');
		expect(story(doc).slice(0, 3)).toEqual(['start', id, 'ask']);
		const others = (d: FlowDocument) => ({ ...rest(d, [id]), edges: rest(d, [id, 'start']).edges });
		expect(others(doc)).toEqual(others(order));
	});

	test('a step with several ways added between two sends each way on to what came after', () => {
		const { doc, id } = insertStep(order, cat, { from: 'start', port: 'next' }, comp('office_hours'));
		for (const port of ['open', 'closed', 'break', 'holiday']) expect(targetOf(doc, id, port)).toBe('ask');
		// All ways lead to one step, so the story reads on at the same depth
		expect(story(doc).slice(0, 3)).toEqual(['start', id, 'ask']);
	});

	test('a step added where a way led nowhere takes that way', () => {
		const open = { ...order, edges: order.edges.filter((e) => !(e.from === 'ask' && e.port === 'timeout')) };
		const { doc, id } = insertStep(open, cat, { from: 'ask', port: 'timeout' }, comp('disconnect'));
		expect(targetOf(doc, 'ask', 'timeout')).toBe(id);
		expect(doc.edges.filter((e) => e.from === id)).toEqual([]);
	});

	test('a way sent on to another step becomes a jump in the story', () => {
		const doc = jumpTo(order, { from: 'ask', port: 'timeout' }, 'agent');
		expect(story(doc)).toContain('  [invalid+timeout]');
		expect(story(doc)).toContain('unreached');
	});

	test('removing a step with one way on splices it out', () => {
		const doc = removeStep(order, cat, 'wait');
		expect(targetOf(doc, 'ask', 'valid')).toBe('shop');
		expect(doc.nodes.some((n) => n.id === 'wait')).toBe(false);
		expect(rest(doc, ['wait', 'ask'])).toEqual(rest(order, ['wait', 'ask']));
	});

	test('removing a step with branches and what follows only from it keeps shared steps', () => {
		expect([...onlyFrom(order, 'shop')].sort()).toEqual(['on_its_way', 'shipped', 'shop']);
		const doc = removeStep(order, cat, 'shop', true);
		expect(doc.nodes.map((n) => n.id)).toEqual(['start', 'ask', 'wait', 'agent', 'goodbye']);
		expect(targetOf(doc, 'wait', 'next')).toBe('');
		expect(targetOf(doc, 'ask', 'invalid')).toBe('agent');
	});

	test('the start cannot be removed', () => {
		expect(removeStep(order, cat, 'start')).toBe(order);
	});

	test('copied steps paste into another flow with free ids, their variables and the way on', () => {
		const frag = copySteps(order, cat, 'ask')!;
		expect(frag.nodes.map((n) => n.id).sort()).toEqual(
			['agent', 'ask', 'goodbye', 'on_its_way', 'shipped', 'shop', 'wait'].sort()
		);
		expect(frag.variables.map((x) => x.name).sort()).toEqual(['order', 'state', 'status']);
		const back = parseFragment(JSON.stringify(frag));
		expect(back).toEqual(frag);

		const menu = templates.find((x) => x.id === 'menu')!.document;
		const { doc, id } = pasteSteps(menu, cat, { from: 'menu', port: '1' }, back!);
		expect(id).toBe('ask');
		expect(targetOf(doc, 'menu', '1')).toBe('ask');
		// The menu already had a goodbye: the pasted one is goodbye_2
		expect(doc.nodes.filter((n) => n.id.startsWith('goodbye')).map((n) => n.id)).toEqual([
			'goodbye',
			'goodbye_2'
		]);
		expect(targetOf(doc, 'ask', 'timeout')).toBe('goodbye_2');
		expect(doc.variables.map((x) => x.name)).toEqual(['order', 'status', 'state']);
		// Pasted over the sales transfer, which no step of the fragment leads on to
		expect(story(doc)).toContain('unreached');
	});

	test('a pasted chain with one open way on keeps what came after the place', () => {
		const one = {
			...copySteps(order, cat, 'wait')!,
			nodes: [order.nodes.find((n) => n.id === 'wait')!],
			edges: []
		};
		const { doc, id } = pasteSteps(order, cat, { from: 'start', port: 'next' }, one);
		expect(id).toBe('wait_2');
		expect(targetOf(doc, 'start', 'next')).toBe('wait_2');
		expect(targetOf(doc, 'wait_2', 'next')).toBe('ask');
	});

	test('a pasted step with several open ways keeps what came after on its first (#1058)', () => {
		const one = {
			...copySteps(order, cat, 'shop')!,
			nodes: [order.nodes.find((n) => n.id === 'shop')!],
			edges: []
		};
		const before = targetOf(order, 'start', 'next');
		const { doc, id } = pasteSteps(order, cat, { from: 'start', port: 'next' }, one);
		expect(targetOf(doc, 'start', 'next')).toBe(id);
		expect(doc.edges.filter((e) => e.from === id && e.to === before)).toHaveLength(1);
	});

	test('spoken text brings a variable along only in a {{template}} (#1058)', () => {
		const say = (text: string): FlowDocument => ({
			...order,
			nodes: order.nodes.map((n) => (n.id === 'goodbye' ? { ...n, config: { prompts: [{ text }] } } : n))
		});
		expect(copySteps(say('Your order is on its way'), cat, 'goodbye')!.variables.map((x) => x.name)).toEqual(
			[]
		);
		expect(
			copySteps(say('Order {{order}} is on its way'), cat, 'goodbye')!.variables.map((x) => x.name)
		).toEqual(['order']);
	});

	test('the order line: a cut pasted back is the same flow, a move keeps its ways, a delete names what it leaves open', () => {
		const normal = (d: FlowDocument) => ({
			...d,
			nodes: [...d.nodes].sort((a, b) => a.id.localeCompare(b.id)),
			edges: [...d.edges].sort((a, b) => `${a.from}${a.port}`.localeCompare(`${b.from}${b.port}`)),
			variables: [...d.variables].sort((a, b) => a.name.localeCompare(b.name))
		});
		const via = wayInto(storyRows(order, cat), 'shop');
		expect(via).toEqual({ from: 'wait', port: 'next' });
		const frag = copySteps(order, cat, 'shop', via, '1')!;
		expect(frag.nodes.map((n) => n.id).sort()).toEqual(['on_its_way', 'shipped', 'shop']);
		// The order number is named only in the request's address, the state in the condition
		expect(frag.variables.map((v) => v.name).sort()).toEqual(['order', 'state', 'status']);
		const cut = removeStep(order, cat, 'shop', true);
		expect(targetOf(cut, 'wait', 'next')).toBe('');
		expect(normal(pasteSteps(cut, cat, via!, frag, '1').doc)).toEqual(normal(order));
		// Moved to where no key comes: its ways to the agent stay
		const moved = pasteSteps(cut, cat, { from: 'ask', port: 'timeout' }, frag, '1').doc;
		expect(targetOf(moved, 'ask', 'timeout')).toBe('shop');
		expect(targetOf(moved, 'shop', 'error')).toBe('agent');
		expect(targetOf(moved, 'shipped', 'else')).toBe('agent');
		// Into another flow the ways to its own steps do not come along; what
		// came after the place follows the request's first open way (#1058)
		const other = pasteSteps(cut, cat, { from: 'ask', port: 'timeout' }, frag, '2').doc;
		expect(targetOf(other, 'shop', 'error')).toBe('goodbye');
		expect(targetOf(other, 'shipped', 'else')).toBe('');
		// Deleting the agent leaves open the ways of the request and the condition, not only the row's
		const agentVia = wayInto(storyRows(order, cat), 'agent');
		expect(waysLeftOpen(order, cat, 'agent', false, agentVia)).toEqual([
			{ from: 'shop', port: 'error' },
			{ from: 'shipped', port: 'else' }
		]);
	});

	test('fragments that are no steps are refused', () => {
		expect(parseFragment('nope')).toBeNull();
		expect(parseFragment(JSON.stringify({ format: 'neopbx.call_flow', version: 1 }))).toBeNull();
		const frag = copySteps(order, cat, 'ask')!;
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

describe('a way that may lead nowhere', () => {
	// The transfer's after the call, as the server's catalogue has it now
	const withAfter = {
		...cat,
		components: cat.components.map((c) =>
			c.type === 'transfer' ? { ...c, ports: [{ name: 'after_call', optional: true }] } : c
		)
	};
	const rows = (doc: FlowDocument) => storyRows(doc, withAfter).map(show);

	test('is left out while it leads nowhere, and heads a branch when it leads on', () => {
		expect(rows(order)).not.toContain('(open after_call)');
		expect(rows(order)).toEqual(story(order));
		const doc = jumpTo(order, { from: 'agent', port: 'after_call' }, 'goodbye');
		const r = rows(doc);
		const at = r.indexOf('    agent');
		expect(r.slice(at, at + 3)).toEqual(['    agent', '      [after_call]', '        -> goodbye']);
	});

	test('a transfer added between two does not go on to what came after it', () => {
		const { doc, id } = insertStep(
			order,
			withAfter,
			{ from: 'start', port: 'next' },
			withAfter.components.find((c) => c.type === 'transfer')!
		);
		expect(targetOf(doc, id, 'after_call')).toBe('');
	});
});

describe('changes', () => {
	test('names steps added, removed, changed and led elsewhere, not moved on the map', () => {
		let doc = insertStep(order, cat, { from: 'start', port: 'next' }, comp('play')).doc;
		doc = removeStep(doc, cat, 'wait');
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
