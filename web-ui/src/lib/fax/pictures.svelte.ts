/**
 * The page pictures of the fax that is open, held in memory while it is
 * open. The server sends them with no-store, so the browser keeps no copy
 * for the next person on the computer; this store keeps each picture once
 * for as long as the fax is open, so moving through the pages fetches
 * nothing twice. Opening another fax lets go of the pictures of the one
 * before.
 *
 * The server draws one page at a time for each person (turns.ts): the
 * pictures wait in the page's one line, the page in view first. A page
 * that leaves the view leaves the line (or stops, if it is being fetched),
 * so a fast scroll does not leave the page in view behind pages nobody
 * sees. A page the server refuses for now (429, 503) is asked again after
 * its Retry-After, a few times; one that still does not come is marked
 * failed, and the page says so with a way to try again.
 */

import { pageURL } from '#lib/api/fax.ts';
import { RETRIES, TURN_LIMIT_MS, faxTurns, refusedForNow, retryWait } from './turns.ts';

/** The widths the server draws at (fax/pages.go): a width is asked at the next step up */
const STEPS = [160, 320, 640, 1200, 1728];

export function stepFor(px: number): number {
	return STEPS.find((s) => px <= s) ?? 1728;
}

/** How soon a page is asked for: the large page in view, a page of the strip in view, a page read ahead */
export const PRIORITY = { big: 1, shown: 2, ahead: 3 } as const;

interface Job {
	/** The most a page that wants it asked for: a page in view keeps it in the line when reading ahead lets go */
	priority: number;
	abort: AbortController;
	timer?: ReturnType<typeof setTimeout>;
	done: Promise<void>;
	settle: () => void;
}

class FaxPictures {
	/** Object URLs by fax, page and width */
	urls = $state<Record<string, string>>({});
	/** Pages that could not be drawn, by the same key */
	failures = $state<Record<string, true>>({});
	private faxId = '';
	private jobs = new Map<string, Job>();

	private key(id: string, page: number, width: number): string {
		return `${id}/${page}/${width}`;
	}

	/** The picture's address once it is here */
	url(id: string, page: number, width: number): string | undefined {
		return this.urls[this.key(id, page, stepFor(width))];
	}

	/** The page could not be drawn: the reader offers to try again */
	failed(id: string, page: number, width: number): boolean {
		return !!this.failures[this.key(id, page, stepFor(width))];
	}

	/**
	 * Asks for a picture at its turn; asked again, it keeps its one place in
	 * the line and moves up if it now matters more. Another fax lets go of
	 * the one before. Resolves when the picture is here, failed or dropped.
	 */
	load(id: string, page: number, width: number, priority: number = PRIORITY.shown): Promise<void> {
		if (id !== this.faxId) this.forget(id);
		const w = stepFor(width);
		const key = this.key(id, page, w);
		if (this.urls[key] || this.failures[key]) return Promise.resolve();
		const going = this.jobs.get(key);
		if (going) {
			if (priority < going.priority) {
				going.priority = priority;
				faxTurns.reprioritize(key, priority);
			}
			return going.done;
		}
		let settle = () => {};
		const done = new Promise<void>((r) => (settle = r));
		const job: Job = { priority, abort: new AbortController(), done, settle };
		this.jobs.set(key, job);
		void this.attempt(id, key, pageURL(id, page, w), job, 0);
		return done;
	}

	private async attempt(id: string, key: string, url: string, job: Job, tries: number) {
		// One try stops with the page's job, or when it hangs past the line's limit from its turn on
		const one = new AbortController();
		const stop = () => one.abort();
		job.abort.signal.addEventListener('abort', stop, { once: true });
		let hung: ReturnType<typeof setTimeout> | undefined;
		const ours = () => this.jobs.get(key) === job && !job.abort.signal.aborted && id === this.faxId;
		let refused = 0;
		let wait: string | null = null;
		try {
			const res = await faxTurns.take(
				key,
				job.priority,
				() => {
					hung = setTimeout(stop, TURN_LIMIT_MS);
					return fetch(url, {
						credentials: 'same-origin',
						headers: { 'X-NeoPBX-Background': '1' },
						signal: one.signal
					});
				},
				job.abort.signal
			);
			if (!ours()) return this.end(key, job);
			if (res.ok) {
				const blob = await res.blob();
				if (ours()) this.urls = { ...this.urls, [key]: URL.createObjectURL(blob) };
				return this.end(key, job);
			}
			if (refusedForNow(res.status)) [refused, wait] = [res.status, res.headers.get('Retry-After')];
		} catch {
			// Left the line or stopped: nothing to say. The network failed or the try hung: asked again
			if (!ours()) return this.end(key, job);
			refused = 503;
		} finally {
			clearTimeout(hung);
			job.abort.signal.removeEventListener('abort', stop);
		}
		if (refused && tries < RETRIES) {
			// The server's turn for this person, or the server, is busy: ask again after its wait
			job.timer = setTimeout(() => void this.attempt(id, key, url, job, tries + 1), retryWait(wait));
			return;
		}
		this.failures = { ...this.failures, [key]: true };
		this.end(key, job);
	}

	private end(key: string, job: Job): void {
		if (this.jobs.get(key) === job) this.jobs.delete(key);
		job.settle();
	}

	/**
	 * A page left the view before it was drawn: out of the line, or
	 * stopped. `aheadOnly`: only when no page in view wants it (reading
	 * ahead lets go, the page in view keeps it).
	 */
	drop(id: string, page: number, width: number, aheadOnly = false): void {
		const key = this.key(id, page, stepFor(width));
		const job = this.jobs.get(key);
		if (!job || (aheadOnly && job.priority < PRIORITY.ahead)) return;
		this.jobs.delete(key);
		clearTimeout(job.timer);
		faxTurns.drop(key);
		job.abort.abort();
		job.settle();
	}

	/** Asks again for a page that could not be drawn */
	retry(id: string, page: number, width: number): Promise<void> {
		const key = this.key(id, page, stepFor(width));
		const { [key]: _gone, ...rest } = this.failures;
		this.failures = rest;
		return this.load(id, page, width, PRIORITY.big);
	}

	/** Lets go of every picture but those of a fax */
	forget(keep = ''): void {
		if (keep && keep === this.faxId) return;
		const kept: Record<string, string> = {};
		for (const [key, url] of Object.entries(this.urls)) {
			if (keep && key.startsWith(keep + '/')) kept[key] = url;
			else URL.revokeObjectURL(url);
		}
		this.urls = kept;
		this.failures = {};
		this.faxId = keep;
		for (const [key, job] of [...this.jobs]) {
			if (keep && key.startsWith(keep + '/')) continue;
			this.jobs.delete(key);
			clearTimeout(job.timer);
			faxTurns.drop(key);
			job.abort.abort();
			job.settle();
		}
	}
}

export const faxPictures = new FaxPictures();
