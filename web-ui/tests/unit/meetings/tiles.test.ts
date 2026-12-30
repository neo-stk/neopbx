/** The sizes of a meeting's tiles (tiles.ts) */
import { expect, test } from 'vitest';
import { TILE_GAP, tileWidth } from '../../../src/lib/meetings/tiles.ts';

/** How many of these tiles stand in a row and how many rows they need */
function rows(n: number, w: number, h: number) {
	const { width } = tileWidth(n, w, h);
	const columns = Math.floor((w + TILE_GAP) / (width + TILE_GAP));
	return { columns, rows: Math.ceil(n / columns), width, high: (width * 9) / 16 };
}

test('the tiles are as large as the room lets them', () => {
	// A window of a laptop: one, two beside each other, two rows, three rows
	expect([1, 2, 3, 5, 9].map((n) => rows(n, 1240, 640).rows)).toEqual([1, 1, 2, 2, 3]);
	// A phone held upright: below each other, nine in two columns
	expect([1, 2, 3, 5, 9].map((n) => rows(n, 358, 560).rows)).toEqual([1, 2, 3, 5, 5]);
	expect(tileWidth(1, 1240, 640).width).toBe(1137);
	expect(tileWidth(1, 358, 560).width).toBe(358);
});

test('they stay inside the room, and scroll only when they would be too small', () => {
	for (let n = 1; n <= 30; n++)
		for (const [w, h] of [
			[1240, 640],
			[900, 640],
			[358, 560],
			[700, 280]
		] as const) {
			const r = rows(n, w, h);
			expect(r.columns * r.width + (r.columns - 1) * TILE_GAP).toBeLessThanOrEqual(w);
			if (!tileWidth(n, w, h).scroll)
				expect(r.rows * r.high + (r.rows - 1) * TILE_GAP).toBeLessThanOrEqual(h + 0.01);
		}
	expect(tileWidth(60, 358, 560)).toEqual({ width: 150, scroll: true });
	expect(tileWidth(3, 0, 0).width).toBe(0);
});
