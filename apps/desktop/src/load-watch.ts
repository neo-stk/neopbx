/**
 * Watches a phone system's page that the app loads into its window. A load
 * can stay pending without ever arriving or failing, for example right after
 * the app ended abruptly and started again at once: the window then stays
 * empty for good, while a second load of the same address opens at once.
 *
 * A load that has not arrived after LOAD_STUCK_MS and is still pending is
 * started again, up to LOAD_RETRIES times; after that the app treats the
 * system as unreachable and its offline page keeps trying. One that ended
 * some other way (replaced by a navigation inside the page) is left alone.
 */

export const LOAD_STUCK_MS = 15_000;
export const LOAD_RETRIES = 2;

export interface LoadWatchDeps {
	/** Starts loading the address into the window. */
	load: (url: string) => void;
	/** Whether the window's page is still on its way. */
	pending: () => boolean;
	/** Says that a load did not arrive in time (attempt counts from 1). */
	stuck: (url: string, attempt: number) => void;
	/** The last load did not arrive either. */
	giveUp: () => void;
	later: (run: () => void, ms: number) => { cancel: () => void };
}

export class LoadWatch {
	private timer: { cancel: () => void } | null = null;
	private url = '';
	private attempt = 0;

	constructor(
		private readonly deps: LoadWatchDeps,
		private readonly ms = LOAD_STUCK_MS,
		private readonly retries = LOAD_RETRIES
	) {}

	/** Loads a page of the system and watches it until a page arrives or the load fails. */
	load(url: string): void {
		this.settled();
		this.url = url;
		this.attempt = 0;
		this.arm();
		this.deps.load(url);
	}

	/**
	 * A page arrived in the window (any page, also one the person went to) or
	 * the load failed with an error the app handles. A load the app replaced
	 * itself (ERR_ABORTED) is not this: the replacement is still on its way.
	 */
	settled(): void {
		this.timer?.cancel();
		this.timer = null;
	}

	get watching(): boolean {
		return this.timer !== null;
	}

	private arm(): void {
		this.timer = this.deps.later(() => this.fire(), this.ms);
	}

	private fire(): void {
		this.timer = null;
		if (!this.deps.pending()) return;
		this.attempt += 1;
		this.deps.stuck(this.url, this.attempt);
		if (this.attempt > this.retries) {
			this.deps.giveUp();
			return;
		}
		this.arm();
		this.deps.load(this.url);
	}
}
