/**
 * How a running fax moves between two messages of the server, without DOM
 * or state (docs/fax.md, Movement within a page). The server says how far
 * the page is, how long it takes in all and how long the fax still takes,
 * as of its answer; from then on the page draws the movement itself. The
 * times count from the moment the answer arrived here, on this browser's
 * own steady clock, so a wrong clock on either side changes nothing.
 *
 * The phone and desktop apps draw the same from the same numbers
 * (apps/mobile/lib/features/fax/fax_pace.dart): a change here is a change
 * there.
 */

/** The members the server sends of a fax's page */
export interface PaceMembers {
	page?: number;
	pages_done?: number;
	page_elapsed_ms?: number;
	page_estimate_ms?: number;
	left_ms?: number;
}

/** Where a fax's page was when the server said it, and when that came */
export interface Pace {
	/** The page going over; 0 while none does */
	page: number;
	pagesDone: number;
	elapsedMs: number;
	/** How long the page takes in all, 0 when the server does not know */
	estimateMs: number;
	/** How long the whole fax still takes, 0 when that is not known */
	leftMs: number;
	/** When it arrived here, on performance.now() */
	at: number;
}

/** When a fax or fax call of the server came, by the object it came as */
const arrivals = new WeakMap<object, number>();

/** The steady clock everything here counts on */
export const steadyNow = (): number => performance.now();

/** Notes that an answer or message arrived now; returns it */
export function arrived<T extends object>(x: T): T {
	arrivals.set(x, steadyNow());
	return x;
}

/** The pace of what the server sent; one nobody noted counts from now */
export function paceOf(m: PaceMembers): Pace {
	let at = arrivals.get(m);
	if (at === undefined) arrivals.set(m, (at = steadyNow()));
	return {
		page: m.page ?? 0,
		pagesDone: m.pages_done ?? 0,
		elapsedMs: m.page_elapsed_ms ?? 0,
		estimateMs: m.page_estimate_ms ?? 0,
		leftMs: m.left_ms ?? 0,
		at
	};
}

/** Up to here the page moves evenly; then it slows and never quite ends */
const EVEN = 0.85;

/**
 * How much of the page is over, 0 to under 1: even with the time while the
 * page keeps to its estimate, slower and slower once it takes longer. Only
 * the server's word that the page is over makes it whole.
 */
export function pageShare(p: Pace, now: number): number {
	if (p.page <= 0 || p.estimateMs <= 0) return 0;
	const x = Math.max(0, p.elapsedMs + Math.max(0, now - p.at)) / p.estimateMs;
	if (x <= EVEN) return x;
	return Math.min(0.99, 1 - (1 - EVEN) * Math.exp(-(x - EVEN) / (1 - EVEN)));
}

/**
 * How far the fax is, 0 to 1, for its bar: the pages that are over and the
 * share of the one going, of all pages. A fax coming in, whose page count
 * nobody knows (pages 0), shows the page going over.
 */
export function faxShare(p: Pace, pages: number, now: number): number {
	const going = p.page > p.pagesDone ? pageShare(p, now) : 0;
	if (pages > 0) return Math.min(1, (p.pagesDone + going) / pages);
	return p.page > 0 && p.page <= p.pagesDone ? 1 : going;
}

/** How long the fax still takes in rough words: null when it is not known */
export type Left = { words: 'seconds' | 'under_minute' | 'minute' } | { words: 'minutes'; count: number };

export function leftOf(p: Pace, now: number): Left | null {
	if (p.leftMs <= 0) return null;
	// The pages after this one still wait however late this one is
	const rest = Math.max(0, p.leftMs - Math.max(0, p.estimateMs - p.elapsedMs));
	const s = Math.max(rest, p.leftMs - Math.max(0, now - p.at)) / 1000;
	if (s < 15) return { words: 'seconds' };
	if (s < 50) return { words: 'under_minute' };
	if (s < 90) return { words: 'minute' };
	return { words: 'minutes', count: Math.round(s / 60) };
}
