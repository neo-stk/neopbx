/**
 * The flow as a story (docs/flow-designer.md): the nodes in the order a
 * call meets them, as rows that read from top to bottom. A step with one
 * way on is followed by the next step at the same depth; a step with
 * several ways on shows each way as an indented story of its own, headed
 * by when it is taken. A step a call reaches a second way is written once,
 * where the call meets it first, and the other ways say "go on at" it. A
 * way that leads nowhere is an open row. Steps no call reaches come last.
 *
 * The edits here return a new document and change nothing else in it:
 * adding a step where a way leads, sending a way to another step, removing
 * a step (its single way on takes its place) or a step with what follows
 * only from it, and copying and pasting steps as a fragment that can go
 * into another flow. Everything is plain data, unit tested in
 * tests/unit/callflows.
 */

import type { Catalogue, Component, Edge, FlowDocument, FlowNode, Variable } from '#lib/api/callflows.ts';
import { addNode, connect, placeFor, portsOf, startOf, targetOf } from './model.ts';

/** A place a way leads from: a node's output port */
export interface Way {
	from: string;
	port: string;
}

export type Row =
	| { kind: 'step'; key: string; depth: number; node: FlowNode; via: Way | null; branches: boolean }
	| { kind: 'branch'; key: string; depth: number; node: FlowNode; port: string; ports: string[] }
	| { kind: 'jump'; key: string; depth: number; via: Way; to: string }
	| { kind: 'open'; key: string; depth: number; via: Way }
	| { kind: 'unreached'; key: string; depth: number };

/** The ways on of a node that lead somewhere or nowhere, grouped by where they lead */
export interface WayGroup {
	/** The ports that lead to the same place, in the node's order */
	ports: string[];
	to: string;
}

/**
 * A node's ways on, with ports that lead to the same step put together
 * (a mail that goes on to the goodbye whether it was sent or not). Ports
 * that lead nowhere each stay on their own.
 */
export function wayGroups(doc: FlowDocument, node: FlowNode, cat: Catalogue | null): WayGroup[] {
	const out: WayGroup[] = [];
	for (const p of portsOf(node, cat)) {
		const to = targetOf(doc, node.id, p);
		const same = to ? out.find((g) => g.to === to) : undefined;
		if (same) same.ports.push(p);
		else out.push({ ports: [p], to });
	}
	return out;
}

/**
 * Which node's way each node is written under: the way that reaches it
 * with the least indentation (a step with one way on adds none, a branch
 * adds one), the earlier port on a tie. A 0-1 breadth-first search.
 */
function owners(doc: FlowDocument, cat: Catalogue | null): Map<string, string> {
	const byId = new Map(doc.nodes.map((n) => [n.id, n]));
	const cost = new Map<string, number>();
	const owner = new Map<string, string>();
	const start = startOf(doc);
	if (!start) return owner;
	const queue: string[] = [start];
	cost.set(start, 0);
	const done = new Set<string>();
	while (queue.length) {
		const id = queue.shift();
		if (id === undefined) break;
		if (done.has(id)) continue;
		done.add(id);
		const node = byId.get(id);
		if (!node) continue;
		const groups = wayGroups(doc, node, cat);
		const step = groups.length > 1 ? 1 : 0;
		const here = cost.get(id) ?? 0;
		for (const g of groups) {
			if (!g.to || !byId.has(g.to)) continue;
			const c = here + step;
			const known = cost.get(g.to);
			if (known === undefined || c < known) {
				cost.set(g.to, c);
				owner.set(g.to, id);
				if (step === 0) queue.unshift(g.to);
				else queue.push(g.to);
			}
		}
	}
	return owner;
}

/**
 * The story as rows. Each node is written once, under the way that
 * reaches it with the least indentation; every other way to it is a jump
 * row. A node whose ways all lead to one place reads as one way on, so
 * the next step follows at the same depth.
 */
export function storyRows(doc: FlowDocument, cat: Catalogue | null): Row[] {
	const byId = new Map(doc.nodes.map((n) => [n.id, n]));
	const placed = new Set<string>();
	const owner = owners(doc, cat);
	const rows: Row[] = [];

	const sequence = (first: string, depth: number, via: Way | null) => {
		let id = first;
		let way = via;
		for (;;) {
			const node = byId.get(id);
			if (!node) {
				if (way) rows.push({ kind: 'open', key: `open:${way.from}:${way.port}`, depth, via: way });
				return;
			}
			const home = owner.get(id);
			if (placed.has(id) || (way && home !== undefined && home !== way.from)) {
				if (way) rows.push({ kind: 'jump', key: `jump:${way.from}:${way.port}`, depth, via: way, to: id });
				return;
			}
			placed.add(id);
			// A way that may lead nowhere (a transfer's after the call) is left
			// out while it does, and heads a branch of its own when it leads on
			const optional = optionalPorts(node, cat);
			const groups = wayGroups(doc, node, cat).filter(
				(g) => g.to !== '' || !g.ports.every((p) => optional.has(p))
			);
			const single = groups.length === 1 && !groups[0]?.ports.some((p) => optional.has(p));
			rows.push({
				kind: 'step',
				key: `step:${id}`,
				depth,
				node,
				via: way,
				branches: !single && groups.length > 0
			});
			if (!groups.length) return;
			if (single) {
				const g = groups[0];
				const port = g?.ports[0] ?? '';
				way = { from: id, port };
				if (!g?.to) {
					rows.push({ kind: 'open', key: `open:${id}:${port}`, depth, via: way });
					return;
				}
				id = g.to;
				continue;
			}
			for (const g of groups) {
				const port = g.ports[0] ?? '';
				rows.push({
					kind: 'branch',
					key: `branch:${id}:${g.ports.join('+')}`,
					depth: depth + 1,
					node,
					port,
					ports: g.ports
				});
				sequence(g.to, depth + 2, { from: id, port });
			}
			return;
		}
	};

	const start = startOf(doc);
	if (start) sequence(start, 0, null);
	const rest = doc.nodes.filter((n) => !placed.has(n.id));
	if (rest.length) {
		rows.push({ kind: 'unreached', key: 'unreached', depth: 0 });
		// Roots first: unreached nodes no other unreached node leads to
		const into = new Set(doc.edges.filter((e) => !placed.has(e.from)).map((e) => e.to));
		for (const n of rest) if (!into.has(n.id) && !placed.has(n.id)) sequence(n.id, 1, null);
		for (const n of rest) if (!placed.has(n.id)) sequence(n.id, 1, null);
	}
	return rows;
}

/** The ports of a node that may lead nowhere */
export function optionalPorts(node: FlowNode, cat: Catalogue | null): Set<string> {
	const comp = cat?.components.find((c) => c.type === node.type);
	return new Set((comp?.ports ?? []).filter((p) => p.optional).map((p) => p.name));
}

/**
 * The rows a person sees with some branches folded: a folded branch row
 * stays, the rows under it go until the depth comes back to its own.
 */
export function visibleRows(rows: readonly Row[], folded: ReadonlySet<string>): Row[] {
	const out: Row[] = [];
	let hideBelow = -1;
	for (const r of rows) {
		if (hideBelow >= 0) {
			if (r.depth > hideBelow) continue;
			hideBelow = -1;
		}
		out.push(r);
		if (r.kind === 'branch' && folded.has(r.key)) hideBelow = r.depth;
	}
	return out;
}

/** The keys of the branch rows a row sits under, nearest last */
export function branchesAbove(rows: readonly Row[], key: string): string[] {
	const at = rows.findIndex((r) => r.key === key);
	if (at < 0) return [];
	const out: string[] = [];
	let depth = rows[at]?.depth ?? 0;
	for (let i = at - 1; i >= 0 && depth > 0; i--) {
		const r = rows[i];
		if (r && r.kind === 'branch' && r.depth < depth) {
			out.unshift(r.key);
			depth = r.depth;
		}
	}
	return out;
}

/** The nodes a call can reach from the start */
export function reachable(doc: FlowDocument, from = startOf(doc), without = ''): Set<string> {
	const seen = new Set<string>();
	const stack = from && from !== without ? [from] : [];
	while (stack.length) {
		const id = stack.pop();
		if (id === undefined) break;
		if (seen.has(id)) continue;
		seen.add(id);
		for (const e of doc.edges) if (e.from === id && e.to !== without && !seen.has(e.to)) stack.push(e.to);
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
 * Adds a step where a way leads. What the way led to before follows each
 * of the new step's ways on, so nothing after it is lost and the flow
 * works at once. Returns the new document and the new node's id.
 */
export function insertStep(
	doc: FlowDocument,
	cat: Catalogue | null,
	at: Way,
	comp: Component,
	config?: FlowNode['config']
): { doc: FlowDocument; id: string } {
	const before = targetOf(doc, at.from, at.port);
	const added = addNode(doc, comp, placeFor(doc, at.from));
	let next = added.doc;
	if (config) next = { ...next, nodes: next.nodes.map((n) => (n.id === added.id ? { ...n, config } : n)) };
	next = connect(next, at.from, at.port, added.id);
	// Every way of the new step goes on to what came after it, so the flow
	// works as it did until a way is sent elsewhere
	const node = next.nodes.find((n) => n.id === added.id);
	if (before && node) {
		const optional = optionalPorts(node, cat);
		for (const port of portsOf(node, cat))
			if (!optional.has(port)) next = connect(next, added.id, port, before);
	}
	return { doc: next, id: added.id };
}

/** Sends a way to another step that is already in the flow ("go on at") */
export function jumpTo(doc: FlowDocument, at: Way, to: string): FlowDocument {
	return connect(doc, at.from, at.port, to);
}

/** What removing a step takes: the steps that go, and where the ways into it lead after */
function removal(doc: FlowDocument, cat: Catalogue | null, id: string, rest: boolean) {
	const node = doc.nodes.find((n) => n.id === id);
	const gone = rest ? onlyFrom(doc, id) : new Set([id]);
	const targets = new Set(node ? portsOf(node, cat).map((p) => targetOf(doc, id, p)) : []);
	const onlyNext = !rest && targets.size === 1 ? ([...targets][0] ?? '') : '';
	return { node, gone, onlyNext: onlyNext !== id ? onlyNext : '' };
}

/**
 * The ways that would lead nowhere once a step is removed (removeStep with
 * the same rest): ways of the steps that stay into the steps that go, but
 * not those that go on where the step led, and not the way given (the
 * one the step is shown under).
 */
export function waysLeftOpen(
	doc: FlowDocument,
	cat: Catalogue | null,
	id: string,
	rest: boolean,
	except: Way | null = null
): Way[] {
	const { gone, onlyNext } = removal(doc, cat, id, rest);
	return doc.edges
		.filter((e) => !gone.has(e.from) && gone.has(e.to) && !(e.to === id && onlyNext))
		.filter((e) => !(except && e.from === except.from && e.port === except.port))
		.map((e) => ({ from: e.from, port: e.port }));
}

/**
 * Removes a step. When it has one way on, the ways that led to it lead
 * where it led; otherwise they lead nowhere. With rest, the steps that
 * follow only from it go too. The start cannot be removed.
 */
export function removeStep(doc: FlowDocument, cat: Catalogue | null, id: string, rest = false): FlowDocument {
	const { node, gone, onlyNext } = removal(doc, cat, id, rest);
	if (!node || node.type === 'start') return doc;
	const edges: Edge[] = [];
	for (const e of doc.edges) {
		if (gone.has(e.from)) continue;
		if (gone.has(e.to)) {
			if (e.to === id && onlyNext) edges.push({ ...e, to: onlyNext });
			continue;
		}
		edges.push(e);
	}
	return { ...doc, nodes: doc.nodes.filter((n) => !gone.has(n.id)), edges };
}

/** Steps on the clipboard: a fragment of a flow that another flow can take */
export interface Fragment {
	format: 'neopbx.call_flow_steps';
	version: 1;
	root: string;
	nodes: FlowNode[];
	edges: Edge[];
	variables: Variable[];
	/** The flow the steps came from; ways to and from its other steps paste only into it */
	source?: string;
	/** The way the root was shown under when copied */
	cutFrom?: Way | null;
	/** Ways of the steps to steps outside them */
	outside?: Edge[];
	/** Ways of other steps into the steps, besides cutFrom */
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

/**
 * Copies a step and the steps that follow only from it, with the
 * variables they name, their ways to other steps, and the ways of other
 * steps into them, so a paste where they were cut gives the flow back
 * as it was.
 */
export function copySteps(
	doc: FlowDocument,
	cat: Catalogue | null,
	id: string,
	cutFrom: Way | null = null,
	source = ''
): Fragment | null {
	const node = doc.nodes.find((n) => n.id === id);
	if (!node || node.type === 'start') return null;
	const ids = onlyFrom(doc, id);
	const nodes = doc.nodes.filter((n) => ids.has(n.id));
	const names = new Set(nodes.flatMap((n) => variablesOf(n, doc)));
	return {
		format: 'neopbx.call_flow_steps',
		version: 1,
		root: id,
		nodes: structuredClone(nodes),
		edges: doc.edges.filter((e) => ids.has(e.from) && ids.has(e.to)).map((e) => ({ ...e })),
		variables: doc.variables.filter((v) => names.has(v.name)).map((v) => ({ ...v })),
		source,
		cutFrom,
		outside: doc.edges.filter((e) => ids.has(e.from) && !ids.has(e.to)).map((e) => ({ ...e })),
		into: doc.edges
			.filter((e) => !ids.has(e.from) && ids.has(e.to))
			.filter((e) => !(cutFrom && e.from === cutFrom.from && e.port === cutFrom.port))
			.map((e) => ({ ...e }))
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
			config: n.config && typeof n.config === 'object' ? n.config : {}
		})),
		edges: f.edges.filter((e) => e && typeof e.from === 'string' && typeof e.to === 'string'),
		variables: Array.isArray(f.variables) ? f.variables : [],
		source: typeof f.source === 'string' ? f.source : '',
		cutFrom:
			f.cutFrom && typeof f.cutFrom.from === 'string' && typeof f.cutFrom.port === 'string'
				? { from: f.cutFrom.from, port: f.cutFrom.port }
				: null,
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
 * Puts a fragment where a way leads. Its nodes get ids that are free in
 * the document, the variables it names that the document lacks are added,
 * and what the way led to before follows the fragment's first open way on
 * (the root's first, else the first of the steps after it), as adding a
 * single step keeps it (#1058). Returns the new document and the root's
 * new id.
 */
export function pasteSteps(
	doc: FlowDocument,
	cat: Catalogue | null,
	at: Way,
	frag: Fragment,
	source = ''
): { doc: FlowDocument; id: string } {
	// Into the flow it came from, the steps keep their ways to and from the
	// other steps; where they were cut, also their place
	const home = !!source && frag.source === source;
	const back = home && !!frag.cutFrom && frag.cutFrom.from === at.from && frag.cutFrom.port === at.port;
	const taken = new Set(doc.nodes.map((n) => n.id));
	const ids = new Map<string, string>();
	for (const n of frag.nodes) {
		let id = n.id;
		if (taken.has(id)) {
			const base = id.replace(/_\d+$/, '');
			for (let i = 2; ; i++)
				if (!taken.has(`${base}_${i}`)) {
					id = `${base}_${i}`;
					break;
				}
		}
		taken.add(id);
		ids.set(n.id, id);
	}
	const anchor = placeFor(doc, at.from);
	const root = frag.nodes.find((n) => n.id === frag.root);
	const dx = back ? 0 : anchor.x - (root?.x ?? 0);
	const dy = back ? 0 : anchor.y - (root?.y ?? 0);
	const idOf = (old: string) => ids.get(old) ?? old;
	const nodes = frag.nodes.map((n) => ({
		...structuredClone(n),
		id: idOf(n.id),
		x: Math.max(0, n.x + dx),
		y: Math.max(0, n.y + dy)
	}));
	const edges = frag.edges
		.filter((e) => ids.has(e.from) && ids.has(e.to))
		.map((e) => ({ from: idOf(e.from), port: e.port, to: idOf(e.to) }));
	const have = new Set(doc.variables.map((v) => v.name));
	const variables = [...doc.variables, ...frag.variables.filter((v) => !have.has(v.name))];
	const before = targetOf(doc, at.from, at.port);
	let next: FlowDocument = {
		...doc,
		variables,
		nodes: [...doc.nodes, ...nodes],
		edges: [...doc.edges, ...edges]
	};
	const rootId = idOf(frag.root);
	next = connect(next, at.from, at.port, rootId);
	if (home) {
		for (const e of frag.outside ?? []) if (ids.has(e.from)) next = connect(next, idOf(e.from), e.port, e.to);
		for (const e of frag.into ?? [])
			if (ids.has(e.to) && next.nodes.some((n) => n.id === e.from) && !targetOf(next, e.from, e.port))
				next = connect(next, e.from, e.port, idOf(e.to));
	}
	if (before) {
		const open: Way[] = [];
		for (const n of nodes) {
			const optional = optionalPorts(n, cat);
			for (const p of portsOf(n, cat))
				if (!targetOf(next, n.id, p) && !optional.has(p)) open.push({ from: n.id, port: p });
		}
		const first = open.find((w) => w.from === rootId) ?? open[0];
		if (first) next = connect(next, first.from, first.port, before);
	}
	return { doc: next, id: rootId };
}

/** The way that leads into a step in the story: the way of its row, or null for the start */
export function wayInto(rows: readonly Row[], id: string): Way | null {
	const r = rows.find((x) => x.kind === 'step' && x.node.id === id);
	return r && r.kind === 'step' ? r.via : null;
}

/** Where a step added after a node goes: its single way on, or null when it has several or none */
export function wayAfter(doc: FlowDocument, cat: Catalogue | null, node: FlowNode): Way | null {
	const optional = optionalPorts(node, cat);
	const groups = wayGroups(doc, node, cat).filter((g) => !g.ports.every((p) => optional.has(p)));
	const port = groups.length === 1 ? groups[0]?.ports[0] : undefined;
	return port === undefined ? null : { from: node.id, port };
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

/** What the add dialog hands back: a new step, a way that goes on at a step, or the copied steps */
export type Choice = { kind: 'step'; type: string } | { kind: 'jump'; to: string } | { kind: 'paste' };
