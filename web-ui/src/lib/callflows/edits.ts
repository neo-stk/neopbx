/**
 * What a person does to a flow on the map or in the list: adding a step on
 * a line, sending a line to another step, moving, removing, copying and
 * pasting steps. Each edit returns a new document and changes nothing else
 * in it, so the editor can undo it; what a step's place led to follows on.
 *
 * What goes along with a step: a step with one way on goes alone, and the
 * ways into it lead where it led. A step whose ways part takes what
 * follows only from it, and when all of that leads on to one step, the
 * ways into it lead there.
 */

import type { Catalogue, Component, Edge, FlowDocument, FlowNode, Variable } from '#lib/api/callflows.ts';
import { optionalPorts, type Way } from './lanes.ts';
import { atHome, clamped, placeBy } from './placed.ts';
import { addNode, connect, placeFor, portsOf, startOf, targetOf } from './model.ts';

/** Sends every way of a line to a step; '' leads them nowhere */
export function send(doc: FlowDocument, at: readonly Way[], to: string): FlowDocument {
	return at.reduce((d, w) => connect(d, w.from, w.port, to), doc);
}

/** The step a line leads to, '' for none */
const leadsTo = (doc: FlowDocument, at: readonly Way[]): string => {
	const to = at[0] ? targetOf(doc, at[0].from, at[0].port) : '';
	return doc.nodes.some((n) => n.id === to) ? to : '';
};

/** The nodes a call can reach from the start */
export function reachable(doc: FlowDocument, from = startOf(doc), without = ''): Set<string> {
	const seen = new Set<string>();
	const out = new Map<string, string[]>();
	for (const e of doc.edges) out.set(e.from, [...(out.get(e.from) ?? []), e.to]);
	const stack = from && from !== without ? [from] : [];
	while (stack.length) {
		const id = stack.pop();
		if (id === undefined) break;
		if (seen.has(id)) continue;
		seen.add(id);
		for (const to of out.get(id) ?? []) if (to !== without && !seen.has(to)) stack.push(to);
	}
	return seen;
}

/**
 * A node and the nodes that follow only from it: those its ways reach
 * that the start no longer reaches without it. The start is never part.
 */
export function onlyFrom(doc: FlowDocument, id: string): Set<string> {
	const start = startOf(doc);
	const withoutIt = reachable(doc, start, id);
	const fromIt = reachable(doc, id);
	const out = new Set<string>();
	// A way to a step that does not exist names no step to take along
	const ids = new Set(doc.nodes.map((n) => n.id));
	for (const n of fromIt) if (n !== start && ids.has(n) && (n === id || !withoutIt.has(n))) out.add(n);
	return out;
}

/**
 * Adds a step on a line. What the line led to before follows each of the
 * new step's ways on, so nothing after it is lost and the flow works at
 * once. Returns the new document and the new node's id.
 */
export function insertStep(
	doc: FlowDocument,
	cat: Catalogue | null,
	at: readonly Way[],
	comp: Component,
	config?: FlowNode['config']
): { doc: FlowDocument; id: string } {
	const before = leadsTo(doc, at);
	const added = addNode(doc, comp, placeFor(doc, at[0]?.from ?? null));
	let next = added.doc;
	if (config) next = { ...next, nodes: next.nodes.map((n) => (n.id === added.id ? { ...n, config } : n)) };
	next = send(next, at, added.id);
	const node = next.nodes.find((n) => n.id === added.id);
	if (before && node) {
		const optional = optionalPorts(node, cat);
		for (const port of portsOf(node, cat))
			if (!optional.has(port)) next = connect(next, added.id, port, before);
	}
	return { doc: next, id: added.id };
}

/** The steps that go along with a step, and the one step they all lead on to ('' for none or several) */
export function along(doc: FlowDocument, id: string): { steps: Set<string>; next: string } {
	const ids = new Set(doc.nodes.map((n) => n.id));
	const own = new Set(
		doc.edges.filter((e) => e.from === id && e.to !== id && ids.has(e.to)).map((e) => e.to)
	);
	if (own.size <= 1) return { steps: new Set([id]), next: [...own][0] ?? '' };
	const steps = onlyFrom(doc, id);
	const out = new Set(
		doc.edges.filter((e) => steps.has(e.from) && !steps.has(e.to) && ids.has(e.to)).map((e) => e.to)
	);
	return { steps, next: out.size === 1 ? ([...out][0] ?? '') : '' };
}

/** The ways of the steps that stay that lead nowhere once a step is removed */
export function leftOpen(doc: FlowDocument, id: string): Way[] {
	const { steps, next } = along(doc, id);
	return doc.edges
		.filter((e) => !steps.has(e.from) && steps.has(e.to) && !(next && e.to === id))
		.map((e) => ({ from: e.from, port: e.port }));
}

/** Removes a step with what goes along with it; the start cannot be removed */
export function removeStep(doc: FlowDocument, id: string): FlowDocument {
	const node = doc.nodes.find((n) => n.id === id);
	if (!node || node.type === 'start') return doc;
	const { steps, next } = along(doc, id);
	const edges: Edge[] = [];
	for (const e of doc.edges) {
		if (steps.has(e.from)) continue;
		if (!steps.has(e.to)) edges.push(e);
		else if (e.to === id && next) edges.push({ ...e, to: next });
	}
	return { ...doc, nodes: doc.nodes.filter((n) => !steps.has(n.id)), edges };
}

/** Whether a step can stand on a line: not on its own ways, nor where it stands already */
export function canMove(
	doc: FlowDocument,
	id: string,
	at: readonly Way[],
	/** What goes along with the step, when it is known already */
	steps: ReadonlySet<string> = along(doc, id).steps
): boolean {
	const node = doc.nodes.find((n) => n.id === id);
	if (!node || node.type === 'start' || !at.length) return false;
	return at.every((w) => !steps.has(w.from)) && leadsTo(doc, at) !== id;
}

/**
 * Leads what stood at a place on after the steps put there: the ways given;
 * without any, every open way of a lone step, as adding one does, or the
 * first open way of several
 */
function follow(
	doc: FlowDocument,
	cat: Catalogue | null,
	steps: ReadonlySet<string>,
	root: string,
	ways: readonly Way[],
	before: string
): FlowDocument {
	if (ways.length) return send(doc, ways, before);
	if (!before) return doc;
	const nodes = doc.nodes.filter((n) => steps.has(n.id)).sort((a, b) => +(b.id === root) - +(a.id === root));
	const open = nodes.flatMap((n) => {
		const optional = optionalPorts(n, cat);
		return portsOf(n, cat)
			.filter((port) => !optional.has(port) && !targetOf(doc, n.id, port))
			.map((port) => ({ from: n.id, port }));
	});
	return send(doc, steps.size === 1 ? open : open.slice(0, 1), before);
}

/** Moves a step, with what goes along with it, onto a line */
export function moveStep(
	doc: FlowDocument,
	cat: Catalogue | null,
	id: string,
	at: readonly Way[]
): FlowDocument {
	if (!canMove(doc, id, at)) return doc;
	const { steps, next } = along(doc, id);
	const edges: Edge[] = [];
	const ends: Way[] = [];
	for (const e of doc.edges) {
		if (!steps.has(e.from) && e.to === id) {
			if (next) edges.push({ ...e, to: next });
			continue;
		}
		if (next && steps.has(e.from) && e.to === next) ends.push({ from: e.from, port: e.port });
		edges.push(e);
	}
	let out: FlowDocument = { ...doc, edges };
	const before = leadsTo(out, at);
	out = send(out, at, id);
	// On a line it stands where the line has room for it
	return placeBy(follow(out, cat, steps, id, ends, steps.has(before) ? '' : before), id, null);
}

/** Steps on the clipboard: a fragment of a flow that another flow can take */
export interface Fragment {
	format: 'neopbx.call_flow_steps';
	version: 1;
	root: string;
	nodes: FlowNode[];
	edges: Edge[];
	variables: Variable[];
	/** The flow the steps came from; their ways to its other steps paste only into it */
	source?: string;
	/** Ways of the steps to steps outside them */
	outside?: Edge[];
	/** Ways of other steps to the first of them: a paste into the same flow takes those that lead nowhere now */
	into?: Edge[];
}

/** The texts of a node's config: settings, expressions and templates */
function textsOf(v: unknown, out: string[] = []): string[] {
	if (typeof v === 'string') out.push(v);
	else if (Array.isArray(v)) for (const x of v) textsOf(x, out);
	else if (v && typeof v === 'object')
		for (const [k, x] of Object.entries(v)) {
			// Spoken text names a variable only in a {{template}}, not as a
			// word of the sentence (#1058)
			if (k === 'text' && typeof x === 'string')
				out.push(...[...x.matchAll(/\{\{([^}]*)\}\}/g)].map((m) => m[1] ?? ''));
			else textsOf(x, out);
		}
	return out;
}

/** The flow's variables a node names: in its variable settings, expressions and templates */
function variablesOf(node: FlowNode, doc: FlowDocument): string[] {
	const words = new Set(textsOf(node.config).flatMap((t) => t.match(/[A-Za-z_][A-Za-z0-9_.]*/g) ?? []));
	return doc.variables.map((v) => v.name).filter((name) => words.has(name));
}

/** Copies a step and what goes along with it, with the variables they name */
export function copySteps(doc: FlowDocument, id: string, source = ''): Fragment | null {
	const node = doc.nodes.find((n) => n.id === id);
	if (!node || node.type === 'start') return null;
	const { steps } = along(doc, id);
	const nodes = doc.nodes.filter((n) => steps.has(n.id));
	const names = new Set(nodes.flatMap((n) => variablesOf(n, doc)));
	return {
		format: 'neopbx.call_flow_steps',
		version: 1,
		root: id,
		nodes: structuredClone(nodes),
		edges: doc.edges.filter((e) => steps.has(e.from) && steps.has(e.to)).map((e) => ({ ...e })),
		variables: doc.variables.filter((v) => names.has(v.name)).map((v) => ({ ...v })),
		source,
		outside: doc.edges.filter((e) => steps.has(e.from) && !steps.has(e.to)).map((e) => ({ ...e })),
		into: doc.edges.filter((e) => !steps.has(e.from) && e.to === id).map((e) => ({ ...e }))
	};
}

/** Reads a fragment from the clipboard's text; null when it is none */
export function parseFragment(text: string): Fragment | null {
	let raw: unknown;
	try {
		raw = JSON.parse(text);
	} catch {
		return null;
	}
	const f = raw as Partial<Fragment> | null;
	if (!f || f.format !== 'neopbx.call_flow_steps' || f.version !== 1) return null;
	if (!Array.isArray(f.nodes) || !Array.isArray(f.edges) || typeof f.root !== 'string') return null;
	if (!f.nodes.some((n) => n && n.id === f.root)) return null;
	if (f.nodes.some((n) => !n || typeof n.id !== 'string' || typeof n.type !== 'string' || n.type === 'start'))
		return null;
	return {
		format: 'neopbx.call_flow_steps',
		version: 1,
		root: f.root,
		nodes: f.nodes.map((n) => ({
			id: n.id,
			type: n.type,
			label: typeof n.label === 'string' ? n.label : '',
			x: Number(n.x) || 0,
			y: Number(n.y) || 0,
			...(Number.isInteger(n.offset?.x) && Number.isInteger(n.offset?.y)
				? { offset: clamped({ x: n.offset?.x ?? 0, y: n.offset?.y ?? 0 }) }
				: {}),
			config: n.config && typeof n.config === 'object' ? n.config : {}
		})),
		edges: edgesOf(f.edges),
		variables: Array.isArray(f.variables) ? f.variables : [],
		source: typeof f.source === 'string' ? f.source : '',
		outside: edgesOf(f.outside),
		into: edgesOf(f.into)
	};
}

function edgesOf(v: unknown): Edge[] {
	if (!Array.isArray(v)) return [];
	return (v as Partial<Edge>[])
		.filter((e) => e && typeof e.from === 'string' && typeof e.port === 'string' && typeof e.to === 'string')
		.map((e) => ({ from: e.from as string, port: e.port as string, to: e.to as string }));
}

/**
 * Puts a fragment on a line. Its nodes get ids that are free in the
 * document, the variables it names that the document lacks are added, and
 * what the line led to before follows where the copied steps led on. Back
 * in the flow they came from, other ways that led to them and lead nowhere
 * since they were cut lead to them again.
 * Returns the new document and the root's new id.
 */
export function pasteSteps(
	doc: FlowDocument,
	cat: Catalogue | null,
	at: readonly Way[],
	frag: Fragment,
	source = ''
): { doc: FlowDocument; id: string } {
	const taken = new Set(doc.nodes.map((n) => n.id));
	const ids = new Map<string, string>();
	for (const n of frag.nodes) {
		let id = n.id;
		const base = id.replace(/_\d+$/, '');
		for (let i = 2; taken.has(id); i++) id = `${base}_${i}`;
		taken.add(id);
		ids.set(n.id, id);
	}
	const idOf = (old: string) => ids.get(old) ?? old;
	const home = !!source && frag.source === source;
	const nodes = frag.nodes.map((n) => ({
		...structuredClone(n.id === frag.root ? atHome(n) : n),
		id: idOf(n.id)
	}));
	const have = new Set(doc.variables.map((v) => v.name));
	const before = leadsTo(doc, at);
	let next: FlowDocument = {
		...doc,
		variables: [...doc.variables, ...frag.variables.filter((v) => !have.has(v.name))],
		nodes: [...doc.nodes, ...nodes],
		edges: [
			...doc.edges,
			...frag.edges
				.filter((e) => ids.has(e.from) && ids.has(e.to))
				.map((e) => ({ from: idOf(e.from), port: e.port, to: idOf(e.to) }))
		]
	};
	next = send(next, at, idOf(frag.root));
	const outside = (frag.outside ?? []).filter((e) => ids.has(e.from));
	let ends: Way[] = [];
	if (new Set(outside.map((e) => e.to)).size === 1)
		ends = outside.map((e) => ({ from: idOf(e.from), port: e.port }));
	else if (home)
		for (const e of outside)
			if (doc.nodes.some((n) => n.id === e.to)) next = connect(next, idOf(e.from), e.port, e.to);
	next = follow(next, cat, new Set(ids.values()), idOf(frag.root), ends, before);
	if (home)
		for (const e of frag.into ?? [])
			if (doc.nodes.some((n) => n.id === e.from) && !targetOf(next, e.from, e.port))
				next = connect(next, e.from, e.port, idOf(frag.root));
	return { doc: next, id: idOf(frag.root) };
}

/** Whether a call goes on after the steps of a fragment: they led on somewhere, or have a way that is open */
export function goesOn(cat: Catalogue | null, frag: Fragment): boolean {
	if (frag.outside?.length) return true;
	const taken = new Set(frag.edges.map((e) => `${e.from}\n${e.port}`));
	return frag.nodes.some((n) => {
		const optional = optionalPorts(n, cat);
		return portsOf(n, cat).some((p) => !optional.has(p) && !taken.has(`${n.id}\n${p}`));
	});
}

/** A name for a new variable that the document does not have yet */
export function freeVariable(doc: FlowDocument, base: string): string {
	const taken = new Set(doc.variables.map((v) => v.name));
	if (!taken.has(base)) return base;
	for (let i = 2; ; i++) if (!taken.has(`${base}_${i}`)) return `${base}_${i}`;
}

/** Adds a variable when the document does not have it */
export function ensureVariable(
	doc: FlowDocument,
	name: string,
	type: Variable['type'] = 'string'
): FlowDocument {
	if (!/^[a-z][a-z0-9_]{0,39}$/.test(name) || doc.variables.some((v) => v.name === name)) return doc;
	return { ...doc, variables: [...doc.variables, { name, type, default: type === 'number' ? '0' : '' }] };
}

/** The variable a new step of a type keeps something in, and its type */
export const NEW_VARIABLE: Readonly<Record<string, { name: string; type: Variable['type'] }>> = {
	input: { name: 'entry', type: 'string' },
	record: { name: 'message', type: 'string' },
	speech_input: { name: 'speech', type: 'string' },
	extension_status: { name: 'status', type: 'string' }
};

/** What changed from one document to another, step by step */
export interface Change {
	kind: 'added' | 'removed' | 'changed' | 'moved' | 'settings';
	/** The node in the newer document, or in the older one when it was removed */
	node: FlowNode | null;
	before: FlowNode | null;
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/**
 * The changes between two documents: steps added, removed, changed in
 * their settings or label, and steps whose ways on lead elsewhere; then
 * a change of the flow's own settings. A step's place on the map is no
 * change.
 */
export function changes(older: FlowDocument, newer: FlowDocument): Change[] {
	const out: Change[] = [];
	const oldById = new Map(older.nodes.map((n) => [n.id, n]));
	const newIds = new Set(newer.nodes.map((n) => n.id));
	const waysOf = (d: FlowDocument, id: string) =>
		d.edges
			.filter((e) => e.from === id)
			.map((e) => `${e.port}>${e.to}`)
			.sort();
	for (const n of newer.nodes) {
		const o = oldById.get(n.id);
		if (!o || o.type !== n.type) {
			if (o) out.push({ kind: 'removed', node: o, before: o });
			out.push({ kind: 'added', node: n, before: null });
		} else if (!same(o.config, n.config) || o.label !== n.label)
			out.push({ kind: 'changed', node: n, before: o });
		else if (!same(waysOf(older, n.id), waysOf(newer, n.id))) out.push({ kind: 'moved', node: n, before: o });
	}
	for (const o of older.nodes) if (!newIds.has(o.id)) out.push({ kind: 'removed', node: o, before: o });
	if (
		!same(older.variables, newer.variables) ||
		older.time_zone !== newer.time_zone ||
		older.language !== newer.language ||
		!same(older.limits, newer.limits) ||
		!same(older.fallback, newer.fallback)
	)
		out.push({ kind: 'settings', node: null, before: null });
	return out;
}
