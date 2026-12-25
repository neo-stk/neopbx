/** How wide a line's words are on the map, measured once per text */
const widths = new Map<string, number>();
let ctx: CanvasRenderingContext2D | null | undefined;

/** The words' font on the map (FlowMap.svelte, .words) */
export const LANE_FONT = '500 13px "IBM Plex Sans", sans-serif';

export function textWidth(text: string): number {
	const known = widths.get(text);
	if (known !== undefined) return known;
	if (ctx === undefined && typeof document !== 'undefined') {
		try {
			ctx = document.createElement('canvas').getContext('2d');
		} catch {
			ctx = null;
		}
		if (ctx) ctx.font = LANE_FONT;
	}
	const w = Math.ceil(ctx ? ctx.measureText(text).width : text.length * 7.2);
	if (widths.size > 5000) widths.clear();
	widths.set(text, w);
	return w;
}
