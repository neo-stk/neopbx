/**
 * Faxes of a scope, for every page that lists them: the web caller's Fax
 * tab (the boxes a person reads, mine=true) and the console's fax page
 * (the boxes in reach). Received and sent in one list, newest first, with
 * the unread count. The opened fax, the search, the box filter and the
 * sender's start live here, so the list, the reader and the sender share
 * them. A fax.changed event of the console's socket loads the list again;
 * a fax that arrived is handed to the page (onArrived).
 *
 * What a person may do with a fax is the server's to say: allows() asks
 * the scope first, then the box's `allowed` (what the server lets the
 * person do with that box) together with what the fax's state permits.
 */

import { ApiError } from '#lib/api/client.ts';
import {
	cancelFax,
	deleteFax,
	deleteFaxes,
	getFax,
	getLimits,
	everyBox,
	forwardFax,
	listFaxes,
	markRead,
	markUnread,
	printFax,
	retryFax,
	type Fax,
	type FaxBox
} from '#lib/api/fax.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import {
	isFailed,
	isLive,
	isUnread,
	matches,
	nameOf as nameOfWith,
	progressOf,
	retryable,
	type FaxProgress,
	type FaxStageMembers
} from './faxes.ts';
import { arrived } from './pace.ts';

/** What a fax to send starts with: a number and a name, from a contact or a fax being answered, and documents handed in */
export interface FaxDraft {
	number: string;
	name: string;
	boxId: string;
	/** Documents the page that opens the sender hands in (a printout, a file dropped elsewhere) */
	files: File[];
}

/** A fax.changed message of the console's socket, with how far the fax got */
export interface FaxEvent extends FaxStageMembers {
	id: string;
	box_id: string;
	event: string;
	status?: Fax['status'];
	t38?: boolean;
}

/** The members of a fax.changed message that are the fax's own (docs/live-events.md, fax) */
const LIVE_MEMBERS = [
	'status',
	'stage',
	'page',
	'pages_done',
	'pages',
	'rate_bps',
	'page_elapsed_ms',
	'page_estimate_ms',
	'left_ms',
	't38',
	'attempts',
	'max_attempts',
	'next_attempt_at',
	'error'
] as const;

/** What can be done with a fax */
export type FaxAction =
	'cancel' | 'retry' | 'answer' | 'forward' | 'unread' | 'new_to' | 'print' | 'print_elsewhere' | 'delete';

export interface FaxScope {
	/** Only the boxes the person reads themselves (the Fax tab) instead of every box in reach */
	mine: boolean;
	/** The person's own extension: their own box is "Personal" */
	ownExtension?: () => string | undefined;
	/** A number's name from the phonebook, '' when there is none */
	nameOf?: (number: string) => string;
	/** A fax that arrived while the list was open */
	onArrived?: (f: Fax) => void;
	/** What the scope allows with a fax beyond its state; absent or undefined leaves it to the state */
	allows?: (f: Fax, action: FaxAction) => boolean | undefined;
}

/** Refusals of an action that say the page offered it from out of date facts (#1545) */
const STALE_CODES = new Set([
	'fax_sender_left',
	'fax_no_extension',
	'fax_forward_off',
	'fax_no_printer',
	'fax_printer_not_found',
	'not_while_impersonating'
]);

export class FaxStore {
	boxes = $state.raw<FaxBox[]>([]);
	/** The boxes the person may send from, read with the list and when the sender opens */
	sendable = $state.raw<FaxBox[]>([]);
	/** The person may send at all: someone without an extension reads their box but sends nothing */
	canSend = $state(true);
	items = $state.raw<Fax[]>([]);
	state = $state<'loading' | 'ready' | 'error' | 'none'>('loading');
	error = $state('');
	/** The box shown; empty for all in the scope */
	box = $state('');
	query = $state('');
	openId = $state<string | null>(null);
	/** The sender is open with this start */
	draft = $state<FaxDraft | null>(null);
	/** The server draws the pages of a fax (poppler-utils): false shows a line to download the PDF instead */
	drawsPages = $state(true);
	/** Forwarding by mail as the server allows it: any address, listed domains only, or off */
	forward = $state<'any' | 'domains' | 'off'>('any');
	forwardDomains = $state<string[]>([]);
	private gen = 0;
	private loadedBoxes = false;
	// The faxes seen, to tell a new one: nothing draws from it
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	private known = new Set<string>();

	constructor(readonly scope: FaxScope) {}

	/** The scope has at least one box */
	get available(): boolean {
		return this.boxes.length > 0;
	}

	/** The person has a fax box of their own */
	get hasOwnBox(): boolean {
		const own = this.scope.ownExtension?.();
		return !!own && this.boxes.some((b) => b.kind === 'user' && b.extension_id === own);
	}

	/** Received faxes nobody opened, in the scope's boxes */
	get unread(): number {
		if (this.state !== 'ready') return this.boxes.reduce((n, b) => n + b.unread, 0);
		return this.items.filter(isUnread).length;
	}

	/** The faxes the list shows: the chosen box and the search */
	get shown(): Fax[] {
		return this.items.filter(
			(f) => (!this.box || f.box_id === this.box) && matches(f, this.nameOf(f), this.boxNameOf(f), this.query)
		);
	}

	get opened(): Fax | null {
		return this.items.find((f) => f.id === this.openId) ?? null;
	}

	/** A box's name as the person reads it: their own box is "Personal" */
	boxName(b: { kind: string; extension_id: string | null; name: string }): string {
		const own = this.scope.ownExtension?.();
		return b.kind === 'user' && !!own && own === b.extension_id ? t('caller.fax.my_box') : b.name;
	}

	/** The name of a fax's box as the person reads it */
	boxNameOf(f: Fax): string {
		const b = this.boxes.find((x) => x.id === f.box_id);
		return b ? this.boxName(b) : f.box_name;
	}

	/** Who is on the other side: the name the fax carries, the phonebook's, or the number */
	nameOf(f: Fax): string {
		const look = this.scope.nameOf;
		return nameOfWith(f, look ? (n) => look(n) : () => '');
	}

	/** The box a fax goes out from by default: the person's own, else the first */
	defaultBox(boxes: FaxBox[]): FaxBox | null {
		const own = this.scope.ownExtension?.();
		return boxes.find((b) => b.kind === 'user' && !!own && b.extension_id === own) ?? boxes[0] ?? null;
	}

	/** Where a fax stands while it runs, from its stage; null at rest */
	progressFor(f: Fax): FaxProgress | undefined {
		return progressOf(f) ?? undefined;
	}

	/** The person may send from the fax's box: deleting a fax on its way stops it first, which needs that */
	sendsFrom(f: Fax): boolean {
		return this.sendable.some((b) => b.id === f.box_id);
	}

	/** Whether an action is offered for a fax: the scope's answer, else what the fax's state permits */
	allows(f: Fax, action: FaxAction): boolean {
		const said = this.scope.allows?.(f, action);
		if (said !== undefined) return said;
		// Send again: the server says per fax whether it goes through, also for a colleague's
		// sender who lost their extension (#1576); the reason still decides whether a new try can work
		if (action === 'retry' && f.retryable !== undefined) return f.retryable && this.triesAgain(f);
		// A computer that never came back: the server says per fax that another printer may take it
		if (action === 'print_elsewhere' && f.print?.elsewhere) return true;
		return this.allowedByBox(f, action) && this.allowedByState(f, action);
	}

	/**
	 * What the server says the person may do with the fax's box (its
	 * `allowed`, decision P107), for the actions it names; a box from a
	 * server without the member leaves it to the fax's state.
	 */
	private allowedByBox(f: Fax, action: FaxAction): boolean {
		const a = this.boxes.find((b) => b.id === f.box_id)?.allowed;
		// A server without the member prints nothing
		if (!a) return action !== 'print' && action !== 'print_elsewhere';
		switch (action) {
			case 'cancel':
				return a.cancel;
			case 'retry':
				return a.retry;
			case 'forward':
				return a.forward;
			case 'unread':
				return a.unread;
			case 'print':
				return a.print ?? false;
			case 'print_elsewhere':
				return (a.print && a.pick_printer) ?? false;
			case 'delete':
				return a.delete;
			default:
				// Answering opens the sender with the boxes one may send from
				return true;
		}
	}

	/**
	 * A sent fax that stopped where a new try can get through: not for a refused number, a sender who
	 * left or a bad document
	 */
	private triesAgain(f: Fax): boolean {
		const p = this.progressFor(f);
		return (
			f.direction === 'out' &&
			!isLive(f, p) &&
			(f.status === 'cancelled' || (isFailed(f, p) && retryable(f.error)))
		);
	}

	/** What the fax's state permits */
	private allowedByState(f: Fax, action: FaxAction): boolean {
		const p = this.progressFor(f);
		const live = isLive(f, p);
		switch (action) {
			case 'cancel':
				return live && f.direction === 'out';
			case 'retry':
				// Without the fax's retryable (an older server): only for who may send, since a person
				// without an extension reads their box but sends nothing, and a fax whose sender is gone
				// (no sent_by) the server refuses up front (#1530)
				return this.triesAgain(f) && this.canSend && f.sent_by !== null;
			case 'answer':
				return f.direction === 'in' && !!f.remote_number && this.canSend;
			case 'forward':
				return f.has_document && this.forward !== 'off';
			case 'unread':
				return f.direction === 'in' && !!f.read_at;
			case 'print':
				// One on its way to the printer is not printed twice
				return (
					f.has_document && !live && !(f.print && ['waiting', 'sending', 'printing'].includes(f.print.state))
				);
			case 'print_elsewhere':
				// One that only waits moves there; what a printer has already stays with it
				return f.has_document && !live && !(f.print && ['sending', 'printing'].includes(f.print.state));
			case 'new_to':
				return f.direction === 'out' && f.status === 'sent' && !!f.remote_number && this.canSend;
			case 'delete':
				// A fax on its way is stopped first, as Cancel does; a fax coming in is left to finish
				return !live || (f.direction === 'out' && this.sendsFrom(f));
		}
	}

	/** The boxes again; when they cannot be read, those already here stay */
	async loadBoxes(): Promise<void> {
		await this.readBoxes().catch(() => undefined);
	}

	private async readBoxes(): Promise<void> {
		const first = !this.loadedBoxes;
		// Every box, not a page of them: whether a fax's event is the list's is read from them
		const [boxes, sendable] = await Promise.all([
			everyBox({ mine: this.scope.mine || undefined }),
			// Whether the person may send at all, once: it changes only with their extension
			first ? everyBox({ sendable: true }).catch(() => null) : null
		]);
		this.boxes = boxes;
		if (sendable) {
			this.sendable = sendable;
			this.canSend = sendable.length > 0;
		}
		this.loadedBoxes = true;
	}

	async load(): Promise<void> {
		const my = ++this.gen;
		if (!this.items.length) this.state = 'loading';
		try {
			if (!this.loadedBoxes) await this.readBoxes();
			if (!this.boxes.length) {
				this.state = 'none';
				return;
			}
			const [page, limits] = await Promise.all([
				listFaxes({ mine: this.scope.mine || undefined, limit: 200, offset: 0 }),
				getLimits().catch(() => null)
			]);
			if (limits) {
				this.drawsPages = limits.pdf;
				this.forward = limits.forward;
				this.forwardDomains = limits.forward_domains;
			}
			if (my !== this.gen) return;
			this.items = page.items;
			for (const f of page.items) {
				arrived(f);
				this.known.add(f.id);
			}
			this.state = 'ready';
		} catch (err) {
			if (my !== this.gen) return;
			this.error = err instanceof ApiError && err.message ? err.message : t('caller.fax.load_failed');
			this.state = 'error';
		}
	}

	/** A fax.changed event: progress as it comes, the count and the list again; a fax that arrived is handed on */
	async changed(ev: FaxEvent): Promise<void> {
		// How far it got, as it comes: the message's members are the fax's own
		const had = this.items.find((x) => x.id === ev.id);
		if (had && ev.stage) {
			const next: Record<string, unknown> = { ...had };
			for (const k of LIVE_MEMBERS) if (ev[k] !== undefined) next[k] = ev[k];
			this.replace(next as Fax);
		}
		// A step of a running fax needs no reload: the line and the meter follow the message
		if (ev.event === 'progress' && had) return;
		// The socket also tells whoever manages a box (fax.edit, fax.view), which a scope of mine=true
		// leaves out: a fax of a box outside the scope is not this list's, and is neither loaded nor told
		if (!had && !this.inScope(ev.box_id)) {
			if (ev.event === 'progress') return;
			// A box that is new to the person (a shared box they were added to) comes with the boxes
			await this.loadBoxes();
			if (!this.inScope(ev.box_id)) return;
		}
		// Decided before anything loads: another event of the same moment may load the list first
		const isNew = ev.event === 'received' && !this.known.has(ev.id);
		if (isNew) this.known.add(ev.id);
		await this.loadBoxes();
		if (!this.available) return;
		if (this.state === 'ready' || isNew) await this.load();
		if (!isNew) return;
		// A later event's load may have replaced this one's: then the fax is read by itself
		const f = this.items.find((x) => x.id === ev.id) ?? (await getFax(ev.id).catch(() => null));
		if (f) this.scope.onArrived?.(f);
	}

	/** The box is one of the scope's */
	private inScope(boxId: string): boolean {
		return this.boxes.some((b) => b.id === boxId);
	}

	replace(f: Fax): void {
		arrived(f);
		this.items = this.items.map((x) => (x.id === f.id ? f : x));
	}

	add(f: Fax): void {
		arrived(f);
		this.known.add(f.id);
		this.items = [f, ...this.items.filter((x) => x.id !== f.id)];
	}

	/** Opens a fax; a received one that was unread is read from now on, unless it opened by itself */
	open(f: Fax | null, read = true): void {
		this.openId = f?.id ?? null;
		if (read && f && isUnread(f)) {
			// eslint-disable-next-line svelte/prefer-svelte-reactivity -- a time stamp, not state
			this.replace({ ...f, read_at: new Date().toISOString() });
			markRead(f.id)
				.then((x) => this.replace(x))
				.catch(() => undefined);
		}
	}

	/** Opens the sender; the boxes one may send from are read now */
	compose(draft: Partial<FaxDraft> = {}): void {
		this.draft = {
			number: draft.number ?? '',
			name: draft.name ?? '',
			boxId: draft.boxId ?? '',
			files: draft.files ?? []
		};
		void everyBox({ sendable: true })
			.then((boxes) => (this.sendable = boxes))
			.catch(() => undefined);
	}

	async unreadAgain(f: Fax): Promise<void> {
		this.replace({ ...f, read_at: null });
		if (this.openId === f.id) this.openId = null;
		try {
			this.replace(await markUnread(f.id));
		} catch (err) {
			this.replace(f);
			throw await this.refused(err, [f.id]);
		}
	}

	/** Mails a fax as PDF; the server decides where it may go (P109) */
	async forwardByMail(f: Fax, to: string[]): Promise<string[]> {
		try {
			return (await forwardFax(f.id, to)).to;
		} catch (err) {
			throw await this.refused(err, [f.id]);
		}
	}

	/**
	 * After the server refused an action the page offered, the page was out of date: a permission
	 * was taken away, the sender of a fax lost their extension, forwarding was turned off, the fax
	 * is gone (#1545). The boxes' allowed and the faxes are read again, so the action is offered
	 * no more; the error goes back to the caller unchanged, so the server's own sentence shows.
	 */
	private async refused(err: unknown, ids: readonly string[]): Promise<unknown> {
		if (
			!(err instanceof ApiError) ||
			!(err.status === 403 || err.status === 404 || STALE_CODES.has(err.code ?? ''))
		) {
			return err;
		}
		await this.loadBoxes();
		// Several faxes (a bulk delete of up to 500): the list once, not each fax
		if (ids.length > 1) {
			await this.load();
			return err;
		}
		for (const id of ids) {
			try {
				this.replace(await getFax(id));
			} catch (e) {
				if (e instanceof ApiError && e.status === 404) {
					this.items = this.items.filter((x) => x.id !== id);
					if (this.openId === id) this.openId = null;
				}
			}
		}
		return err;
	}

	/** Deletes several faxes at once (POST /api/faxes/delete); the answer says how many went */
	async removeMany(ids: readonly string[]): Promise<number> {
		const before = this.items;
		// A lookup for this call only: nothing draws from it
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const gone = new Set(ids);
		this.items = this.items.filter((x) => !gone.has(x.id));
		if (this.openId && gone.has(this.openId)) this.openId = null;
		try {
			return (await deleteFaxes([...ids])).deleted;
		} catch (err) {
			this.items = before;
			throw await this.refused(err, ids);
		}
	}

	async remove(f: Fax): Promise<void> {
		// Out of the list and closed first, so nothing opens it or asks for its pages while it goes;
		// back as it was if the delete fails
		const before = this.items;
		const wasOpen = this.openId === f.id;
		this.items = this.items.filter((x) => x.id !== f.id);
		if (wasOpen) this.openId = null;
		try {
			await deleteFax(f.id);
		} catch (err) {
			this.items = before;
			if (wasOpen) this.openId = f.id;
			throw await this.refused(err, [f.id]);
		}
	}

	/** Prints a fax on its box's printer, or on another one */
	async print(f: Fax, printer?: string): Promise<void> {
		try {
			this.replace(await printFax(f.id, printer));
		} catch (err) {
			throw await this.refused(err, [f.id]);
		}
	}

	async retry(f: Fax): Promise<void> {
		try {
			this.replace(await retryFax(f.id));
		} catch (err) {
			throw await this.refused(err, [f.id]);
		}
	}

	/**
	 * Stops a fax on its way. False when the queue started it in that very
	 * moment (409 fax_not_cancellable, #1518): the fax is read again, it
	 * now runs, and Cancel stops it.
	 */
	async cancel(f: Fax): Promise<boolean> {
		try {
			this.replace(await cancelFax(f.id));
			return true;
		} catch (err) {
			if (!(err instanceof ApiError && err.status === 409 && err.code === 'fax_not_cancellable')) {
				throw await this.refused(err, [f.id]);
			}
			const now = await getFax(f.id).catch(() => null);
			if (now) this.replace(now);
			return false;
		}
	}
}
