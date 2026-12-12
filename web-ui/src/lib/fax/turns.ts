/**
 * The page's turns at the server's fax drawing: the server draws one page
 * or preview at a time for each person (#1478, #1514) and answers 429 or
 * 503 to what waits too long, so the page asks one at a time too. What
 * matters most goes first (a lower priority number): the sender's preview,
 * the large page in view, the pages of the strip in view, then the pages
 * read ahead. A request that is no longer wanted leaves the line before
 * its turn; one whose signal stops it while it runs ends its turn.
 */

/** Thrown to a request that left the line before its turn */
export class Dropped extends Error {
	constructor() {
		super('fax: the request left the line');
		this.name = 'AbortError';
	}
}

interface Waiting {
	key: string;
	priority: number;
	seq: number;
	start: () => void;
	drop: () => void;
}

/**
 * The longest a turn holds the line: the server answers within its 20
 * second wait and the drawing, so a request that has not settled by then
 * hangs (a dead connection, a proxy) and the line moves on without it.
 */
export const TURN_LIMIT_MS = 60_000;

export class Turns {
	private line: Waiting[] = [];
	private running = 0;
	private seq = 0;

	constructor(
		private readonly at = 1,
		private readonly limitMs = TURN_LIMIT_MS
	) {}

	/** Runs fn at its turn: one at a time, lowest priority number first, then in the order asked */
	take<T>(key: string, priority: number, fn: () => Promise<T>, signal?: AbortSignal): Promise<T> {
		return new Promise<T>((resolve, reject) => {
			if (signal?.aborted) return reject(new Dropped());
			const w: Waiting = {
				key,
				priority,
				seq: ++this.seq,
				start: () => {
					signal?.removeEventListener('abort', onAbort);
					this.running++;
					// The turn ends when fn settles, or at the limit if it never does
					let ended = false;
					const end = () => {
						if (ended) return;
						ended = true;
						clearTimeout(limit);
						this.running--;
						this.next();
					};
					const limit = setTimeout(end, this.limitMs);
					fn().then(resolve, reject).finally(end);
				},
				drop: () => reject(new Dropped())
			};
			const onAbort = () => this.drop(key);
			signal?.addEventListener('abort', onAbort, { once: true });
			this.line.push(w);
			this.next();
		});
	}

	/** Takes a request that waits for its turn out of the line; false when none waits under that key */
	drop(key: string): boolean {
		const i = this.line.findIndex((w) => w.key === key);
		if (i < 0) return false;
		for (const w of this.line.splice(i, 1)) w.drop();
		return true;
	}

	/** Moves a waiting request up or down the line */
	reprioritize(key: string, priority: number): void {
		const w = this.line.find((x) => x.key === key);
		if (w) w.priority = priority;
	}

	/** The keys that wait, in the order they will run */
	get waiting(): string[] {
		return this.ordered().map((w) => w.key);
	}

	private ordered(): Waiting[] {
		return [...this.line].sort((a, b) => a.priority - b.priority || a.seq - b.seq);
	}

	private next(): void {
		while (this.running < this.at) {
			const w = this.ordered()[0];
			if (!w) return;
			this.line.splice(this.line.indexOf(w), 1);
			w.start();
		}
	}
}

/** The one line of the page */
export const faxTurns = new Turns();

/** The answers the server gives when a person's turn at drawing waits too long or it is busy */
export function refusedForNow(status: number): boolean {
	return status === 429 || status === 503;
}

/** The wait before asking again: the server's Retry-After, kept between 1 and 20 seconds */
export function retryWait(retryAfter: string | null, fallbackSeconds = 2): number {
	const n = Number(retryAfter);
	const seconds = Number.isFinite(n) && retryAfter !== null && retryAfter.trim() !== '' ? n : fallbackSeconds;
	return Math.min(20, Math.max(1, seconds)) * 1000;
}

/** How often a refused request is asked again before it counts as failed */
export const RETRIES = 4;
