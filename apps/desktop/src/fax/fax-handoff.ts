/**
 * A printout goes to the web caller's fax sender (docs/desktop-fax.md). The
 * page of the phone system on screen listens through the bridge
 * (onFaxPrintouts); nothing else reaches this: the bridge is only in the top
 * frame of a configured system's own origin, and the main process checks
 * the sender of every request (main.ts, validatedBridgeHost). The pages
 * cross as data, one TIFF of fax pages, never as a path the page names.
 *
 * - A printout made while the page listens opens the sender at once, with
 *   the window brought up from the tray.
 * - Printouts that waited (printed while the app was closed or the person
 *   signed out, P93 and P94) are offered: the page says how many and since
 *   when, and opens them only when the person asks (takeFaxPrintout).
 * - A printout that is not opened is never silent: when the waiting count
 *   goes up from none, the app says so outside the page (waiting), once
 *   per burst.
 * - Closing the sender lets its printouts wait again; only Send, or Discard
 *   on the waiting ones, lets a printout go.
 * - A printout whose pages cannot be read is reported and let go, so the
 *   ones after it are not stuck behind it.
 * - The sender adds the next waiting printout when the person asks ("Add
 *   its pages to this fax", takeFaxPrintout), and says when it sent them or
 *   was closed (faxPrintoutDone): they go, and a printout made while the
 *   sender was open comes next.
 */

import type { PrintoutView, Waiting } from './fax-printer-link.ts';

/** What the page gets: the printout's pages as the receiver gets them */
export interface PrintoutForPage {
	id: string;
	name: string;
	pages: number;
	/** fax.tif of the printer program: image/tiff, what POST /api/faxes takes */
	file: Uint8Array;
}

/** What the page hears: a printout to open now, and the ones that wait */
export interface PrintoutsEvent {
	open: PrintoutForPage | null;
	/** Printouts waiting besides the ones in the sender */
	waiting: number;
	/** When the oldest of them was printed (RFC 3339), '' for none */
	since: string;
}

export interface HandoffDeps {
	printouts: () => Promise<PrintoutView[]>;
	tiff: (id: string) => Promise<Buffer>;
	drop: (id: string) => Promise<void>;
	/** The phone system whose window is on screen, '' for none */
	activeSystem: () => string;
	/** Shows that system's window, also from the tray, without reloading it */
	bringUp: (systemId: string) => void;
	toPage: (systemId: string, e: PrintoutsEvent) => void;
	/** The sender sent them: follow the fax and say how it went */
	sent: (systemId: string, faxId: string, pages: number) => void;
	/**
	 * Printouts wait that were not opened: the count went up from none. The
	 * system is the one on screen ('' for none).
	 */
	waiting?: (count: number, systemId: string) => void;
	/** A printout's pages could not be read: it was let go */
	unreadable?: () => void;
	/** How many printouts the printer holds changed (the tray, quitting) */
	total?: (count: number) => void;
	/** The clock, in milliseconds */
	now?: () => number;
}

/** How long after the printer program started printouts count as ones that waited */
export const BACKLOG_MS = 45_000;
/** And after each of them, for the next one the print system hands over */
export const BACKLOG_NEXT_MS = 20_000;
/** How long after the printer program opened the app the print that opened it still opens the sender */
export const WOKEN_MS = 120_000;

const ID_RE = /^[A-Za-z0-9_-]{1,64}$/;

/** The ids and the result faxPrintoutDone sends, checked; null for anything else */
export function readPrintoutDone(
	ids: unknown,
	result: unknown
): { ids: string[]; sent: boolean; faxId: string } | null {
	if (
		!Array.isArray(ids) ||
		ids.length === 0 ||
		ids.length > 50 ||
		!ids.every((x) => typeof x === 'string' && ID_RE.test(x))
	)
		return null;
	if (!result || typeof result !== 'object') return null;
	const r = result as Record<string, unknown>;
	if (typeof r.sent !== 'boolean') return null;
	const faxId = typeof r.faxId === 'string' && /^\d{1,20}$/.test(r.faxId) ? r.faxId : '';
	return { ids: ids as string[], sent: r.sent, faxId };
}

export class PrintoutHandoff {
	private readonly d: HandoffDeps;
	private readonly listening = new Set<string>();
	private handed: { systemId: string; ids: string[]; pages: number } | null = null;
	/** Every printout seen: one not among them is new */
	private readonly known = new Set<string>();
	/** Printed while the sender was open: they come next, not only offered */
	private readonly next: string[] = [];
	/** Until then a printout that comes is one that waited while the program was away */
	private backlogUntil = 0;
	/** Printouts that wait unopened, as last told: a rise from none is said outside the page */
	private waitingNow = 0;
	/** Every printout the printer holds, as last seen */
	private totalNow = 0;
	/** The printer program opened the app for a print: until then that print opens the sender (P149) */
	private wokenUntil = 0;
	/** The print that opened the app, come before a page listened: it opens once one does */
	private awaiting: { id: string; until: number } | null = null;
	private pending = Promise.resolve();

	constructor(d: HandoffDeps) {
		this.d = d;
	}

	private now(): number {
		return this.d.now?.() ?? Date.now();
	}

	private inOrder<Result>(operation: () => Promise<Result>): Promise<Result> {
		const result = this.pending.then(operation);
		this.pending = result.then(() => undefined, () => undefined);
		return result;
	}

	refresh(offerAll = false): Promise<void> {
		return this.inOrder(async () => {
			const list = await this.list();
			if (offerAll) {
				this.remember(list);
				this.next.length = 0;
			}
			await this.changed(list, !offerAll);
		});
	}

	/**
	 * The printer program opened the app for a print (P149): the next printout
	 * that is not an offer opens the sender, also when it comes before the
	 * page of the system on screen listens. Older waiting ones stay offered.
	 */
	woken(): void {
		this.wokenUntil = this.now() + WOKEN_MS;
	}

	/** The printer program started: what the print system kept for it comes now, and waits to be offered */
	programStarted(waiting: Waiting | null = null): void {
		this.backlogUntil = waiting ? 0 : this.now() + BACKLOG_MS;
	}

	private remember(list: PrintoutView[]): PrintoutView[] {
		const fresh: PrintoutView[] = [];
		for (const printout of list) {
			if (this.known.has(printout.id)) continue;
			this.known.add(printout.id);
			if (!printout.offer_only) fresh.push(printout);
		}
		return fresh;
	}

	listens(systemId: string): boolean {
		return this.listening.has(systemId);
	}

	/** Every printout the printer holds: they are lost when the program stops */
	get total(): number {
		return this.totalNow;
	}

	/**
	 * The page of a system listens (it loaded, or loaded again): it gets the
	 * printout its sender held, and hears what waits. Nothing opens by itself.
	 */
	listen(systemId: string): Promise<PrintoutsEvent> {
		this.listening.add(systemId);
		return this.inOrder(() => this.listenNow(systemId));
	}

	private async listenNow(systemId: string): Promise<PrintoutsEvent> {
		let list = await this.list();
		this.remember(list);
		if (this.handed) {
			const held = this.handed;
			held.ids = held.ids.filter((id) => list.some((p) => p.id === id));
			const first = list.find((p) => p.id === held.ids[0]);
			if (!first) this.handed = null;
			else if (held.systemId !== systemId) return { open: null, waiting: 0, since: '' };
			else {
				const open = await this.payload(first);
				if (open) return { ...this.counts(list), open };
				this.handed = null;
				list = await this.list();
			}
		}
		// The print that opened the app came before this page listened: it opens now
		const awaiting = this.awaiting;
		this.awaiting = null;
		if (!this.handed && awaiting && this.now() < awaiting.until && systemId === this.d.activeSystem()) {
			const first = list.find((p) => p.id === awaiting.id);
			if (first) {
				this.handed = { systemId, ids: [first.id], pages: first.pages };
				const open = await this.payload(first);
				if (open) {
					this.d.bringUp(systemId);
					this.seen(list, false);
					return { ...this.counts(list), open };
				}
				this.handed = null;
				list = await this.list();
			}
		}
		this.seen(list, false);
		return { ...this.counts(list), open: null };
	}

	/** The page went away (it navigates, closed, or its web caller unmounted): it listens again when it is back */
	unlisten(systemId: string): void {
		this.listening.delete(systemId);
	}

	/**
	 * The printer's list changed. A new printout opens the sender of the page
	 * on screen when it listens and holds none; otherwise the page hears what
	 * waits, and a rise from none is said outside the page too.
	 */
	async changed(list: PrintoutView[], tell = true): Promise<void> {
		let fresh = this.remember(list);
		if (fresh.some((item) => item.offer_only === undefined) && this.now() < this.backlogUntil) {
			// Printed while the program was away: offered, not opened
			this.backlogUntil = Math.max(this.backlogUntil, this.now() + BACKLOG_NEXT_MS);
			fresh = fresh.filter((item) => item.offer_only === false);
		}
		const present = new Set(list.map((p) => p.id));
		for (let i = this.next.length - 1; i >= 0; i--) if (!present.has(this.next[i]!)) this.next.splice(i, 1);
		if (this.handed) {
			const held = this.handed;
			// A printout the printer let go (refused, removed) leaves the sender's list
			held.ids = held.ids.filter((id) => present.has(id));
			if (!held.ids.length) this.handed = null;
			else {
				this.next.push(...fresh.map((p) => p.id));
				if (this.listening.has(held.systemId))
					this.d.toPage(held.systemId, { ...this.counts(list), open: null });
				this.seen(list, tell);
				return;
			}
		}
		const systemId = this.d.activeSystem();
		if (systemId && this.listening.has(systemId)) {
			for (let first = fresh[0] ?? list.find((p) => p.id === this.next[0]); first;) {
				const queued = this.next.indexOf(first.id);
				if (queued >= 0) this.next.splice(queued, 1);
				this.handed = { systemId, ids: [first.id], pages: first.pages };
				const open = await this.payload(first);
				if (open) {
					this.d.bringUp(systemId);
					this.d.toPage(systemId, { ...this.counts(list), open });
					this.seen(list, tell);
					return;
				}
				// Unreadable and let go: the next fresh one, if any, takes its place
				this.handed = null;
				list = await this.list();
				fresh = fresh.filter((p) => p.id !== first!.id && list.some((x) => x.id === p.id));
				first = fresh[0];
			}
			this.d.toPage(systemId, { ...this.counts(list), open: null });
		} else if (fresh[0] && this.now() < this.wokenUntil) {
			// The print that opened the app: it opens once the page listens
			this.awaiting = { id: fresh[0].id, until: this.wokenUntil };
			this.wokenUntil = 0;
		}
		this.seen(list, tell);
	}

	/**
	 * The person asks for a waiting printout: it opens the sender, or joins
	 * the fax the sender holds ("Add its pages to this fax"). The oldest comes
	 * first.
	 */
	take(systemId: string): Promise<PrintoutForPage | null> {
		return this.inOrder(() => this.takeNow(systemId));
	}

	private async takeNow(systemId: string): Promise<PrintoutForPage | null> {
		// Only the page on screen, where the person asks: a system in the background takes nothing
		if (!this.listening.has(systemId) || systemId !== this.d.activeSystem()) return null;
		if (this.handed && this.handed.systemId !== systemId) return null;
		const list = await this.list();
		const held = this.handed?.ids ?? [];
		const p = list.find((x) => !held.includes(x.id));
		if (!p) return null;
		const open = await this.payload(p);
		if (!open) {
			// Let go: the page's waiting row counts without it
			const left = await this.list();
			this.d.toPage(systemId, { ...this.counts(left), open: null });
			this.seen(left, false);
			return null;
		}
		this.known.add(p.id);
		const i = this.next.indexOf(p.id);
		if (i >= 0) this.next.splice(i, 1);
		if (this.handed) {
			this.handed.ids.push(p.id);
			this.handed.pages += p.pages;
		} else this.handed = { systemId, ids: [p.id], pages: p.pages };
		this.seen(list, false);
		return open;
	}

	/**
	 * The sender sent the printouts: the ones it names go, and one printed
	 * meanwhile comes next. The sender was closed: they wait again, offered,
	 * for the person to open or discard. One it held but does not name (its
	 * page loaded again and got only the first) waits again too.
	 */
	done(systemId: string, ids: string[], sent: boolean, faxId: string): Promise<boolean> {
		return this.inOrder(() => this.doneNow(systemId, ids, sent, faxId));
	}

	private async doneNow(systemId: string, ids: string[], sent: boolean, faxId: string): Promise<boolean> {
		const held = this.handed;
		if (!held || held.systemId !== systemId || !ids.every((id) => held.ids.includes(id))) return false;
		this.handed = null;
		if (sent) {
			const named = (await this.list()).filter((p) => ids.includes(p.id));
			const pages = held.ids.length === ids.length ? held.pages : named.reduce((n, p) => n + p.pages, 0);
			for (const id of ids) await this.d.drop(id).catch(() => undefined);
			if (faxId) this.d.sent(systemId, faxId, pages);
		}
		// Closed: the person saw them, so waiting again is not news outside the page
		await this.changed(await this.list(), sent);
		return true;
	}

	/** Discard on the waiting row: the waiting printouts go, the sender's stay. Only the page on screen. */
	discard(systemId: string): Promise<number> {
		return this.inOrder(() => this.discardNow(systemId));
	}

	private async discardNow(systemId: string): Promise<number> {
		if (!this.listening.has(systemId) || systemId !== this.d.activeSystem()) return 0;
		const held = this.handed?.ids ?? [];
		const gone = (await this.list()).filter((p) => !held.includes(p.id));
		for (const p of gone) await this.d.drop(p.id).catch(() => undefined);
		await this.changed(await this.list(), false);
		return gone.length;
	}

	private async list(): Promise<PrintoutView[]> {
		return this.d.printouts();
	}

	/** Keeps the counts the app shows outside the page; a rise of unopened ones from none is said once */
	private seen(list: PrintoutView[], tell: boolean): void {
		const waiting = this.counts(list).waiting;
		// Said for the system whose sender holds printouts: only its page takes the next one
		if (tell && waiting > 0 && this.waitingNow === 0)
			this.d.waiting?.(waiting, this.handed?.systemId ?? this.d.activeSystem());
		this.waitingNow = waiting;
		if (list.length !== this.totalNow) {
			this.totalNow = list.length;
			this.d.total?.(list.length);
		}
	}

	/** The waiting printouts besides the sender's: how many, and the oldest's time */
	private counts(list: PrintoutView[]): { waiting: number; since: string } {
		const held = this.handed?.ids ?? [];
		const rest = list.filter((p) => !held.includes(p.id));
		const since = rest.map((p) => p.queued_at ?? p.received_at).sort((left, right) => Date.parse(left) - Date.parse(right))[0] ?? '';
		return { waiting: rest.length, since };
	}

	/** The printout for the page; one whose pages cannot be read is let go and reported, null */
	private async payload(p: PrintoutView): Promise<PrintoutForPage | null> {
		const file = await this.d.tiff(p.id).catch(() => Buffer.alloc(0));
		if (file.length) return { id: p.id, name: p.name, pages: p.pages, file: new Uint8Array(file) };
		await this.d.drop(p.id).catch(() => undefined);
		this.d.unreadable?.();
		return null;
	}
}
