/**
 * The flow as a list, read from top to bottom: the same shape the map
 * draws (lanes.ts) as rows. A step with one way on is followed by the next
 * step at the same depth; each way of a step whose ways part heads a branch
 * with its own steps under it, and a step where ways meet again comes after
 * the branches, where a reader goes on. Ways that lead to it, back or into
 * another part say "go on at".
 */
import type { FlowNode } from '#lib/api/callflows.ts';
import type { Lane, Shape } from './lanes.ts';

export type Row =
	/** next: the step's one line on, when it has one */
	| { kind: 'step'; key: string; depth: number; node: FlowNode; next: Lane | null; meets: boolean }
	| { kind: 'branch'; key: string; depth: number; node: FlowNode; lane: Lane }
	| { kind: 'jump'; key: string; depth: number; lane: Lane }
	| { kind: 'open'; key: string; depth: number; lane: Lane }
	| { kind: 'unreached'; key: string; depth: number };

/** The ways of the steps that hand the call over: each says when it is taken, also the only one */
const HANDED_OVER = new Set([
	'after_call',
	'no_answer',
	'unavailable',
	'not_allowed',
	'ended',
	'time_up',
	'declined',
	'sent_on'
]);

/** A lone way that needs no heading */
export const isPlain = (lanes: readonly Lane[]): boolean =>
	lanes.length === 1 && !HANDED_OVER.has(lanes[0]?.ports[0] ?? '');

export function listRows(shape: Shape): Row[] {
	const rows: Row[] = [];
	const follow = (lane: Lane, depth: number) => {
		if (lane.kind === 'child') step(lane.to, depth, false);
		else if (lane.kind === 'open') rows.push({ kind: 'open', key: `open:${lane.key}`, depth, lane });
		else rows.push({ kind: 'jump', key: `jump:${lane.key}`, depth, lane });
	};
	const step = (id: string, depth: number, meets: boolean) => {
		const node = shape.nodes.get(id);
		if (!node) return;
		const lanes = shape.lanes.get(id) ?? [];
		const plain = isPlain(lanes);
		rows.push({
			kind: 'step',
			key: `step:${id}`,
			depth,
			node,
			next: plain ? (lanes[0] ?? null) : null,
			meets
		});
		if (plain && lanes[0]) follow(lanes[0], depth);
		else
			for (const lane of lanes) {
				rows.push({ kind: 'branch', key: `branch:${lane.key}`, depth: depth + 1, node, lane });
				follow(lane, depth + 2);
			}
		for (const row of shape.joins.get(id) ?? []) for (const to of row) step(to, depth, true);
	};
	shape.roots.forEach((root, i) => {
		const lost = i > 0 || shape.nodes.get(root)?.type !== 'start';
		if (lost && !rows.some((r) => r.kind === 'unreached'))
			rows.push({ kind: 'unreached', key: 'unreached', depth: 0 });
		step(root, lost ? 1 : 0, false);
	});
	return rows;
}

/** The rows a person sees with some branches folded: a folded branch row stays, the rows under it go */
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
	const out: string[] = [];
	let depth = rows[at]?.depth ?? 0;
	for (let i = at - 1; i >= 0 && depth > 0; i--) {
		const r = rows[i];
		if (r && r.depth < depth) {
			if (r.kind === 'branch') out.unshift(r.key);
			depth = r.depth;
		}
	}
	return out;
}
