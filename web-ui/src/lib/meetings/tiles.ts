/** How the tiles of a meeting fill the room there is. Framework-free; the meeting page draws them. */

export const TILE_GAP = 8;
/** Narrower a tile says nothing any more: then the tiles scroll */
const LEAST_WIDTH = 150;

/**
 * The width of each of n tiles of 16 to 9 in a room of width and height, in
 * as many rows as make them largest. scroll: they do not all fit.
 */
export function tileWidth(n: number, width: number, height: number): { width: number; scroll: boolean } {
	let best = 0;
	for (let columns = 1; columns <= n; columns++) {
		const rows = Math.ceil(n / columns);
		const across = (width - (columns - 1) * TILE_GAP) / columns;
		const down = ((height - (rows - 1) * TILE_GAP) / rows) * (16 / 9);
		best = Math.max(best, Math.min(across, down));
	}
	const least = Math.min(LEAST_WIDTH, width);
	// Rounded down, or the last tile of a row slips into the next
	return best < least
		? { width: Math.floor(least), scroll: true }
		: { width: Math.floor(best), scroll: false };
}
