/**
 * A phone system's page whose process ended by itself. Its calls are gone
 * with it, so what it reported last counts no more. The app loads the page
 * again, but not one that ends over and over.
 */

export const AGAIN_AFTER_MS = 60_000;

export interface PageGoneDeps {
	/** Forgets the page's last report. */
	forget: () => void;
	/** Loads the page again. */
	load: () => void;
	/** Whether the page is not wanted now: the app quits, or shows its own unreachable page. */
	unwanted: () => boolean;
	now?: () => number;
}

export class PageGone {
	private lastLoad = Number.NEGATIVE_INFINITY;

	constructor(private readonly deps: PageGoneDeps) {}

	gone(): void {
		this.deps.forget();
		const now = (this.deps.now ?? Date.now)();
		if (this.deps.unwanted() || now - this.lastLoad < AGAIN_AFTER_MS) return;
		this.lastLoad = now;
		this.deps.load();
	}
}
