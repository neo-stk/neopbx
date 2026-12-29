/**
 * A fax being written: the documents (several become one fax, in order),
 * the number or a contact with a fax number, the box it goes from, an
 * optional cover page with a note. Every change asks the server for the
 * pages as the recipient gets them (POST /api/faxes/preview), which
 * refuses what sending would, before anything is dialled; the refusal
 * says why and what to do.
 */

import { ApiError } from '#lib/api/client.ts';
import { getLimits, previewFax, sendFax, type Fax, type FaxLimits, type FaxPreview } from '#lib/api/fax.ts';
import { listPhonebook, type NumberKind, type PhonebookEntry } from '#lib/api/phonebook.ts';
import { formatPhone } from '#lib/i18n/format.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import type { FaxDraft, FaxStore } from './store.svelte.ts';
import { RETRIES, faxTurns, refusedForNow, retryWait } from './turns.ts';

let senders = 0;

/** Waits, or stops early with the signal */
function pause(ms: number, signal: AbortSignal): Promise<void> {
	return new Promise((resolve) => {
		const timer = setTimeout(resolve, ms);
		signal.addEventListener('abort', () => (clearTimeout(timer), resolve()), { once: true });
	});
}

/** A contact's number, for the To field */
export interface FaxContact {
	name: string;
	number: string;
	/** What the phonebook says the number is */
	kind?: NumberKind;
}

/** Every number of the contacts found: the fax numbers first, since many a fax is saved as another kind */
export function faxContacts(items: readonly PhonebookEntry[]): FaxContact[] {
	const all = items.flatMap((e) =>
		e.numbers.map((n) => ({ name: e.display_name, number: n.number, kind: n.kind }))
	);
	return [...all.filter((n) => n.kind === 'fax'), ...all.filter((n) => n.kind !== 'fax')];
}

let limitsOnce: Promise<FaxLimits | null> | null = null;

function limits(): Promise<FaxLimits | null> {
	limitsOnce ??= getLimits().catch(() => null);
	return limitsOnce;
}

function megabytes(bytes: number): string {
	return `${Math.round(bytes / 1_048_576)} MB`;
}

export class FaxSend {
	files = $state.raw<File[]>([]);
	/** What the person typed: a number, or a name to look up */
	to = $state('');
	/** The contact picked for To */
	contact = $state.raw<FaxContact | null>(null);
	boxId = $state('');
	cover = $state(false);
	note = $state('');
	/** The cover page's subject, sent only with the cover page */
	subject = $state('');
	preview = $state.raw<FaxPreview | null>(null);
	previewing = $state(false);
	/** Why the fax would be refused and what to do, empty when it would go */
	problem = $state('');
	sending = $state(false);
	matches = $state.raw<FaxContact[]>([]);
	/** The name typed is in no contact with a number */
	nobody = $state(false);
	limits = $state.raw<FaxLimits | null>(null);
	/** The page opened large to read before sending, null while the sender shows */
	viewing = $state<number | null>(null);
	/** The pages drawn large enough to read, once they are here; asked once while the fields stay */
	large = $state.raw<string[] | null>(null);
	private largeAbort: AbortController | null = null;
	private largeWidth = 0;
	/** The fields the large pages were drawn from */
	private largeFor = '';
	private timer: ReturnType<typeof setTimeout> | undefined;
	private abort: AbortController | null = null;
	private searchGen = 0;

	/** The list the sent fax joins, and the boxes one may send from */
	constructor(
		draft: FaxDraft,
		readonly store: FaxStore
	) {
		this.boxId = draft.boxId;
		// Documents the opening page handed in (a printout) are in the fax from the start
		if (draft.files.length) this.files = [...draft.files];
		if (draft.number) {
			this.contact = draft.name ? { name: draft.name, number: draft.number } : null;
			this.to = draft.name ? '' : formatPhone(draft.number);
		}
		void limits().then((l) => {
			this.limits = l;
			this.schedule(0);
		});
	}

	/** The number that is dialled */
	get number(): string {
		return this.contact?.number ?? this.to.trim();
	}

	get pages(): number {
		return this.preview?.pages ?? 0;
	}

	get ready(): boolean {
		return !!this.number && !!this.preview && !this.problem && !this.previewing && !this.sending;
	}

	addFiles(list: FileList | File[] | null | undefined): void {
		const add = Array.from(list ?? []);
		if (!add.length) return;
		this.files = [...this.files, ...add];
		this.schedule(0);
	}

	removeFile(i: number): void {
		this.files = this.files.filter((_, j) => j !== i);
		this.schedule(0);
	}

	moveFile(i: number, by: -1 | 1): void {
		const j = i + by;
		if (j < 0 || j >= this.files.length) return;
		const next = [...this.files];
		const [moved] = next.splice(i, 1);
		if (moved) next.splice(j, 0, moved);
		this.files = next;
		this.schedule(0);
	}

	pick(c: FaxContact | null): void {
		this.contact = c;
		this.matches = [];
		if (c) this.to = '';
		this.schedule(0);
	}

	/** Typing in To: a name looks up contacts with a fax number */
	typed(): void {
		this.contact = null;
		this.nobody = false;
		const q = this.to.trim();
		const my = ++this.searchGen;
		if (q.length < 2 || /^[\d\s+()/-]+$/.test(q)) {
			this.matches = [];
		} else {
			listPhonebook({ search: q, limit: 20 })
				.then((page) => {
					if (my !== this.searchGen) return;
					this.matches = faxContacts(page.items);
					this.nobody = !this.matches.length;
				})
				.catch(() => undefined);
		}
		this.schedule();
	}

	/** Asks for the preview again after a pause in typing */
	schedule(wait = 450): void {
		clearTimeout(this.timer);
		this.timer = setTimeout(() => void this.refresh(), wait);
	}

	/** What the files break before they go up: the size limit and the formats */
	private localProblem(): string {
		const l = this.limits;
		if (!l) return '';
		const size = this.files.reduce((n, f) => n + f.size, 0);
		if (size > l.max_upload_bytes)
			return t('caller.fax.refuse.too_large', { size: megabytes(l.max_upload_bytes) });
		const pdf = this.files.some((f) => f.type === 'application/pdf' || f.name.toLowerCase().endsWith('.pdf'));
		if (pdf && !l.pdf) return t('caller.fax.refuse.pdf');
		return '';
	}

	refuse(err: unknown): string {
		const code = err instanceof ApiError ? err.code : '';
		const l = this.limits;
		switch (code) {
			case 'fax_recipient_invalid':
				return t('caller.fax.refuse.number');
			case 'fax_upload_too_large':
				return t('caller.fax.refuse.too_large', { size: megabytes(l?.max_upload_bytes ?? 0) });
			case 'fax_upload_too_many_pages':
				return t('caller.fax.refuse.too_many_pages', { pages: l?.max_pages ?? 0 });
			case 'fax_upload_unsupported':
				return t('caller.fax.refuse.unsupported');
			case 'fax_upload_corrupt':
				return t('caller.fax.refuse.corrupt');
			case 'fax_pdf_unsupported':
				return t('caller.fax.refuse.pdf');
			case 'fax_no_extension':
				return t('caller.fax.refuse.no_extension');
			default:
				return err instanceof Error && err.message ? err.message : t('caller.fax.refuse.failed');
		}
	}

	async refresh(): Promise<void> {
		this.abort?.abort();
		const local = this.localProblem();
		if (local) {
			this.problem = local;
			this.preview = null;
			return;
		}
		if (!this.boxId) return;
		if (!this.number || (!this.files.length && !this.cover)) {
			// Pages need a file or the cover; the number is checked with them
			this.preview = null;
			this.problem = '';
			return;
		}
		const abort = new AbortController();
		this.abort = abort;
		this.previewing = true;
		// The large pages belong to the fields as they were
		if (this.signature() !== this.largeFor) this.dropLarge();
		try {
			this.preview = await this.drawn('small', 640, abort.signal);
			this.problem = '';
		} catch (err) {
			if (abort.signal.aborted) return;
			if (err instanceof ApiError && err.code === 'fax_upload_missing') {
				this.problem = '';
			} else {
				this.problem = this.refuse(err);
			}
			this.preview = null;
		} finally {
			if (this.abort === abort) this.previewing = false;
		}
	}

	private fields() {
		return {
			box_id: this.boxId,
			number: this.number,
			recipient_name: this.contact?.name ?? '',
			subject: this.cover ? this.subject.trim() : '',
			note: this.cover ? this.note : '',
			cover: this.cover,
			file: null,
			files: this.files
		};
	}

	/** Sends the fax; the fax when the server took it (status sent: it went straight into an internal box), else null */
	async send(): Promise<Fax | null> {
		if (!this.ready) return null;
		this.sending = true;
		try {
			const f = await sendFax(this.fields());
			this.store.add(f);
			return f;
		} catch (err) {
			this.problem = this.refuse(err);
			return null;
		} finally {
			this.sending = false;
		}
	}

	stop(): void {
		clearTimeout(this.timer);
		this.abort?.abort();
		this.dropLarge();
	}

	/**
	 * Opens a page of the preview large enough to read: the pages are asked
	 * again at the width the viewer shows (the fax's real width at most,
	 * 1728 px), once for all of them, so moving through them fetches
	 * nothing. Nothing is lost: closing the viewer shows the sender as it was.
	 */
	openPage(page: number, width: number): void {
		if (!this.preview) return;
		this.viewing = Math.min(Math.max(page, 1), this.preview.pages);
		void this.loadLarge(width);
	}

	closePage(): void {
		this.viewing = null;
	}

	private readonly turnKey = `preview-${++senders}`;

	/**
	 * The pages from the server at their turn in the page's one line
	 * (turns.ts): the small preview before the large pages and both before
	 * the reader's pictures. A refusal for now (429, 503) is asked again
	 * a few times, after a wait that grows (the answer's Retry-After does
	 * not reach this far).
	 */
	private async drawn(which: 'small' | 'large', width: number, signal: AbortSignal): Promise<FaxPreview> {
		for (let tries = 0; ; tries++) {
			try {
				return await faxTurns.take(
					`${this.turnKey}-${which}`,
					which === 'small' ? 0 : 0.5,
					() => previewFax(this.fields(), width, signal),
					signal
				);
			} catch (err) {
				if (!(err instanceof ApiError) || !refusedForNow(err.status) || tries >= RETRIES || signal.aborted)
					throw err;
				await pause(retryWait(null, 2 ** (tries + 1)), signal);
				if (signal.aborted) throw err;
			}
		}
	}

	/** The width the large pages are asked at: what the viewer shows, between the preview's 640 and the fax's 1728 */
	static largeWidth(shown: number): number {
		return Math.min(1728, Math.max(640, Math.round(shown)));
	}

	async loadLarge(width: number): Promise<void> {
		const w = FaxSend.largeWidth(width);
		if (this.large && this.largeWidth >= w) return;
		if (this.largeAbort && this.largeWidth >= w) return;
		this.largeAbort?.abort();
		const abort = new AbortController();
		this.largeAbort = abort;
		this.largeWidth = w;
		this.largeFor = this.signature();
		try {
			const p = await this.drawn('large', w, abort.signal);
			if (!abort.signal.aborted) this.large = p.images;
		} catch {
			// The small pages stay in the viewer
		} finally {
			if (this.largeAbort === abort) this.largeAbort = null;
		}
	}

	/** What the pages depend on: a change drops the large pages */
	private signature(): string {
		const files = this.files.map((f) => `${f.name}:${f.size}:${f.lastModified}`).join('|');
		const cover = this.cover ? `${this.subject}\n${this.note}` : '';
		return [this.number, this.boxId, this.cover, cover, files].join('\n');
	}

	private dropLarge(): void {
		this.largeAbort?.abort();
		this.largeAbort = null;
		this.large = null;
		this.largeWidth = 0;
	}
}
