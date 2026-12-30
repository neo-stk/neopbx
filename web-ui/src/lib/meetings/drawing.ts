/**
 * Drawing on what a meeting looks at together: lines in ten-thousandths of
 * the page's width, so each browser draws them at its own size.
 * Framework-free; SharedPage.svelte takes the pointer.
 */
import type { Shape, Stroke } from '#lib/api/meetings.ts';

/** The page's width in the lines' own measure; its height follows its shape */
export const PAGE_WIDTH = 10_000;
/** The height of a whiteboard */
export const BOARD_HEIGHT = 5625;
/** The server takes this many points in a line */
export const MOST_POINTS = 1000;

/** By number, as the server keeps them. The page is white in the dark theme too */
export const COLORS = [
	{ value: '#1b1f23', key: 'meet.color_black' },
	{ value: '#c62828', key: 'meet.color_red' },
	{ value: '#1f5fbf', key: 'meet.color_blue' },
	{ value: '#1e7d32', key: 'meet.color_green' },
	{ value: '#d96b00', key: 'meet.color_orange' },
	{ value: '#7b2fa8', key: 'meet.color_purple' }
] as const;
export const WIDTHS = [
	{ value: 25, key: 'meet.width_thin' },
	{ value: 60, key: 'meet.width_medium' },
	{ value: 160, key: 'meet.width_thick' }
] as const;

export const colorOf = (s: Shape) => (COLORS[s.color] ?? COLORS[0]).value;
export const widthOf = (s: Shape) => (WIDTHS[s.width] ?? WIDTHS[0]).value;

/** Where on the page a pointer is */
export function pointAt(
	page: { left: number; top: number; width: number },
	x: number,
	y: number
): [number, number] {
	const at = (v: number, from: number) => {
		const p = Math.round(((v - from) / (page.width || 1)) * PAGE_WIDTH);
		return Math.min(60_000, Math.max(-1000, p));
	};
	return [at(x, page.left), at(y, page.top)];
}

/** The points of a line, two numbers each */
function pairs(points: readonly number[]): [number, number][] {
	const out: [number, number][] = [];
	for (let i = 0; i + 1 < points.length; i += 2) out.push([points[i] ?? 0, points[i + 1] ?? 0]);
	return out;
}

/** Whether a point is far enough from the last one to say something new */
export function isNews(points: readonly number[], x: number, y: number): boolean {
	const [last] = pairs(points.slice(-2));
	return !last || Math.hypot(x - last[0], y - last[1]) >= 15;
}

/** The line as an SVG path, rounded between the points; one point is a dot */
export function pathOf(points: readonly number[]): string {
	const at = pairs(points);
	const [first] = at;
	const last = at.at(-1);
	if (!first || !last) return '';
	const round = at.slice(1, -1).map(([x, y], i) => {
		const [nx, ny] = at[i + 2] ?? last;
		return `Q${x} ${y} ${(x + nx) / 2} ${(y + ny) / 2}`;
	});
	return `M${first.join(' ')}${round.join('')}L${last.join(' ')}`;
}

/** How far a point is from the piece of a line between a and b */
function away(x: number, y: number, [ax, ay]: [number, number], [bx, by]: [number, number]): number {
	const long = (bx - ax) ** 2 + (by - ay) ** 2;
	const t = long ? Math.min(1, Math.max(0, ((x - ax) * (bx - ax) + (y - ay) * (by - ay)) / long)) : 0;
	return Math.hypot(x - ax - t * (bx - ax), y - ay - t * (by - ay));
}

/** The topmost line under a point, with a little room around it */
export function strokeAt<T extends Stroke>(strokes: readonly T[], x: number, y: number): T | undefined {
	return strokes.findLast((s) => {
		const reach = widthOf(s) / 2 + 80;
		const at = pairs(s.points);
		return at.some((p, i) => away(x, y, p, at[i + 1] ?? p) <= reach);
	});
}

/** The points on the way from one to another, close enough that no line slips between them */
export function wayTo(from: [number, number], to: [number, number]): [number, number][] {
	const steps = Math.max(1, Math.ceil(Math.hypot(to[0] - from[0], to[1] - from[1]) / 80));
	return Array.from({ length: steps }, (_, i) => [
		from[0] + ((to[0] - from[0]) * (i + 1)) / steps,
		from[1] + ((to[1] - from[1]) * (i + 1)) / steps
	]);
}
