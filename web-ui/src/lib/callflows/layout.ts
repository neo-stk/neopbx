/**
 * Where everything stands on the map, worked out from the flow alone: top
 * to bottom, the ways of a step side by side in its order, a step where
 * ways meet again under the step they parted at. Nothing overlaps and no
 * line runs through a step, by construction:
 *
 * A step with all that hangs under it is a block. Its ways stand in columns
 * of their own; a line that leaves a block goes straight down in space the
 * block keeps free for it. Below the columns come the steps where ways
 * meet, in rows: lines change their column only in the free channel above
 * a row, and a line that only passes a row gets a column of its own there.
 * Lines to the same step become one on the way.
 *
 * A way back to an earlier step and a way into another part end in a small
 * mark that names the step instead of a line across the map.
 *
 * placed.ts then moves the steps a person placed by hand.
 *
 * Plain numbers in map units; no DOM.
 */
import { waysOf, type Lane, type Shape, type Way } from './lanes.ts';
import { isPlain } from './list.ts';

export const STEP_W = 248;
export const STEP_H = 72;
/** The mark at the end of a way that leads nowhere, back or to another part */
export const END_W = 200;
export const END_H = 36;
const GAP_X = 36;
const PASS_W = 28;
/** Below a step with one way on: the + and the room to the next step */
const NEXT = 60;
/** Below a step with several: the line across, the words, the + */
const BUS = 20;
const LABEL = 44;
const PLUS = 74;
const FAN = 104;
const TRACK = 16;

export interface StepBox {
	id: string;
	x: number;
	y: number;
}

export interface EndBox {
	key: string;
	kind: 'open' | 'back' | 'jump';
	lane: Lane;
	x: number;
	y: number;
}

/** The + of one line, or of the line several ways share above the step where they meet */
export interface Spot {
	key: string;
	ways: Way[];
	to: string;
	x: number;
	y: number;
}

export interface Label {
	lane: Lane;
	x: number;
	y: number;
	/** The room the words have before the next lane's */
	w: number;
}

export interface Wire {
	key: string;
	points: [number, number][];
	lanes: Lane[];
	/** Ends at a step */
	arrow: boolean;
}

export interface MapLayout {
	width: number;
	height: number;
	/** What the map takes up: more than width and height when steps were placed by hand */
	bounds: { x: number; y: number; w: number; h: number };
	steps: StepBox[];
	ends: EndBox[];
	spots: Spot[];
	labels: Label[];
	wires: Wire[];
	/** Where the steps no call reaches begin; null when every step is reached */
	unreached: { x: number; y: number } | null;
}

interface Exit {
	x: number;
	y: number;
	to: string;
	lanes: Lane[];
}

interface Block {
	/** From the entry's x: how far the block reaches to each side */
	left: number;
	right: number;
	h: number;
	steps: StepBox[];
	ends: EndBox[];
	spots: Spot[];
	labels: Label[];
	wires: Wire[];
	exits: Exit[];
}

const empty = (): Block => ({
	left: 0,
	right: 0,
	h: 0,
	steps: [],
	ends: [],
	spots: [],
	labels: [],
	wires: [],
	exits: []
});

/** Puts a block into another at an offset */
function add(into: Block, b: Block, dx: number, dy: number): void {
	const at = <T extends { x: number; y: number }>(o: T): T => ({ ...o, x: o.x + dx, y: o.y + dy });
	into.steps.push(...b.steps.map(at));
	into.ends.push(...b.ends.map(at));
	into.spots.push(...b.spots.map(at));
	into.labels.push(...b.labels.map(at));
	for (const w of b.wires)
		into.wires.push({ ...w, points: w.points.map(([x, y]): [number, number] => [x + dx, y + dy]) });
	into.left = Math.max(into.left, b.left - dx);
	into.right = Math.max(into.right, b.right + dx);
}

interface Item {
	/** Where it would like to stand */
	want: number;
	left: number;
	right: number;
	x: number;
}

/**
 * Places items side by side as near to where they want to stand as the
 * others let them, keeping their order: items that push each other move
 * as one group to the middle of what they want.
 */
function spread(items: Item[], gap: number): void {
	const groups: { items: Item[]; offsets: number[]; x: number }[] = [];
	for (const it of items) {
		groups.push({ items: [it], offsets: [0], x: it.want });
		for (;;) {
			const b = groups[groups.length - 1];
			const a = groups[groups.length - 2];
			if (!a || !b) break;
			const lastItem = a.items[a.items.length - 1] as Item;
			const lastAt = a.x + (a.offsets[a.offsets.length - 1] ?? 0);
			const first = b.items[0] as Item;
			const need = lastAt + lastItem.right + gap + first.left;
			if (b.x >= need) break;
			const base = (a.offsets[a.offsets.length - 1] ?? 0) + lastItem.right + gap + first.left;
			a.items.push(...b.items);
			a.offsets.push(...b.offsets.map((o) => o + base));
			a.x = a.items.reduce((s, x, i) => s + x.want - (a.offsets[i] ?? 0), 0) / a.items.length;
			groups.pop();
		}
	}
	for (const g of groups) g.items.forEach((it, i) => (it.x = Math.round(g.x + (g.offsets[i] ?? 0))));
}

interface Net {
	from: number[];
	to: number;
	track: number;
}

/**
 * Gives each line that changes its column in a channel a height of its
 * own, so two lines never lie on each other: a line that leaves a column
 * downwards is above one that arrives in it.
 */
function tracks(nets: Net[]): number {
	const moving = nets.filter((n) => n.from.some((x) => x !== n.to));
	const span = (n: Net) => [Math.min(n.to, ...n.from), Math.max(n.to, ...n.from)] as const;
	const waits = new Map<Net, Set<Net>>(
		moving.map((n) => [
			n,
			new Set(moving.filter((m) => m !== n && m.from.some((x) => Math.abs(x - n.to) < 2)))
		])
	);
	const left = new Set(moving);
	let track = 0;
	while (left.size) {
		let ready = [...left].filter((n) => ![...(waits.get(n) ?? [])].some((m) => left.has(m)));
		// Two lines that change places: one of them goes first all the same
		if (!ready.length) ready = [[...left][0] as Net];
		ready.sort((a, b) => span(a)[0] - span(b)[0]);
		let end = -Infinity;
		for (const n of ready) {
			const [a, b] = span(n);
			if (a <= end + 8) continue;
			n.track = track;
			end = b;
			left.delete(n);
		}
		track++;
	}
	return track;
}

const middle = (xs: number[]): number => {
	const s = [...xs].sort((a, b) => a - b);
	const m = s.length >> 1;
	return s.length % 2 ? (s[m] ?? 0) : ((s[m - 1] ?? 0) + (s[m] ?? 0)) / 2;
};

/**
 * The place nearest to where something would like to stand that leaves a
 * line straight: a turn of a few units looks like a fault in the line
 */
const STRAIGHT = 40;
function straight(want: number, xs: readonly number[]): number {
	const near = xs.reduce((a, x) => (Math.abs(x - want) < Math.abs(a - want) ? x : a), Infinity);
	return Math.abs(near - want) < STRAIGHT ? near : want;
}

/** labelWidth: how wide a lane's words are on the map */
export function layoutOf(shape: Shape, labelWidth: (lane: Lane) => number): MapLayout {
	const endBlock = (lane: Lane): Block => {
		const b = empty();
		b.left = b.right = END_W / 2;
		b.h = END_H;
		b.ends.push({ key: `end:${lane.key}`, kind: lane.kind as EndBox['kind'], lane, x: -END_W / 2, y: 0 });
		return b;
	};

	const isExit = (l: Lane) => l.kind === 'join';
	const spot = (lane: Lane, x: number, y: number): Spot => ({
		key: `add:${lane.key}`,
		ways: waysOf(lane),
		to: lane.to,
		x,
		y
	});

	const block = (id: string): Block => {
		const b = empty();
		b.left = b.right = STEP_W / 2;
		b.steps.push({ id, x: -STEP_W / 2, y: 0 });
		const lanes = shape.lanes.get(id) ?? [];
		b.h = STEP_H;
		let pending: Exit[] = [];

		const plain = isPlain(lanes);
		const [only] = lanes;
		if (only && plain) {
			if (only.kind !== 'open') b.spots.push(spot(only, 0, STEP_H + 26));
			if (isExit(only)) {
				pending.push({ x: 0, y: STEP_H, to: only.to, lanes: [only] });
				b.h = STEP_H + 46;
			} else {
				const under = only.kind === 'child' ? block(only.to) : endBlock(only);
				const y = STEP_H + (only.kind === 'open' ? 28 : NEXT);
				add(b, under, 0, y);
				b.wires.push({
					key: `wire:${only.key}`,
					points: [
						[0, STEP_H],
						[0, y]
					],
					lanes: [only],
					arrow: only.kind === 'child'
				});
				b.h = y + under.h;
				pending = under.exits.map((e) => ({ ...e, y: e.y + y }));
			}
		} else if (lanes.length) {
			const top = STEP_H + FAN;
			const cols = lanes.map((lane) => {
				const words = Math.max(labelWidth(lane), PASS_W) / 2;
				const under = isExit(lane) ? null : lane.kind === 'child' ? block(lane.to) : endBlock(lane);
				return {
					lane,
					under,
					words,
					left: Math.max(words, under?.left ?? 0),
					right: Math.max(words, under?.right ?? 0),
					x: 0
				};
			});
			let x = 0;
			cols.forEach((c, i) => {
				const prev = cols[i - 1];
				x += prev ? prev.right + GAP_X + c.left : 0;
				c.x = x;
			});
			const shift = straight(
				Math.round(((cols[0]?.x ?? 0) + (cols[cols.length - 1]?.x ?? 0)) / 2),
				cols.map((c) => c.x)
			);
			for (const c of cols) {
				c.x -= shift;
				b.left = Math.max(b.left, c.left - c.x);
				b.right = Math.max(b.right, c.right + c.x);
				b.labels.push({ lane: c.lane, x: c.x, y: STEP_H + LABEL, w: c.left + c.right });
				if (c.lane.kind !== 'open') b.spots.push(spot(c.lane, c.x, STEP_H + PLUS));
				const fan: [number, number][] = [
					[0, STEP_H],
					[0, STEP_H + BUS],
					[c.x, STEP_H + BUS]
				];
				if (c.under) {
					add(b, c.under, c.x, top);
					b.h = Math.max(b.h, top + c.under.h);
					pending.push(...c.under.exits.map((e) => ({ ...e, x: e.x + c.x, y: e.y + top })));
					b.wires.push({
						key: `wire:${c.lane.key}`,
						points: [...fan, [c.x, top]],
						lanes: [c.lane],
						arrow: c.lane.kind === 'child'
					});
				} else {
					b.wires.push({
						key: `wire:${c.lane.key}`,
						points: [...fan, [c.x, top - 12]],
						lanes: [c.lane],
						arrow: false
					});
					pending.push({ x: c.x, y: top - 12, to: c.lane.to, lanes: [c.lane] });
					b.h = Math.max(b.h, top - 12);
				}
			}
		}

		for (const [level, row] of (shape.joins.get(id) ?? []).entries()) {
			// What stands in this row: the steps where ways meet, and the lines that only pass it
			const groups = new Map<string, Exit[]>();
			for (const e of pending) groups.set(e.to, [...(groups.get(e.to) ?? []), e]);
			const items = [...groups].map(([to, exits]) => {
				const under = row.includes(to) ? block(to) : null;
				return {
					to,
					exits,
					under,
					want: straight(
						middle(exits.map((e) => e.x)),
						exits.map((e) => e.x)
					),
					left: under?.left ?? PASS_W / 2,
					right: under?.right ?? PASS_W / 2,
					x: 0
				};
			});
			items.sort((a, c) => a.want - c.want);
			spread(items, GAP_X);
			const nets = items.map((it) => ({ from: it.exits.map((e) => e.x), to: it.x, track: -1 }));
			const channel = b.h + 12;
			const below = channel + Math.max(1, tracks(nets)) * TRACK;
			const top = below + 44;
			pending = [];
			let bottom = top;
			items.forEach((it, i) => {
				const net = nets[i] as Net;
				const y = net.track < 0 ? below : channel + net.track * TRACK;
				const lanesHere = it.exits.flatMap((e) => e.lanes);
				for (const e of it.exits) {
					b.wires.push({
						key: `way:${id}:${level}:${e.lanes.map((l) => l.key).join('+')}`,
						points:
							e.x === it.x
								? [
										[e.x, e.y],
										[e.x, y]
									]
								: [
										[e.x, e.y],
										[e.x, y],
										[it.x, y]
									],
						lanes: e.lanes,
						arrow: false
					});
				}
				b.left = Math.max(b.left, it.left - it.x);
				b.right = Math.max(b.right, it.right + it.x);
				if (!it.under) {
					pending.push({ x: it.x, y, to: it.to, lanes: lanesHere });
					return;
				}
				b.wires.push({
					key: `into:${it.to}`,
					points: [
						[it.x, y],
						[it.x, top]
					],
					lanes: lanesHere,
					arrow: true
				});
				b.spots.push({
					key: `before:${it.to}`,
					ways: lanesHere.flatMap(waysOf),
					to: it.to,
					x: it.x,
					y: below + 18
				});
				add(b, it.under, it.x, top);
				bottom = Math.max(bottom, top + it.under.h);
				pending.push(...it.under.exits.map((e) => ({ ...e, x: e.x + it.x, y: e.y + top })));
			});
			b.h = bottom;
		}
		b.exits = pending;
		for (const e of pending) {
			b.left = Math.max(b.left, PASS_W / 2 - e.x);
			b.right = Math.max(b.right, PASS_W / 2 + e.x);
		}
		return b;
	};

	const all = empty();
	let x = 0;
	let unreached: MapLayout['unreached'] = null;
	const start = shape.roots[0];
	const hasStart = !!start && shape.nodes.get(start)?.type === 'start';
	shape.roots.forEach((root, i) => {
		const b = block(root);
		const lost = !hasStart || i > 0;
		if (lost && !unreached) {
			if (i > 0) x += GAP_X;
			unreached = { x, y: 0 };
		}
		add(all, b, x + b.left, lost ? 40 : 0);
		all.h = Math.max(all.h, b.h + (lost ? 40 : 0));
		x += b.left + b.right + GAP_X * 2;
	});
	return {
		width: Math.max(0, x - GAP_X * 2),
		height: all.h,
		bounds: { x: 0, y: 0, w: Math.max(0, x - GAP_X * 2), h: all.h },
		steps: all.steps,
		ends: all.ends,
		spots: all.spots,
		labels: all.labels,
		wires: all.wires,
		unreached
	};
}
