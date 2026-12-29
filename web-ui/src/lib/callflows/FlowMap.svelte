<!--
  The flow as a map (docs/flow-designer.md). layout.ts says where everything
  stands, placed.ts what a person moved from there. In the DOM the map is the flow's list
  (list.ts) in reading order, so a screen reader hears the same as in the
  list view; the lines are drawn for the eye.

  Looking around: the wheel or a pinch zooms, a drag on the background or a
  finger moves the map, the buttons zoom and fit.
  Editing: a click on a step opens its settings, a + opens the step picker,
  a step dragged onto a + goes on that line and anywhere else stays where it
  is dropped, a line dragged onto a step goes on there, a right-click opens
  the step's menu. A step from the sidebar is dropped the same way.
  Keyboard: one tab stop; arrows go to the nearest step or +, Shift with an
  arrow places a step by hand, Enter opens, and the keys of keys.ts. While something waits for a place (Move, Paste),
  the + it can go to are marked and Enter puts it there.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { stepIcon } from './icons.ts';
	import type { Designer, Placing } from './designer.svelte.ts';
	import { stepKey } from './keys.ts';
	import { waysOf, type Lane, type Way } from './lanes.ts';
	import { END_H, END_W, STEP_H, STEP_W, type Spot, type Wire } from './layout.ts';
	import type { Row } from './list.ts';
	import { comesAlong } from './placed.ts';
	import { saysLine } from './sentence.ts';

	interface Props {
		d: Designer;
		/** Opens a step's menu at a point, or at an element */
		onmenu: (id: string, anchor: HTMLElement, at: { x: number; y: number } | null) => void;
	}

	let { d, onmenu }: Props = $props();

	/** The whole flow in sight, for the page's key */
	export const showAll = () => {
		fitted = false;
		fit(true, true);
	};

	/** The smallest zoom a flow opens at, so its words stay readable */
	const READABLE = 0.8;
	const MIN = 0.05;
	const MAX = 2;
	const EDGE = 32;

	let box = $state<HTMLElement | null>(null);
	let world = $state<HTMLElement | null>(null);
	let view = $state.raw({ x: 0, y: 0, k: 1 });
	let size = $state.raw({ w: 0, h: 0 });
	let rtl = $state(false);
	/** Nobody has moved the map yet: it stays fitted */
	let fitted = true;
	let glide = $state(false);
	let gesture = $state(false);
	let cursor = $state('');
	/** What is under the pointer while something is dragged: a + or a step, and where the pointer is */
	let drag = $state.raw<{ x: number; y: number; over: string } | null>(null);

	const layout = $derived(d.layout);
	const steps = $derived(new Map(layout.steps.map((s) => [s.id, s])));
	/**
	 * Where each + and open end stood as a step was taken. What hangs under the step comes along
	 * while it is dragged; the places among it where the step may go stay, or the pointer would
	 * push them ahead of it
	 */
	let homes = $state.raw<ReadonlyMap<string, { x: number; y: number }> | null>(null);
	const kept = <T extends { key: string; x: number; y: number }>(place: T, ways: readonly Way[]): T => {
		const home = homes?.get(place.key);
		return home && d.fits(ways) ? { ...place, x: home.x, y: home.y } : place;
	};
	const allSpots = $derived(layout.spots.map((s) => kept(s, s.ways)));
	const allEnds = $derived(layout.ends.map((e) => (e.kind === 'open' ? kept(e, waysOf(e.lane)) : e)));
	const ends = $derived(new Map(allEnds.map((e) => [e.lane.key, e])));
	const labels = $derived(new Map(layout.labels.map((l) => [l.lane.key, l])));
	const spots = $derived(new Map(allSpots.map((s) => [s.key, s])));
	/** From the layout's x to the screen's side: mirrored where people read from the right */
	const fx = (x: number, w = 0) => (rtl ? layout.width - x - w : x);
	const bounds = $derived(layout.bounds);
	const at = (x: number, y: number, w = 0) => `transform:translate(${fx(x, w)}px,${y}px)`;

	/** Everything the keyboard reaches, with its middle */
	const stops = $derived([
		...layout.steps.map((s) => ({ key: `step:${s.id}`, x: s.x + STEP_W / 2, y: s.y + STEP_H / 2 })),
		...allEnds.map((e) => ({ key: e.key, x: e.x + END_W / 2, y: e.y + END_H / 2 })),
		...(d.readonly ? [] : allSpots.map((s) => ({ key: s.key, x: s.x, y: s.y })))
	]);
	const tab = $derived(stops.some((s) => s.key === cursor) ? cursor : (stops[0]?.key ?? ''));

	const clamp = (k: number) => Math.min(MAX, Math.max(MIN, k));
	const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

	function move(next: { x: number; y: number; k: number }, smooth = false) {
		glide = smooth && !calm();
		view = next;
	}

	/** The whole flow, or its start at a zoom one can read */
	function fit(whole = false, smooth = false) {
		if (!size.w || !layout.width) return;
		const k = Math.min(1, (size.w - 2 * EDGE) / bounds.w, (size.h - 2 * EDGE) / bounds.h);
		const z = clamp(whole ? k : Math.max(READABLE, k));
		const first = layout.steps[0];
		const middle = first ? fx(first.x, STEP_W) + STEP_W / 2 : 0;
		const wide = bounds.w * z;
		const high = bounds.h * z;
		move(
			{
				k: z,
				x: wide <= size.w ? (size.w - wide) / 2 - fx(bounds.x, bounds.w) * z : size.w / 2 - middle * z,
				y:
					(layout.steps.length > 1 && high <= size.h ? Math.max(EDGE, (size.h - high) / 4) : EDGE) -
					bounds.y * z
			},
			smooth
		);
	}

	function zoom(factor: number, px = size.w / 2, py = size.h / 2, smooth = false) {
		fitted = false;
		const k = clamp(view.k * factor);
		const r = k / view.k;
		move({ k, x: px - (px - view.x) * r, y: py - (py - view.y) * r }, smooth);
	}

	/** Moves the map just as far as a place needs to be in sight */
	function reveal(x: number, y: number, w: number, h: number) {
		const pad = 24;
		const left = fx(x, w) * view.k + view.x;
		const top = y * view.k + view.y;
		const by = (a: number, len: number, room: number) =>
			a < pad || len + 2 * pad > room ? pad - a : a + len > room - pad ? room - pad - a - len : 0;
		const dx = by(left, w * view.k, size.w);
		const dy = by(top, h * view.k, size.h);
		if (dx || dy) {
			fitted = false;
			move({ ...view, x: view.x + dx, y: view.y + dy }, true);
		}
	}

	function revealKey(key: string) {
		const s = steps.get(key.slice(5));
		if (key.startsWith('step:') && s) return reveal(s.x, s.y, STEP_W, STEP_H);
		const stop = stops.find((x) => x.key === key);
		if (stop) reveal(stop.x - 40, stop.y - 24, 80, 48);
	}

	async function focusOn(key: string) {
		cursor = key;
		await tick();
		if (key.startsWith('step:') && !steps.has(key.slice(5))) return;
		world?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`)?.focus({ preventScroll: true });
		revealKey(key);
	}

	$effect(() => {
		const el = box;
		if (!el) return;
		rtl = getComputedStyle(el).direction === 'rtl';
		const seen = new ResizeObserver(() => {
			const first = !size.w;
			size = { w: el.clientWidth, h: el.clientHeight };
			untrack(() => {
				if (first || fitted) fit();
				else if (d.editor.selected) revealKey(`step:${d.editor.selected}`);
			});
		});
		seen.observe(el);
		return () => seen.disconnect();
	});

	// The step a person works on stays where it is on the screen while the
	// flow changes around it
	let was: typeof steps | null = null;
	$effect.pre(() => {
		const now = steps;
		untrack(() => {
			const old = was;
			was = now;
			if (!old || old === now) return;
			const hold = [d.anchor, d.editor.selected, cursor.slice(5), layout.steps[0]?.id].find(
				(id) => id && old.has(id) && now.has(id)
			);
			const a = old.get(hold ?? '');
			const b = now.get(hold ?? '');
			if (fitted && now.size <= 1) return;
			if (a && b) {
				const dx = rtl ? layout.width - b.x - (lastWidth - a.x) : b.x - a.x;
				move({ ...view, x: view.x - dx * view.k, y: view.y - (b.y - a.y) * view.k });
				fitted = false;
			}
			lastWidth = layout.width;
		});
	});
	let lastWidth = untrack(() => d.layout.width);

	$effect(() => {
		const f = d.focus;
		if (f) untrack(() => void focusOn(f.key));
	});

	$effect(() => {
		const id = d.editor.selected;
		if (id) void tick().then(() => revealKey(`step:${id}`));
	});

	// The tried call and a search are followed on the map
	$effect(() => {
		const id = d.found || d.at;
		if (id) untrack(() => revealKey(`step:${id}`));
	});

	// What waits for a place: the keyboard goes to the nearest + it can go to
	let placed: Placing | null = null;
	$effect(() => {
		const p = d.placing;
		if (p === placed) return;
		placed = p;
		if (!p || p.kind === 'link' || drag || d.dragging) return;
		untrack(() => {
			const from = stops.find((s) => s.key === cursor) ?? stops[0];
			const near = allSpots
				.filter((s) => d.fits(s.ways))
				.concat([])
				.sort((a, b) => dist(a, from) - dist(b, from))[0];
			const open = allEnds.find((e) => e.kind === 'open' && d.fits(waysOf(e.lane)));
			const key = near?.key ?? open?.key;
			if (key) void focusOn(key);
		});
	});
	const dist = (a: { x: number; y: number }, b?: { x: number; y: number }) =>
		b ? Math.hypot(a.x - b.x, a.y - b.y) : 0;

	/** The nearest stop in a direction */
	function next(dir: string): string {
		const from = stops.find((s) => s.key === tab);
		if (!from) return '';
		let best = '';
		let least = Infinity;
		for (const s of stops) {
			if (s.key === from.key || (d.placing && !target(s.key))) continue;
			const dx = (s.x - from.x) * (rtl ? -1 : 1);
			const dy = s.y - from.y;
			const along = dir === 'ArrowLeft' ? -dx : dir === 'ArrowRight' ? dx : dir === 'ArrowUp' ? -dy : dy;
			const across = Math.abs(dir === 'ArrowLeft' || dir === 'ArrowRight' ? dy : dx);
			if (along < 4) continue;
			const score = along + across * (dir === 'ArrowLeft' || dir === 'ArrowRight' ? 4 : 2);
			if (score < least) {
				least = score;
				best = s.key;
			}
		}
		return best;
	}

	/** The ways of a + or an open end, when what waits for a place fits there */
	function target(key: string): readonly Way[] | null {
		const s = spots.get(key);
		const ways = s ? s.ways : key.startsWith('end:') ? waysOfEnd(key) : null;
		return ways && d.fits(ways) ? ways : null;
	}
	function waysOfEnd(key: string): Way[] | null {
		const e = allEnds.find((x) => x.key === key);
		return e && e.kind === 'open' ? waysOf(e.lane) : null;
	}

	/** How far a key places a step */
	const GRID = 20;
	const ARROWS: Readonly<Record<string, [number, number]>> = {
		ArrowUp: [0, -1],
		ArrowDown: [0, 1],
		ArrowLeft: [-1, 0],
		ArrowRight: [1, 0]
	};

	function onkeydown(e: KeyboardEvent) {
		const el = (e.target as HTMLElement).closest<HTMLElement>('[data-key]');
		if (!el) return;
		const key = el.dataset.key ?? '';
		const arrow = ARROWS[e.key];
		if (arrow && e.shiftKey && key.startsWith('step:') && !d.placing) {
			e.preventDefault();
			const id = key.slice(5);
			const now = d.offsets.get(id) ?? { x: 0, y: 0 };
			const [dx, dy] = arrow;
			d.placeStep(id, { x: now.x + (rtl ? -dx : dx) * GRID, y: now.y + dy * GRID }, `place:${id}`);
			void tick().then(() => revealKey(key));
			return;
		}
		if (
			['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'].includes(e.key) &&
			!e.ctrlKey &&
			!e.metaKey &&
			!e.altKey
		) {
			e.preventDefault();
			const to = next(e.key);
			if (to) void focusOn(to);
			return;
		}
		if (e.key === 'Home') {
			e.preventDefault();
			void focusOn(stops[0]?.key ?? '');
			return;
		}
		if (key.startsWith('step:')) stepKey(d, e, key.slice(5), el, onmenu);
	}

	function onpaste(e: ClipboardEvent) {
		const key = (e.target as HTMLElement).closest<HTMLElement>('[data-key]')?.dataset.key ?? '';
		const frag = d.clipboard(e);
		if (!frag || d.readonly) return;
		const ways = spots.get(key)?.ways ?? waysOfEnd(key);
		e.preventDefault();
		if (ways) d.paste(ways, frag);
		else if (key.startsWith('step:')) d.pasteAfter(key.slice(5), frag);
	}

	function onwheel(e: WheelEvent) {
		e.preventDefault();
		const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? size.h : 1;
		const r = box?.getBoundingClientRect();
		// One notch of a wheel is about a fifth; a trackpad sends small steps
		const by = Math.max(-60, Math.min(60, e.deltaY * unit));
		if (by) zoom(Math.exp(-by * 0.0035), e.clientX - (r?.left ?? 0), e.clientY - (r?.top ?? 0));
	}

	// eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on the page is drawn from it
	const fingers = new Map<number, { x: number; y: number }>();
	let moved = false;
	/** A step or a line is being dragged on the map */
	let carrying = false;
	let grip: { kind: 'pan' } | { kind: 'place'; what: Placing } = { kind: 'pan' };
	let from = { x: 0, y: 0 };
	let creep: ReturnType<typeof setInterval> | undefined;
	/** The step being dragged: where it was taken, how far it stood from its own place, and what comes along */
	let taken: { at: { x: number; y: number }; by: { x: number; y: number }; along: Set<string> } | null = null;
	/** The step the dragged one lines up with */
	let guide = $state.raw<{ x1: number; y1: number; x2: number; y2: number }[]>([]);

	/** Places the dragged step under the pointer; near the middle or the top of another step it lines up */
	function hold(id: string, p: { x: number; y: number }) {
		if (!taken) return;
		const by = { x: taken.by.x + p.x - taken.at.x, y: taken.by.y + p.y - taken.at.y };
		const raw = { ...by };
		const now = steps.get(id);
		if (!now) return;
		const was = d.held ?? taken.by;
		const at = { x: now.x + by.x - was.x, y: now.y + by.y - was.y };
		const near = 8 / Math.min(1, view.k);
		const nearest = (axis: 'x' | 'y') => {
			let best: { id: string; x: number; y: number } | undefined;
			for (const s of layout.steps)
				if (
					!taken?.along.has(s.id) &&
					Math.abs(s[axis] - at[axis]) < near &&
					(!best || Math.abs(s[axis] - at[axis]) < Math.abs(best[axis] - at[axis]))
				)
					best = s;
			return best;
		};
		const col = nearest('x');
		const row = nearest('y');
		if (col) by.x += col.x - at.x;
		if (row) by.y += row.y - at.y;
		// Its own place comes before every other step's
		if (Math.abs(raw.x) < near && Math.abs(raw.y) < near) {
			guide = [];
			d.held = { id, x: 0, y: 0 };
			return;
		}
		const x = col?.x ?? at.x;
		const y = row?.y ?? at.y;
		guide = [
			...(col
				? [{ x1: x + STEP_W / 2, y1: y + STEP_H / 2, x2: x + STEP_W / 2, y2: col.y + STEP_H / 2 }]
				: []),
			...(row ? [{ x1: x + STEP_W / 2, y1: y + STEP_H / 2, x2: row.x + STEP_W / 2, y2: y + STEP_H / 2 }] : [])
		];
		d.held = { id, ...by };
	}

	/** What is dragged is at a point of the map */
	function carry(p: { x: number; y: number }) {
		drag = { ...p, over: over(p) };
		if (grip.kind !== 'place' || grip.what.kind !== 'move') return;
		if (drag.over) {
			// It goes on a line: the map shows where, and the step does not lie over it
			d.held = null;
			guide = [];
		} else hold(grip.what.id, p);
	}

	/** A step dragged in from the sidebar */
	$effect(() => {
		d.dropPlace = {
			over(p) {
				grip = d.placing ? { kind: 'place', what: d.placing } : { kind: 'pan' };
				drag = p && inside(p) ? { ...place(p), over: over(place(p)) } : null;
			},
			drop(p) {
				const what = d.placing;
				const at = place(p);
				const ways = target(over(at));
				drag = null;
				if (what?.kind !== 'new' || !inside(p)) d.placing = null;
				else if (ways) d.place(ways);
				else {
					d.placing = null;
					d.add(what.type, [], at);
				}
			}
		};
		return () => (d.dropPlace = null);
	});
	function inside(p: { x: number; y: number }): boolean {
		const r = box?.getBoundingClientRect();
		return !!r && p.x >= r.left && p.x <= r.right && p.y >= r.top && p.y <= r.bottom;
	}

	function ondown(e: PointerEvent, what: Placing | null = null) {
		// The left button drags steps and lines; the middle one moves the map from anywhere
		if (e.button > 1) return;
		if (e.pointerType === 'touch' || e.button === 1 || d.readonly || d.placing) what = null;
		if (e.button === 1) e.preventDefault();
		fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		if (fingers.size > 1) {
			moved = true;
			return;
		}
		moved = false;
		from = { x: e.clientX, y: e.clientY };
		grip = what ? { kind: 'place', what } : { kind: 'pan' };
		window.addEventListener('pointermove', onmove);
		window.addEventListener('pointerup', onup);
		window.addEventListener('pointercancel', onup);
	}

	/** A pointer's place on the map, in the layout's units */
	function place(p: { x: number; y: number }) {
		const r = box?.getBoundingClientRect() ?? { left: 0, top: 0 };
		return { x: fx((p.x - r.left - view.x) / view.k), y: (p.y - r.top - view.y) / view.k };
	}

	function over(p: { x: number; y: number }): string {
		if (grip.kind !== 'place') return '';
		if (grip.what.kind === 'link') {
			const s = layout.steps.find(
				(b) => p.x >= b.x && p.x <= b.x + STEP_W && p.y >= b.y && p.y <= b.y + STEP_H
			);
			return s && d.shape.nodes.get(s.id)?.type !== 'start' ? `step:${s.id}` : '';
		}
		let best = '';
		// A flow with nothing in it yet has one place for a step, wherever it is dropped
		let least =
			grip.what.kind === 'move' ? 44 : layout.steps.length < 2 ? Infinity : Math.max(110, 70 / view.k);
		for (const s of stops) {
			const away = dist(s, p);
			if (away < least && !s.key.startsWith('step:') && target(s.key)) {
				least = away;
				best = s.key;
			}
		}
		return best;
	}

	function onmove(e: PointerEvent) {
		const last = fingers.get(e.pointerId);
		if (!last) return;
		const now = { x: e.clientX, y: e.clientY };
		if (fingers.size > 1) {
			const [a, b] = [...fingers.values()] as [typeof now, typeof now];
			const other = last === a ? b : a;
			const r = box?.getBoundingClientRect() ?? { left: 0, top: 0 };
			const grown =
				Math.hypot(now.x - other.x, now.y - other.y) /
				Math.max(1, Math.hypot(last.x - other.x, last.y - other.y));
			fingers.set(e.pointerId, now);
			zoom(grown, (now.x + other.x) / 2 - r.left, (now.y + other.y) / 2 - r.top);
			move({ ...view, x: view.x + (now.x - last.x) / 2, y: view.y + (now.y - last.y) / 2 });
			return;
		}
		if (!moved && Math.hypot(now.x - from.x, now.y - from.y) < (e.pointerType === 'touch' ? 10 : 5)) return;
		if (!moved) {
			moved = true;
			if (grip.kind === 'place') {
				carrying = true;
				d.placing = grip.what;
				d.dragging = true;
				if (grip.what.kind === 'move') {
					const id = grip.what.id;
					taken = {
						at: place(from),
						by: d.offsets.get(id) ?? { x: 0, y: 0 },
						along: comesAlong(d.shape, id)
					};
					homes = new Map([...layout.spots, ...layout.ends].map(({ key, x, y }) => [key, { x, y }]));
					// The rest of the map stays where it is
					d.anchor = layout.steps.find((s) => !taken?.along.has(s.id))?.id ?? '';
				}
				creep = setInterval(edge, 16);
			} else gesture = true;
		}
		fingers.set(e.pointerId, now);
		if (grip.kind === 'pan') {
			fitted = false;
			move({ ...view, x: view.x + now.x - last.x, y: view.y + now.y - last.y });
		} else carry(place(now));
	}

	/** While something is dragged to the edge, the map comes along */
	function edge() {
		const p = [...fingers.values()][0];
		const r = box?.getBoundingClientRect();
		if (!p || !r) return;
		const pull = (a: number, lo: number, hi: number) => (a < lo + 40 ? 8 : a > hi - 40 ? -8 : 0);
		const dx = pull(p.x, r.left, r.right);
		const dy = pull(p.y, r.top, r.bottom);
		if (!dx && !dy) return;
		fitted = false;
		move({ ...view, x: view.x + dx, y: view.y + dy });
		carry(place(p));
	}

	/** Ends the gesture; nothing that was dragged stays under the pointer */
	function release() {
		window.removeEventListener('pointermove', onmove);
		window.removeEventListener('pointerup', onup);
		window.removeEventListener('pointercancel', onup);
		clearInterval(creep);
		gesture = false;
		if (!carrying) return;
		carrying = false;
		d.dragging = false;
		drag = null;
		taken = null;
		homes = null;
		guide = [];
		d.held = null;
	}

	// Escape takes back what waits for a place: then letting go places nothing any more
	$effect(() => {
		if (d.placing || !d.dragging) return;
		untrack(() => {
			if (!carrying) return;
			fingers.clear();
			release();
		});
	});

	function onup(e: PointerEvent) {
		fingers.delete(e.pointerId);
		if (fingers.size) return;
		const to = e.type === 'pointerup' ? drag?.over : '';
		const { held } = d;
		const by = taken?.by ?? { x: 0, y: 0 };
		release();
		if (!moved || grip.kind !== 'place') return;
		const what = grip.what;
		const ways = to ? target(to) : null;
		if (what.kind === 'link') {
			d.placing = null;
			if (to) d.link(what.ways, to.slice(5));
		} else if (ways) d.place(ways);
		else {
			d.placing = null;
			// A click with an unsteady hand places nothing
			if (held && e.type === 'pointerup' && Math.hypot(held.x - by.x, held.y - by.y) >= 8)
				d.placeStep(held.id, held);
		}
	}

	/** A drag that ends on a button is no click on it */
	function onclickcapture(e: MouseEvent) {
		if (!moved) return;
		moved = false;
		e.stopPropagation();
		e.preventDefault();
	}

	$effect(() => () => {
		// The list takes over in the middle of a drag
		if (carrying) d.placing = null;
		release();
	});

	/** A line with round corners; where ways part or meet, it leaves or joins the others at a right angle */
	function path({ points, key }: Wire): string {
		const parts = key.startsWith('wire:') && points.length > 2;
		const meets = key.startsWith('lane:');
		const p = points.map(([x, y]) => [fx(x), y] as const);
		let out = '';
		p.forEach(([x, y], i) => {
			const a = p[i - 1];
			const b = p[i + 1];
			if (!a) out = `M${x} ${y}`;
			else if (!b) out += `L${x} ${y}`;
			else {
				// A turn of a few units is one soft bend, not two corners that touch
				const before = p[i - 2];
				const after = p[i + 2];
				if (after && y === b[1] && Math.abs(b[0] - x) < 20) {
					const h = Math.min(20, Math.abs(y - a[1]), Math.abs(after[1] - y));
					out += `L${x} ${y - Math.sign(y - a[1]) * h}C${x} ${y} ${b[0]} ${y} ${b[0]} ${y + Math.sign(after[1] - y) * h}`;
					return;
				}
				if (before && y === a[1] && Math.abs(x - a[0]) < 20) return;
				const la = Math.abs(x - a[0]) + Math.abs(y - a[1]);
				const lb = Math.abs(b[0] - x) + Math.abs(b[1] - y);
				const r = (parts && i === 1) || (meets && i === p.length - 2) ? 0 : Math.min(8, la / 2, lb / 2);
				out += `L${x - Math.sign(x - a[0]) * r} ${y - Math.sign(y - a[1]) * r}Q${x} ${y} ${x + Math.sign(b[0] - x) * r} ${y + Math.sign(b[1] - y) * r}`;
			}
		});
		return out;
	}
	const isTaken = (l: Lane) => l.ports.some((p) => d.taken.has(`${l.from}:${p}`));

	/** Where the line being dragged starts */
	const source = $derived.by(() => {
		const p = d.placing;
		if (p?.kind !== 'link') return null;
		const s = steps.get(p.ways[0]?.from ?? '');
		return s ? { x: s.x + STEP_W / 2, y: s.y + STEP_H } : null;
	});

	function activate(key: string, ways: readonly Way[], el: HTMLElement) {
		cursor = key;
		if (d.placing) d.place(ways);
		else d.pick(ways, el);
	}

	const before = (r: Row) => (r.kind === 'step' && r.meets ? spots.get(`before:${r.node.id}`) : undefined);
</script>

{#snippet plus(s: Spot | undefined, label: string)}
	{#if s && !d.readonly}
		{@const fits = d.placing ? d.fits(s.ways) : true}
		<button
			type="button"
			class={['plus', d.placing && fits && 'is-target', drag?.over === s.key && 'is-over']}
			data-key={s.key}
			style={at(s.x - 14, s.y - 14, 28)}
			tabindex={s.key === tab ? 0 : -1}
			aria-label={d.placing ? t('callflows.place_here', { where: label }) : label}
			disabled={!fits}
			onfocus={() => (cursor = s.key)}
			onpointerdown={(e) => {
				e.stopPropagation();
				ondown(e, { kind: 'link', ways: s.ways });
			}}
			onclick={(e) => activate(s.key, s.ways, e.currentTarget)}
		>
			<Icon name="add" />
		</button>
	{/if}
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	bind:this={box}
	class={['map', gesture && 'is-moving', drag && 'is-dragging']}
	{onwheel}
	{onclickcapture}
	onpointerdown={(e) => ondown(e)}
	{onkeydown}
	{onpaste}
	onclick={(e) => {
		if (e.target === box || e.target === world) {
			d.placing = null;
			d.select(null);
		}
	}}
>
	<div
		bind:this={world}
		class={['world', glide && 'is-gliding']}
		ontransitionend={(e) => {
			if (e.target === world) glide = false;
		}}
		style={`transform:translate(${view.x}px,${view.y}px) scale(${view.k})`}
	>
		<!-- Painted in the background's colour: without it Chromium leaves traces of the outermost lines when the map moves -->
		<div
			class="hem"
			aria-hidden="true"
			style={`left:${fx(bounds.x, bounds.w) - 30}px;top:${bounds.y - 30}px;inline-size:${bounds.w + 60}px;block-size:${bounds.h + 60}px`}
		></div>
		<svg class="wires" aria-hidden="true" width="1" height="1">
			<defs>
				<marker
					id="flow-arrow"
					viewBox="0 0 8 8"
					refX="7"
					refY="4"
					markerWidth="8"
					markerHeight="8"
					orient="auto"
					markerUnits="userSpaceOnUse"
				>
					<path d="M0 0L8 4L0 8z" />
				</marker>
			</defs>
			<!-- All lines as one: drawn one by one, they would look thicker where several share a stretch -->
			<path class="line" d={layout.wires.map(path).join('')} />
			{#each layout.wires as w (w.key)}
				{@const line = path(w)}
				<g class={['wire', w.lanes.some(isTaken) && 'is-taken']}>
					<path class="line" d={line} marker-end={w.arrow ? 'url(#flow-arrow)' : undefined} />
					{#if !d.readonly}
						<path
							class="hold"
							d={line}
							onpointerdown={(e) => {
								e.stopPropagation();
								ondown(e, { kind: 'link', ways: w.lanes.flatMap(waysOf) });
							}}
						/>
					{/if}
				</g>
			{/each}
			{#each guide as g, i (i)}
				<line class="guide" x1={fx(g.x1)} y1={g.y1} x2={fx(g.x2)} y2={g.y2} />
			{/each}
			{#if source && drag}
				<path class="line is-new" d={`M${fx(source.x)} ${source.y}L${fx(drag.x)} ${drag.y}`} />
			{/if}
		</svg>
		<ol
			class="flow"
			aria-label={t('callflows.story.label')}
			style={`inline-size:${layout.width}px;block-size:${layout.height}px`}
		>
			{#each d.rows as r (r.key)}
				{#if r.kind === 'unreached'}
					<li>
						<h2 class="unreached" style={at(layout.unreached?.x ?? 0, layout.unreached?.y ?? 0, 320)}>
							{t('callflows.story.unreached')}
						</h2>
					</li>
				{:else if r.kind === 'step'}
					{@const s = steps.get(r.node.id)}
					{@const problems = d.problems.get(r.node.id) ?? []}
					{@const bad = problems.some((f) => f.severity === 'error')
						? 'error'
						: problems.length
							? 'warning'
							: ''}
					{@const says = saysLine(r.node, d.names, t)}
					{@const key = `step:${r.node.id}`}
					{#if s}
						<li>
							{@render plus(before(r), t('callflows.add_before', { step: d.nameOf(r.node.id) }))}
							<div
								class={[
									'step',
									r.node.type === 'start' && 'is-start',
									bad && `has-${bad}`,
									d.editor.selected === r.node.id && 'is-selected',
									d.passed.has(r.node.id) && 'is-passed',
									d.at === r.node.id && 'is-here',
									(drag?.over === key || d.found === r.node.id) && 'is-over',
									d.placing?.kind === 'move' && d.placing.id === r.node.id && 'is-lifted'
								]}
								style={at(s.x, s.y, STEP_W)}
							>
								<button
									type="button"
									class="step-main"
									data-key={key}
									tabindex={key === tab ? 0 : -1}
									aria-current={d.editor.selected === r.node.id ? 'true' : undefined}
									title={problems.map((f) => f.message).join('\n') || undefined}
									onfocus={() => (cursor = key)}
									onpointerdown={(e) => {
										e.stopPropagation();
										ondown(e, r.node.type === 'start' ? null : { kind: 'move', id: r.node.id });
									}}
									onclick={() => {
										if (d.placing) d.placing = null;
										d.select(r.node.id);
									}}
									oncontextmenu={(e) => {
										e.preventDefault();
										cursor = key;
										onmenu(r.node.id, e.currentTarget, { x: e.clientX, y: e.clientY });
									}}
								>
									<Icon name={stepIcon(r.node.type)} />
									<span class="step-text" dir="auto">
										{#if r.node.label}<b>{r.node.label}</b><br />{/if}<span class={{ quiet: r.node.label }}
											>{d.say(r.node)}</span
										>{#if says}<span class="quiet">{` ${says}`}</span>{/if}
									</span>
									{#if bad}
										<span class="sr-only"
											>{tn(
												'callflows.story.problems_one',
												'callflows.story.problems_other',
												problems.length,
												{
													count: formatNumber(problems.length)
												}
											)}</span
										>
									{/if}
									{#if d.passed.has(r.node.id)}<span class="sr-only">{t('callflows.story.on_path')}</span
										>{/if}
								</button>
								{#if bad}<span class={['mark', bad]} aria-hidden="true">{bad === 'error' ? '!' : '?'}</span
									>{/if}
								{#if d.at === r.node.id}<span class="mark here" aria-hidden="true"><Icon name="call" /></span
									>{/if}
								<IconButton
									class="step-more"
									icon="more_vert"
									tabindex={-1}
									aria-haspopup="menu"
									label={t('callflows.step_actions', { step: d.nameOf(r.node.id) })}
									onclick={(e) => onmenu(r.node.id, e.currentTarget, null)}
								/>
								{#if d.figures}<span class="calls">{d.stepCalls(r.node.id)}</span>{/if}
							</div>
							{#if r.next}
								{@render plus(
									spots.get(`add:${r.next.key}`),
									t('callflows.story.add_after_step', { step: d.nameOf(r.node.id) })
								)}
							{/if}
						</li>
					{/if}
				{:else if r.kind === 'branch'}
					{@const l = labels.get(r.lane.key)}
					{@const words = d.laneText(r.lane)}
					<li>
						{#if l}
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<span
								class={['words', isTaken(r.lane) && 'is-taken']}
								dir="auto"
								style={`transform:translate(${fx(l.x)}px,${l.y}px) translate(-50%,-50%);max-inline-size:${Math.max(l.w, 60) + 24}px`}
								onpointerdown={(e) => {
									e.stopPropagation();
									ondown(e, { kind: 'link', ways: waysOf(r.lane) });
								}}
								>{words}{#if d.figures && r.lane.to}<span class="lane-calls">{d.laneCalls(r.lane)}</span
									>{/if}</span
							>
						{/if}
						{@render plus(
							spots.get(`add:${r.lane.key}`),
							t('callflows.add_on_way', { way: words, step: d.nameOf(r.lane.from) })
						)}
					</li>
				{:else}
					{@const e = ends.get(r.lane.key)}
					<li>
						{#if e?.kind === 'open'}
							{@const ways = waysOf(r.lane)}
							{@const fits = d.placing ? d.fits(ways) : true}
							{#if d.readonly}
								<span class="end is-open" style={at(e.x, e.y, END_W)}>{t('callflows.story.open')}</span>
							{:else}
								<button
									type="button"
									class={[
										'end',
										'is-open',
										d.openEnds.has(r.lane.key) && 'has-error',
										d.placing && fits && 'is-target',
										drag?.over === e.key && 'is-over'
									]}
									title={d.openEnds.get(r.lane.key)?.message}
									data-key={e.key}
									style={at(e.x, e.y, END_W)}
									tabindex={e.key === tab ? 0 : -1}
									disabled={!fits}
									onfocus={() => (cursor = e.key)}
									onpointerdown={(ev) => {
										ev.stopPropagation();
										ondown(ev, { kind: 'link', ways });
									}}
									onclick={(ev) => activate(e.key, ways, ev.currentTarget)}
								>
									<Icon name="add" />{d.placing ? t('callflows.put_here') : t('callflows.add_step')}
								</button>
							{/if}
						{:else if e}
							<button
								type="button"
								class="end is-link"
								data-key={e.key}
								style={at(e.x, e.y, END_W)}
								tabindex={e.key === tab ? 0 : -1}
								title={d.nameOf(r.lane.to)}
								onfocus={() => (cursor = e.key)}
								onpointerdown={(ev) => {
									ev.stopPropagation();
									ondown(ev, { kind: 'link', ways: waysOf(r.lane) });
								}}
								onclick={() => {
									d.select(r.lane.to);
									void focusOn(`step:${r.lane.to}`);
								}}
							>
								<Icon name={e.kind === 'back' ? 'reply' : 'arrow_forward'} />
								<span class="end-text" dir="auto"
									>{e.kind === 'back'
										? t('callflows.back_to', { step: d.nameOf(r.lane.to) })
										: t('callflows.story.jump', { step: d.nameOf(r.lane.to) })}</span
								>
							</button>
						{:else}
							<span class="sr-only">{t('callflows.story.jump', { step: d.nameOf(r.lane.to) })}</span>
						{/if}
					</li>
				{/if}
			{/each}
		</ol>
	</div>
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="zoom" onpointerdown={(e) => e.stopPropagation()}>
		<IconButton
			icon="remove"
			label={t('callflows.zoom_out')}
			onclick={() => zoom(1 / 1.25, undefined, undefined, true)}
		/>
		<span class="zoom-now">{formatNumber(Math.round(view.k * 100))}%</span>
		<IconButton
			icon="add"
			label={t('callflows.zoom_in')}
			onclick={() => zoom(1.25, undefined, undefined, true)}
		/>
		<IconButton icon="fit_screen" label={t('callflows.zoom_fit')} onclick={showAll} />
		{#if d.offsets.size && !d.readonly}
			<Button size="sm" class="tidy" title={t('callflows.tidy_hint')} onclick={() => d.tidy()}
				>{t('callflows.tidy')}</Button
			>
		{/if}
	</div>
</div>

<style>
	.map {
		position: relative;
		flex: 1 1 auto;
		min-inline-size: 0;
		min-block-size: 0;
		overflow: hidden;
		background: var(--np-bg);
		cursor: grab;
		touch-action: none;
		user-select: none;
		-webkit-user-select: none;
	}
	.map.is-moving,
	.map.is-dragging {
		cursor: grabbing;
	}
	.is-dragging :global(*) {
		cursor: grabbing !important;
	}
	.world {
		position: absolute;
		inset-block-start: 0;
		left: 0;
		inline-size: 0;
		block-size: 0;
		transform-origin: 0 0;
	}
	.is-moving .world {
		will-change: transform;
	}
	.world.is-gliding {
		will-change: transform;
		transition: transform 180ms ease-out;
	}
	.hem {
		position: absolute;
		box-sizing: border-box;
		border: 1px solid var(--np-bg);
		pointer-events: none;
	}
	/* As large as what stands in it, and open to the map behind it */
	.flow {
		margin: 0;
		padding: 0;
		list-style: none;
		pointer-events: none;
	}
	.flow :is(.step, .plus, .end, .words) {
		pointer-events: auto;
	}
	.wires {
		position: absolute;
		inline-size: 1px;
		max-inline-size: none;
		overflow: visible;
		pointer-events: none;
	}
	.line {
		fill: none;
		stroke: var(--border);
		stroke-width: 1.5;
	}
	/* Drawn already; its own stroke shows only when it says something */
	.wire .line {
		stroke: transparent;
	}
	marker path {
		fill: var(--border);
	}
	.is-taken .line {
		stroke: var(--np-ink);
		stroke-width: 3;
	}
	.line.is-new {
		stroke: var(--np-blue);
		stroke-width: 2;
		stroke-dasharray: 6 4;
	}
	.hold {
		fill: none;
		stroke: transparent;
		stroke-width: 14;
		pointer-events: stroke;
		cursor: grab;
	}
	.wire:hover .line {
		stroke: var(--np-blue);
	}
	.step,
	.plus,
	.end,
	.words,
	.unreached {
		position: absolute;
		inset-block-start: 0;
		left: 0;
	}
	.step {
		box-sizing: border-box;
		inline-size: 248px;
		block-size: 72px;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--np-bg);
		color: var(--np-ink);
	}
	.step-main {
		display: flex;
		align-items: center;
		gap: 10px;
		inline-size: 100%;
		block-size: 100%;
		padding: 0 28px 0 12px;
		border: 0;
		border-radius: inherit;
		background: none;
		color: inherit;
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.step-main > :global(.material-icons) {
		flex: none;
		font-size: 20px;
		color: var(--np-ink-2);
	}
	.step-text {
		display: -webkit-box;
		flex: 1;
		min-inline-size: 0;
		overflow: hidden;
		-webkit-box-orient: vertical;
		-webkit-line-clamp: 3;
		line-clamp: 3;
		font-size: 14px;
		line-height: 18px;
		overflow-wrap: anywhere;
	}
	.step-text b {
		font-weight: 600;
	}
	.quiet {
		color: var(--np-ink-2);
	}
	.is-start .step-text {
		font-weight: 600;
	}
	.step:hover {
		border-color: var(--np-ink-2);
	}
	.step.has-error {
		border-color: var(--np-red);
	}
	.step.has-warning {
		border-color: var(--np-amber);
	}
	.step.is-passed {
		border: 2px solid var(--np-ink);
	}
	.step:is(.is-selected, .is-here, .is-over) {
		border: 2px solid var(--np-blue);
	}
	.step.is-over,
	.step.is-here {
		background: color-mix(in srgb, var(--np-blue) 10%, var(--np-bg));
	}
	.step.is-lifted {
		z-index: 2;
		border: 2px solid var(--np-blue);
	}
	.guide {
		stroke: var(--np-blue);
		stroke-width: 1;
	}
	:is(.step-main, .plus, .end):focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.step :global(.step-more) {
		position: absolute;
		inset-block-start: 2px;
		inset-inline-end: 2px;
		background: var(--np-bg);
		opacity: 0;
	}
	.step:is(:hover, :focus-within, .is-selected) :global(.step-more) {
		opacity: 1;
	}
	.mark {
		position: absolute;
		z-index: 1;
		inset-block-start: -10px;
		inset-inline-end: 12px;
		display: grid;
		place-items: center;
		inline-size: 20px;
		block-size: 20px;
		border-radius: var(--np-radius-round);
		background: var(--np-red);
		color: var(--np-inverse);
		font-size: 13px;
		font-weight: 700;
		pointer-events: none;
	}
	.mark.warning {
		background: var(--np-amber);
	}
	.mark.here {
		inset-inline: 12px auto;
		inline-size: 26px;
		block-size: 26px;
		inset-block-start: -14px;
		background: var(--np-blue);
		color: var(--np-on-blue);
	}
	.mark.here :global(.material-icons) {
		font-size: 16px;
	}
	.calls {
		position: absolute;
		inset-block-start: 76px;
		inset-inline-end: 0;
		color: var(--np-ink-2);
		font-size: 12px;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.words {
		overflow: hidden;
		padding: 0 6px;
		background: var(--np-bg);
		color: var(--np-ink-2);
		font: 500 13px/20px var(--np-font-text);
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.words.is-taken {
		color: var(--np-ink);
		font-weight: 600;
	}
	.lane-calls {
		margin-inline-start: 6px;
		font-weight: 400;
		font-variant-numeric: tabular-nums;
	}
	.plus {
		display: grid;
		place-items: center;
		inline-size: 28px;
		block-size: 28px;
		padding: 0;
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-round);
		background: var(--np-bg);
		color: var(--np-ink-2);
		cursor: pointer;
	}
	/* The circle is small so it doesn't crowd the line; a finger hits more than it sees */
	.plus::after {
		position: absolute;
		inset: -8px;
		content: '';
	}
	.plus :global(.material-icons) {
		font-size: 18px;
	}
	.plus:hover,
	.end:hover {
		border-color: var(--np-blue);
		color: var(--np-blue-ink);
	}
	.plus:disabled {
		visibility: hidden;
	}
	:is(.plus, .end).is-target {
		/* Over the steps that are dragged past it */
		z-index: 3;
		border-color: var(--np-blue);
		color: var(--np-blue-ink);
	}
	:is(.plus, .end).is-over {
		background: var(--np-blue);
		color: var(--np-on-blue);
	}
	.end {
		display: flex;
		box-sizing: border-box;
		align-items: center;
		justify-content: center;
		gap: 6px;
		inline-size: 200px;
		block-size: 36px;
		padding: 0 10px;
		border: 1px dashed var(--border);
		border-radius: var(--radius);
		background: var(--np-bg);
		color: var(--np-blue-ink);
		font: 500 14px/18px var(--np-font-text);
		cursor: pointer;
	}
	.end:disabled {
		opacity: 0.4;
	}
	.end :global(.material-icons) {
		flex: none;
		font-size: 18px;
	}
	.end.has-error {
		border-color: var(--np-red);
	}
	.end.is-link {
		border-style: solid;
		border-color: var(--np-line-strong);
		color: var(--np-ink-2);
		font-weight: 400;
	}
	.end-text {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.unreached {
		inline-size: 320px;
		margin: 0;
		font-size: 14px;
		color: var(--np-ink-2);
	}
	.zoom {
		position: absolute;
		inset-block-end: 12px;
		inset-inline-start: 12px;
		display: flex;
		align-items: center;
		background: var(--np-bg);
		cursor: default;
	}
	.zoom-now {
		min-inline-size: 3rem;
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		font-variant-numeric: tabular-nums;
		text-align: center;
	}
	@media (pointer: coarse) {
		.zoom :global(.icon-btn) {
			inline-size: 44px;
			block-size: 44px;
		}
	}
	@media (forced-colors: active) {
		.step:is(.is-selected, .is-here, .is-over) {
			border-color: Highlight;
		}
	}
</style>
