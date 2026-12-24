/**
 * The shape of a flow as a person sees it, for the map and the list alike:
 * the lines that leave each step (lanes), which step each part of the flow
 * hangs under, where ways meet again, which ways go back, and the steps no
 * call reaches.
 *
 * A lane is one line: one way on, or several that belong together and lead
 * to the same place ("Closed, on a break or on a holiday"). A lane leads to
 *   child  a step only this lane reaches,
 *   join   a step several lanes reach; it stands under the step where the
 *          ways to it part (its dominator),
 *   back   a step the call has passed already (a retry),
 *   jump   a step that stands in another part (from steps no call reaches),
 *   open   nowhere.
 */
import type { Catalogue, FlowDocument, FlowNode } from '#lib/api/callflows.ts';
import { portsOf } from './model.ts';

/** A place a way leads from: a step's output */
export interface Way {
	from: string;
	port: string;
}

export type LaneKind = 'child' | 'join' | 'back' | 'jump' | 'open';

export interface Lane {
	/** Stays the same while the flow changes around it */
	key: string;
	from: string;
	ports: string[];
	/** The step it leads to, '' for none */
	to: string;
	kind: LaneKind;
}

export interface Shape {
	nodes: Map<string, FlowNode>;
	/** The lanes of each step, in the step's order */
	lanes: Map<string, Lane[]>;
	/** Under each step, the steps where its ways meet again, in rows: a later row depends on an earlier one */
	joins: Map<string, string[][]>;
	/** The first step of each part: the start, then those no call reaches */
	roots: string[];
	/** The lanes that lead into each step */
	into: Map<string, Lane[]>;
}

/** The outputs that keep a line of their own; the others share one while they lead to the same place */
const ALONE: Readonly<Record<string, 'all' | readonly string[]>> = {
	condition: 'all',
	date_time: 'all',
	loop: 'all',
	office_hours: ['open'],
	input: ['valid'],
	record: ['recorded'],
	speech_input: ['recognized'],
	http_request: 'all',
	lookup: 'all',
	queue_status: ['available']
};

function alone(node: FlowNode, port: string): boolean {
	if (node.type === 'menu') return port !== 'timeout' && port !== 'invalid';
	const rule = ALONE[node.type];
	return rule === 'all' || (rule?.includes(port) ?? false);
}

/** The outputs of a node that may lead nowhere (a transfer's "after the call") */
export function optionalPorts(node: FlowNode, cat: Catalogue | null): Set<string> {
	const comp = cat?.components.find((c) => c.type === node.type);
	return new Set((comp?.ports ?? []).filter((p) => p.optional).map((p) => p.name));
}

/** The ways of a lane, for the edits */
export const waysOf = (lane: Lane): Way[] => lane.ports.map((port) => ({ from: lane.from, port }));

/** The lanes of one node; an optional output that leads nowhere has none */
function lanesOf(node: FlowNode, cat: Catalogue | null, target: (port: string) => string): Lane[] {
	const optional = optionalPorts(node, cat);
	const out: Lane[] = [];
	const shared = new Map<string, Lane>();
	for (const port of portsOf(node, cat)) {
		const to = target(port);
		if (!to && optional.has(port)) continue;
		const own = alone(node, port) || optional.has(port);
		const same = own ? undefined : shared.get(to);
		if (same) {
			same.ports.push(port);
			continue;
		}
		const lane: Lane = { key: `${node.id}:${port}`, from: node.id, ports: [port], to, kind: 'open' };
		if (!own) shared.set(to, lane);
		out.push(lane);
	}
	return out;
}

export function shapeOf(doc: FlowDocument, cat: Catalogue | null): Shape {
	const nodes = new Map(doc.nodes.map((n) => [n.id, n]));
	const targets = new Map<string, string>();
	for (const e of doc.edges) if (nodes.has(e.to)) targets.set(`${e.from}\n${e.port}`, e.to);
	const lanes = new Map<string, Lane[]>();
	for (const n of doc.nodes)
		lanes.set(
			n.id,
			lanesOf(n, cat, (p) => targets.get(`${n.id}\n${p}`) ?? '')
		);

	const into = new Map<string, Lane[]>();
	for (const list of lanes.values())
		for (const l of list) if (l.to) into.set(l.to, [...(into.get(l.to) ?? []), l]);

	const start = doc.nodes.find((n) => n.type === 'start')?.id;
	const part = new Map<string, number>();
	const roots: string[] = [];
	const joins = new Map<string, string[][]>();

	const walk = (root: string) => {
		const at = roots.push(root) - 1;
		const open = new Set<string>();
		const after: string[] = [];
		const stack: { id: string; next: number }[] = [{ id: root, next: 0 }];
		part.set(root, at);
		open.add(root);
		while (stack.length) {
			const top = stack[stack.length - 1] as { id: string; next: number };
			const lane = (lanes.get(top.id) ?? [])[top.next++];
			if (!lane) {
				stack.pop();
				open.delete(top.id);
				after.push(top.id);
				continue;
			}
			if (!lane.to) continue;
			const known = part.get(lane.to);
			if (known === undefined) {
				part.set(lane.to, at);
				open.add(lane.to);
				stack.push({ id: lane.to, next: 0 });
				lane.kind = 'child';
			} else if (known !== at) lane.kind = 'jump';
			else lane.kind = open.has(lane.to) ? 'back' : 'child';
		}
		hang(after.reverse());
	};

	/** Finds the step each step of a part hangs under, from the part's steps in the order of the call */
	const hang = (order: string[]) => {
		const rank = new Map(order.map((id, i) => [id, i]));
		const above = new Map<string, string>();
		const forward = (id: string) =>
			(into.get(id) ?? []).filter((l) => l.kind === 'child' && rank.has(l.from));
		for (const id of order.slice(1)) {
			let common = '';
			for (const l of forward(id)) {
				let a = l.from;
				let b = common || a;
				while (a !== b) {
					while ((rank.get(a) ?? 0) > (rank.get(b) ?? 0)) a = above.get(a) ?? '';
					while ((rank.get(b) ?? 0) > (rank.get(a) ?? 0)) b = above.get(b) ?? '';
				}
				common = a;
			}
			above.set(id, common);
		}
		const row = new Map<string, number>();
		for (const id of order.slice(1)) {
			const ways = forward(id);
			if (ways.length < 2) continue;
			for (const l of ways) l.kind = 'join';
			const owner = above.get(id) ?? '';
			let at = 0;
			for (const l of ways) {
				let c = l.from;
				while (c !== owner && above.get(c) !== owner) c = above.get(c) ?? owner;
				if (c !== owner && row.has(c)) at = Math.max(at, (row.get(c) ?? 0) + 1);
			}
			row.set(id, at);
			const rows = joins.get(owner) ?? [];
			while (rows.length <= at) rows.push([]);
			rows[at]?.push(id);
			joins.set(owner, rows);
		}
	};

	if (start) walk(start);
	// Then the steps no call reaches: first those nothing leads to
	const fresh = () => doc.nodes.filter((n) => !part.has(n.id));
	for (const n of fresh())
		if (!part.has(n.id) && !(into.get(n.id) ?? []).some((l) => !part.has(l.from) && l.from !== n.id))
			walk(n.id);
	for (const n of fresh()) if (!part.has(n.id)) walk(n.id);
	return { nodes, lanes, joins, roots, into };
}
