/**
 * Steps a person placed by hand. layout.ts gives every step its own place;
 * what is kept here is only how far a step stands from it, so a flow goes
 * on being tidy around the steps that were moved: what hangs under a step
 * comes along, and a step added above moves all of them.
 *
 * It is the step's `offset` in the document, which only a step placed by hand
 * has. Its x and y are the place on a former canvas and mean nothing here.
 *
 * Plain functions; no DOM.
 */
import type { FlowDocument, FlowNode } from '#lib/api/callflows.ts';
import type { Lane, Shape } from './lanes.ts';
import { END_H, END_W, STEP_H, STEP_W, type MapLayout, type StepBox, type Wire } from './layout.ts';

/** The server takes no more in each direction (MaxOffset) */
const FAR = 100_000;

export interface Offset {
	x: number;
	y: number;
}
type Point = [number, number];

const NONE: Offset = { x: 0, y: 0 };
const same = (a: Offset, b: Offset) => a.x === b.x && a.y === b.y;

/** How far each step that was placed by hand stands from its own place */
export const offsetsOf = (doc: FlowDocument): Map<string, Offset> =>
	new Map(doc.nodes.flatMap((n) => (n.offset ? [[n.id, n.offset] as const] : [])));

/** A step at its own place */
export function atHome(n: FlowNode): FlowNode {
	if (!n.offset) return n;
	const { offset: _, ...rest } = n;
	return rest;
}

const within = (v: number) => Math.round(Math.max(-FAR, Math.min(FAR, v)));

/** An offset the server takes */
export const clamped = (by: Offset): Offset => ({ x: within(by.x), y: within(by.y) });

/** Puts a step so far from its own place; null puts it back */
export function placeBy(doc: FlowDocument, id: string, by: Offset | null): FlowDocument {
	const node = doc.nodes.find((n) => n.id === id);
	const offset = by && clamped(by);
	const hand = !!offset && !same(offset, NONE);
	if (!node || (!hand && !node.offset)) return doc;
	const next = hand ? { ...node, offset } : atHome(node);
	return { ...doc, nodes: doc.nodes.map((n) => (n === node ? next : n)) };
}

/** Puts every step back to its own place */
export const tidy = (doc: FlowDocument): FlowDocument => ({
	...doc,
	nodes: doc.nodes.map(atHome)
});

/** The step each step hangs under on the map */
export function hangsUnder(shape: Shape): Map<string, string> {
	const out = new Map<string, string>();
	for (const [id, lanes] of shape.lanes) for (const l of lanes) if (l.kind === 'child') out.set(l.to, id);
	for (const [id, rows] of shape.joins) for (const to of rows.flat()) out.set(to, id);
	return out;
}

/** A step and all that hangs under it: what comes along when it is placed */
export function comesAlong(shape: Shape, id: string): Set<string> {
	const under = new Map<string, string[]>();
	for (const [to, from] of hangsUnder(shape)) under.set(from, [...(under.get(from) ?? []), to]);
	// A set goes on over what is added to it while it is read
	const out = new Set([id]);
	for (const at of out) for (const to of under.get(at) ?? []) out.add(to);
	return out;
}

/** Room a line keeps to a step before it turns */
const LEAD = 20;

/** A line that leaves downwards and arrives from above, wherever the two points are */
function route(a: Point, b: Point): Point[] {
	if (a[0] === b[0] && b[1] >= a[1]) return [a, b];
	if (b[1] - a[1] >= 2 * LEAD) {
		const y = Math.round((a[1] + b[1]) / 2);
		return [a, [a[0], y], [b[0], y], b];
	}
	// The step stands beside or above: around it
	const x =
		Math.abs(a[0] - b[0]) > STEP_W + 2 * LEAD
			? Math.round((a[0] + b[0]) / 2)
			: Math.max(a[0], b[0]) + STEP_W / 2 + LEAD;
	const [down, up] = [a[1] + LEAD, b[1] - LEAD];
	return [a, [a[0], down], [x, down], [x, up], [b[0], up], b];
}

/** Where ways meet above a step, and the + of a line, as layout.ts has them */
const MEET = 44;
const PAST_PLUS = 18;

/** The map with the steps that were placed by hand where the person put them */
export function arrange(map: MapLayout, shape: Shape, by: ReadonlyMap<string, Offset>): MapLayout {
	if (![...by.keys()].some((id) => shape.nodes.has(id))) return map;
	const above = hangsUnder(shape);
	const done = new Map<string, Offset>();
	const total = (id: string): Offset => {
		const known = done.get(id);
		if (known) return known;
		const up = above.get(id);
		const o = up === undefined ? NONE : total(up);
		const own = by.get(id) ?? NONE;
		const sum = { x: o.x + own.x, y: o.y + own.y };
		done.set(id, sum);
		return sum;
	};
	const put = <T extends { x: number; y: number }>(o: T, id: string): T => {
		const by = total(id);
		return { ...o, x: o.x + by.x, y: o.y + by.y };
	};
	const shift = ([x, y]: Point, by: Offset): Point => [x + by.x, y + by.y];

	const steps: StepBox[] = map.steps.map((s) => put(s, s.id));
	const at = new Map(steps.map((s) => [s.id, s]));
	const spotAt = new Map(map.spots.map((s) => [s.key, s]));

	/** The steps whose lines keep their form: all that lead to it moved with it */
	const whole = new Map<string, boolean>();
	const together = (to: string): boolean => {
		let is = whole.get(to);
		if (is === undefined) {
			is = (shape.into.get(to) ?? []).every(
				(l) => l.kind === 'back' || l.kind === 'jump' || same(total(l.from), total(to))
			);
			whole.set(to, is);
		}
		return is;
	};

	const wires: Wire[] = [];
	/** The way of each line to a step where ways meet, from its step on */
	const parts = new Map<string, { lane: Lane; points: Point[] }>();
	for (const w of map.wires) {
		const lane = w.lanes[0] as Lane;
		const o = total(lane.from);
		if (w.key.startsWith('wire:')) {
			const points = w.points.map((p) => shift(p, o));
			const to = lane.kind === 'child' ? at.get(lane.to) : undefined;
			const last = points.at(-1) as Point;
			const plus = spotAt.get(`add:${lane.key}`);
			if (to && plus && !same(o, total(lane.to)))
				points.splice(-1, 1, ...route([last[0], plus.y + o.y + PAST_PLUS], [to.x + STEP_W / 2, to.y]));
			wires.push({ ...w, points });
		} else if (together(lane.to)) wires.push({ ...w, points: w.points.map((p) => shift(p, o)) });
		else if (w.key.startsWith('way:'))
			for (const l of w.lanes) {
				const part = parts.get(l.key);
				const points = w.points.map((p) => shift(p, total(l.from)));
				if (part) part.points.push(...points.slice(1));
				else parts.set(l.key, { lane: l, points });
			}
	}
	for (const [key, { lane, points }] of parts) {
		const to = at.get(lane.to);
		if (!to) continue;
		const end: Point = [to.x + STEP_W / 2, to.y];
		// The last turn led to the step's own place: from there on it goes where the step is now
		const turned = points.length > 2 && points.at(-1)?.[1] === points.at(-2)?.[1];
		const kept = points.slice(0, turned ? -2 : -1);
		const from = kept.at(-1) as Point;
		const meet = end[1] - MEET;
		wires.push({
			key: `lane:${key}`,
			points: [
				...kept.slice(0, -1),
				...(meet >= from[1]
					? ([from, [from[0], meet], [end[0], meet], end] as Point[]).filter(
							(p, i, all) => !i || p[0] !== all[i - 1]?.[0] || p[1] !== all[i - 1]?.[1]
						)
					: route(from, end))
			],
			lanes: [lane],
			arrow: true
		});
	}

	const ends = map.ends.map((e) => put(e, e.lane.from));
	const boxes = [
		...steps.map((s) => [s.x, s.y, s.x + STEP_W, s.y + STEP_H] as const),
		...ends.map((e) => [e.x, e.y, e.x + END_W, e.y + END_H] as const),
		...wires.flatMap((w) => w.points.map(([x, y]) => [x, y, x, y] as const))
	];
	const x = Math.min(...boxes.map((b) => b[0]));
	const y = Math.min(...boxes.map((b) => b[1]));
	return {
		...map,
		bounds: {
			x,
			y,
			w: Math.max(...boxes.map((b) => b[2])) - x,
			h: Math.max(...boxes.map((b) => b[3])) - y
		},
		steps,
		ends,
		spots: map.spots.map((s) => put(s, s.key.startsWith('before:') ? s.to : (s.ways[0]?.from ?? ''))),
		labels: map.labels.map((l) => put(l, l.lane.from)),
		wires
	};
}
