/**
 * The call flow designer's logic without DOM: a node's output ports, new
 * nodes with their component's defaults, edits that return a new document
 * (so the editor can undo them), the keyboard's way between nodes on the
 * canvas, and import and export. The rules mirror the server's (callflows.PortsOf); the
 * server's check decides what is valid.
 */

import type {
	Catalogue,
	Component,
	Config,
	Edge,
	Finding,
	FlowDocument,
	FlowNode
} from '#lib/api/callflows.ts';

/** The keys of the keypad, in the order menus list them */
export const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '*', '#'] as const;

/** The size of a node on the canvas, in canvas units */
export const NODE_W = 208;
export const NODE_H = 64;
/** How far apart ports sit under a node */
export const PORT_GAP = 26;
/** The grid nodes snap to */
export const GRID = 8;

export function componentOf(cat: Catalogue | null, type: string): Component | undefined {
	return cat?.components.find((c) => c.type === type);
}

/** A node's output ports: the keys of a menu, the branches of a condition, then the fixed ones */
export function portsOf(node: FlowNode, cat: Catalogue | null): string[] {
	const comp = componentOf(cat, node.type);
	const out: string[] = [];
	if (node.type === 'menu') {
		const options = Array.isArray(node.config.options) ? (node.config.options as string[]) : [];
		for (const k of KEYS) if (options.includes(k)) out.push(k);
	}
	if (node.type === 'condition') {
		const branches = Array.isArray(node.config.branches) ? (node.config.branches as { id: string }[]) : [];
		for (const b of branches) if (b && typeof b.id === 'string') out.push(b.id);
	}
	for (const p of comp?.ports ?? []) out.push(p.name);
	return out;
}

/** The settings a new node of a component starts with */
export function defaultsOf(comp: Component): Config {
	const cfg: Config = {};
	for (const f of comp.fields ?? []) {
		switch (f.kind) {
			case 'prompts':
			case 'keys':
			case 'branches':
			case 'assignments':
			case 'headers':
			case 'extracts':
			case 'times':
			case 'dates':
			case 'numbers':
			case 'variables':
				cfg[f.name] = [];
				break;
			case 'destination':
				cfg[f.name] = null;
				break;
			case 'boolean':
				cfg[f.name] = f.default === true;
				break;
			case 'integer':
				cfg[f.name] = typeof f.default === 'number' ? f.default : 0;
				break;
			default:
				cfg[f.name] = typeof f.default === 'string' ? f.default : '';
		}
	}
	if (comp.type === 'menu') cfg.options = ['1', '2'];
	if (comp.type === 'condition') cfg.branches = [{ id: 'yes', label: '', when: 'true' }];
	if (comp.type === 'play') cfg.prompts = [{ prompt: 'ivr.welcome' }];
	if (comp.type === 'set') cfg.assignments = [];
	return cfg;
}

/** A free id for a new node of a type: menu, menu_2, ... */
export function newNodeId(doc: FlowDocument, type: string): string {
	const taken = new Set(doc.nodes.map((n) => n.id));
	const base = type.replace(/[^a-z0-9_-]/g, '_').slice(0, 30) || 'node';
	if (!taken.has(base)) return base;
	for (let i = 2; ; i++) if (!taken.has(`${base}_${i}`)) return `${base}_${i}`;
}

const snap = (v: number) => Math.max(0, Math.round(v / GRID) * GRID);

/** A free place for a new node: under the node it follows, else under the lowest one */
export function placeFor(doc: FlowDocument, after: string | null): { x: number; y: number } {
	const prev = after ? doc.nodes.find((n) => n.id === after) : undefined;
	let x = prev ? prev.x : 40;
	let y = prev ? prev.y + NODE_H + 96 : 40;
	if (!prev && doc.nodes.length) y = Math.max(...doc.nodes.map((n) => n.y)) + NODE_H + 96;
	// Move right until nothing sits there
	while (doc.nodes.some((n) => Math.abs(n.x - x) < NODE_W && Math.abs(n.y - y) < NODE_H + 40))
		x += NODE_W + 40;
	return { x: snap(x), y: snap(y) };
}

export function addNode(
	doc: FlowDocument,
	comp: Component,
	at: { x: number; y: number }
): { doc: FlowDocument; id: string } {
	const id = newNodeId(doc, comp.type);
	const node: FlowNode = {
		id,
		type: comp.type,
		label: '',
		x: snap(at.x),
		y: snap(at.y),
		config: defaultsOf(comp)
	};
	return { doc: { ...doc, nodes: [...doc.nodes, node] }, id };
}

export function removeNode(doc: FlowDocument, id: string): FlowDocument {
	return {
		...doc,
		nodes: doc.nodes.filter((n) => n.id !== id),
		edges: doc.edges.filter((e) => e.from !== id && e.to !== id)
	};
}

export function moveNode(doc: FlowDocument, id: string, x: number, y: number): FlowDocument {
	return { ...doc, nodes: doc.nodes.map((n) => (n.id === id ? { ...n, x: snap(x), y: snap(y) } : n)) };
}

export function updateNode(
	doc: FlowDocument,
	id: string,
	change: Partial<Pick<FlowNode, 'label' | 'config'>>
): FlowDocument {
	return { ...doc, nodes: doc.nodes.map((n) => (n.id === id ? { ...n, ...change } : n)) };
}

/** Connects a port to a node; an earlier edge of the port goes. to '' only takes the edge away. */
export function connect(doc: FlowDocument, from: string, port: string, to: string): FlowDocument {
	const edges = doc.edges.filter((e) => !(e.from === from && e.port === port));
	if (to) edges.push({ from, port, to });
	return { ...doc, edges };
}

/** Takes away edges from ports a node no longer has (a key or a branch that went) */
export function pruneEdges(doc: FlowDocument, cat: Catalogue | null): FlowDocument {
	const ports = new Map(doc.nodes.map((n) => [n.id, new Set(portsOf(n, cat))]));
	const edges = doc.edges.filter((e) => ports.get(e.from)?.has(e.port));
	return edges.length === doc.edges.length ? doc : { ...doc, edges };
}

export function targetOf(doc: FlowDocument, from: string, port: string): string {
	return doc.edges.find((e) => e.from === from && e.port === port)?.to ?? '';
}

/** The start node's id, or '' */
export function startOf(doc: FlowDocument): string {
	return doc.nodes.find((n) => n.type === 'start')?.id ?? '';
}

export type Direction = 'up' | 'down' | 'left' | 'right';

/** The node the arrow keys move to from a node: the nearest one in that direction */
export function nearest(doc: FlowDocument, from: string, dir: Direction): string {
	const a = doc.nodes.find((n) => n.id === from);
	if (!a) return doc.nodes[0]?.id ?? '';
	let best = '';
	let bestScore = Infinity;
	for (const b of doc.nodes) {
		if (b.id === from) continue;
		const dx = b.x - a.x;
		const dy = b.y - a.y;
		const along = dir === 'left' ? -dx : dir === 'right' ? dx : dir === 'up' ? -dy : dy;
		const across = dir === 'left' || dir === 'right' ? Math.abs(dy) : Math.abs(dx);
		if (along <= 0) continue;
		const score = along + across * 2;
		if (score < bestScore) {
			bestScore = score;
			best = b.id;
		}
	}
	return best;
}

/** Where a node's port sits on the canvas */
export function portPoint(node: FlowNode, index: number, count: number): { x: number; y: number } {
	const span = (count - 1) * PORT_GAP;
	const left = node.x + NODE_W / 2 - span / 2;
	return { x: left + index * PORT_GAP, y: node.y + NODE_H };
}

/** The size the canvas needs to show every node, with room around them */
export function bounds(doc: FlowDocument): { width: number; height: number } {
	let w = 0;
	let h = 0;
	for (const n of doc.nodes) {
		w = Math.max(w, n.x + NODE_W);
		h = Math.max(h, n.y + NODE_H);
	}
	return { width: w + 320, height: h + 240 };
}

/** The findings of each node; findings without a node under '' */
export function findingsByNode(findings: readonly Finding[]): Map<string, Finding[]> {
	const out = new Map<string, Finding[]>();
	for (const f of findings) {
		const list = out.get(f.node_id) ?? [];
		list.push(f);
		out.set(f.node_id, list);
	}
	return out;
}

/** The findings of one setting of a node: its own and those of its parts (prompts.0.vars) */
export function findingsOfField(findings: readonly Finding[], nodeId: string, field: string): Finding[] {
	return findings.filter(
		(f) => f.node_id === nodeId && (f.field === field || f.field.startsWith(field + '.'))
	);
}

/** The document as a file to save: indented JSON */
export function exportText(doc: FlowDocument): string {
	return JSON.stringify(doc, null, 2) + '\n';
}

/** A file name for an export: the number and the name, safe for every system */
export function exportName(number: string, name: string): string {
	const safe = name
		.normalize('NFKD')
		.replace(/[^A-Za-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.toLowerCase();
	return `call-flow-${number}${safe ? '-' + safe : ''}.json`;
}

/** Reads an imported file: the document, or null when it is no JSON object of the format */
export function parseImport(text: string): FlowDocument | null {
	let raw: unknown;
	try {
		raw = JSON.parse(text);
	} catch {
		return null;
	}
	if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
	const d = raw as Partial<FlowDocument>;
	if (d.format !== 'neopbx.call_flow' || !Array.isArray(d.nodes) || !Array.isArray(d.edges)) return null;
	return {
		format: 'neopbx.call_flow',
		version: 1,
		time_zone: typeof d.time_zone === 'string' ? d.time_zone : '',
		language: typeof d.language === 'string' ? d.language : '',
		variables: Array.isArray(d.variables) ? d.variables : [],
		nodes: d.nodes,
		edges: d.edges as Edge[],
		limits: d.limits ?? { max_steps: 0, max_seconds: 0, max_requests: 0, max_mails: 0, max_calls: 0 },
		fallback: d.fallback ?? null
	};
}

/** The language key of a component's name */
export const typeKey = (type: string) => `callflows.type.${type}`;

export const CATEGORIES = ['call', 'logic', 'tools', 'phone_system'] as const;
