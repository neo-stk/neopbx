/**
 * The call flow designer's logic without DOM: a node's output ports, new
 * nodes with their component's defaults, small edits that return a new
 * document (so the editor can undo them), and import and export. The rules mirror the server's (callflows.PortsOf); the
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

/**
 * Whether a step's number may come from the caller or another system, so that
 * somebody has to choose what it may reach. A step that calls the caller's own
 * number back needs no choice.
 */
export function asksReach(type: string, config: Config): boolean {
	const number = typeof config.number === 'string' ? config.number : '';
	const names = [...number.matchAll(/\{\{(.*?)\}\}/gs)].map((m) => m[1]?.trim());
	if (type === 'transfer') return config.target === 'number' && names.length > 0;
	return type === 'make_call' && names.some((n) => n !== 'caller.number' && n !== 'caller.original');
}

/** Keeps the choice of what a step may reach only where it is asked for; a new one starts with internal numbers */
export function withReach(type: string, before: Config, after: Config): Config {
	const { reach, ...rest } = after;
	if (!asksReach(type, after)) return rest;
	if (reach || asksReach(type, before)) return after;
	return { ...rest, reach: 'internal' };
}

/** The settings a new node of a component starts with */
export function defaultsOf(comp: Component): Config {
	const cfg: Config = {};
	for (const f of comp.fields ?? []) {
		// Set once the number asks for it (withReach)
		if (f.name === 'reach') continue;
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
	if (comp.type === 'condition') cfg.branches = [{ id: 'yes', label: '', when: '' }];
	return cfg;
}

/** A free id for a new node of a type: menu, menu_2, ... */
export function newNodeId(doc: FlowDocument, type: string): string {
	const taken = new Set(doc.nodes.map((n) => n.id));
	const base = type.replace(/[^a-z0-9_-]/g, '_').slice(0, 30) || 'node';
	if (!taken.has(base)) return base;
	for (let i = 2; ; i++) if (!taken.has(`${base}_${i}`)) return `${base}_${i}`;
}

/** Where a new node is noted down: the document keeps a place for each, which the map does not use */
export function placeFor(doc: FlowDocument, after: string | null): { x: number; y: number } {
	const prev = doc.nodes.find((n) => n.id === after);
	return prev ? { x: prev.x, y: prev.y + 160 } : { x: 40, y: 40 };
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
		x: at.x,
		y: at.y,
		config: defaultsOf(comp)
	};
	return { doc: { ...doc, nodes: [...doc.nodes, node] }, id };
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

const BARE_STEP: FlowNode = { id: '', type: '', label: '', x: 0, y: 0, config: {} };
const NO_LIMITS = { max_steps: 0, max_seconds: 0, max_requests: 0, max_mails: 0, max_calls: 0 };

/**
 * Reads an imported file: the document, or null when it is no JSON object of the format. What the server takes
 * as left out (a step's label, place and settings) gets its empty value.
 */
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
	const objects = (list: readonly unknown[]) =>
		list.every((x) => !!x && typeof x === 'object' && !Array.isArray(x));
	if (!objects(d.nodes) || !objects(d.edges)) return null;
	return {
		format: 'neopbx.call_flow',
		version: 1,
		time_zone: typeof d.time_zone === 'string' ? d.time_zone : '',
		language: typeof d.language === 'string' ? d.language : '',
		variables: Array.isArray(d.variables) ? d.variables : [],
		nodes: d.nodes.map((n: Partial<FlowNode>) => ({ ...BARE_STEP, ...n, config: n.config ?? {} })),
		edges: d.edges as Edge[],
		limits: { ...NO_LIMITS, ...d.limits },
		fallback: d.fallback ?? null
	};
}
