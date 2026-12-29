/**
 * One owner of the web caller per browser: only the tab that holds the
 * lock registers, rings and plays calls. The others wait for the lock and
 * take over when the owning tab closes, or when a person asks for it
 * (takeOver) while the owner has no call.
 *
 * Web Locks hold the ownership: the browser releases a lock when its tab
 * closes or crashes, so no tab is left as a stale owner. A BroadcastChannel
 * carries the request to hand over. A shared worker cannot own the phone,
 * because WebRTC and the microphone exist only in a page.
 */

export type OwnerState = 'none' | 'owner' | 'elsewhere';

export interface TabOwner {
	readonly state: OwnerState;
	/** Waits until this tab owns the web caller. */
	claim(): Promise<void>;
	/** Gives ownership up; the next waiting tab gets it. */
	release(): void;
	/** Asks the owning tab to let go. */
	takeOver(): void;
	/** fn runs on every change of state. Returns the unsubscribe. */
	onChange(fn: (state: OwnerState) => void): () => void;
	/**
	 * The owner's answer to another tab's takeOver: true lets go (the
	 * softphone stops first). Unset: never.
	 */
	onTakeOverRequest: (() => boolean) | null;
}

export const LOCK_NAME = 'neopbx-web-caller';
export const CHANNEL_NAME = 'neopbx-web-caller';

interface LockManagerLike {
	request(
		name: string,
		opts: { ifAvailable?: boolean; signal?: AbortSignal },
		cb: (lock: unknown) => Promise<void>
	): Promise<void>;
}

export interface OwnerEnv {
	locks: LockManagerLike | null;
	channel: (name: string) => Pick<BroadcastChannel, 'postMessage' | 'onmessage' | 'close'> | null;
}

function browserEnv(): OwnerEnv {
	const locks =
		typeof navigator !== 'undefined' ? ((navigator as { locks?: LockManagerLike }).locks ?? null) : null;
	return {
		locks,
		channel: (name) => (typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel(name) : null)
	};
}

/** The tab owner of this page. Without Web Locks every tab owns it. */
export function tabOwner(env: OwnerEnv = browserEnv()): TabOwner {
	let state: OwnerState = 'none';
	let unlock: (() => void) | null = null;
	let waiting: Promise<void> | null = null;
	let abort: AbortController | null = null;
	/** Goes up with each claim and release: a lock that comes for one given up is let go at once */
	let asked = 0;
	const listeners = new Set<(s: OwnerState) => void>();
	const set = (s: OwnerState) => {
		if (s === state) return;
		state = s;
		for (const fn of listeners) fn(s);
	};
	const channel = env.channel(CHANNEL_NAME);
	const owner: TabOwner = {
		get state() {
			return state;
		},
		onTakeOverRequest: null,
		claim() {
			if (state === 'owner') return Promise.resolve();
			if (waiting) return waiting;
			if (!env.locks) {
				set('owner');
				return Promise.resolve();
			}
			const locks = env.locks;
			const mine = ++asked;
			waiting = new Promise<void>((resolve, reject) => {
				const hold = () =>
					new Promise<void>((done) => {
						if (mine !== asked) return done();
						unlock = done;
						set('owner');
						waiting = null;
						resolve();
					});
				// First try without waiting, to know whether another tab holds it.
				void locks
					.request(LOCK_NAME, { ifAvailable: true }, async (lock) => {
						if (lock) return hold();
						if (mine !== asked) return;
						set('elsewhere');
						abort = new AbortController();
						void locks
							.request(LOCK_NAME, { signal: abort.signal }, () => hold())
							.catch((err: unknown) => {
								if (mine === asked) waiting = null;
								if ((err as { name?: string })?.name !== 'AbortError') reject(err);
							});
					})
					.catch((err: unknown) => {
						if (mine === asked) waiting = null;
						reject(err);
					});
			});
			return waiting;
		},
		release() {
			asked++;
			abort?.abort();
			abort = null;
			waiting = null;
			const u = unlock;
			unlock = null;
			set('none');
			u?.();
		},
		takeOver() {
			channel?.postMessage({ type: 'take_over' });
		},
		onChange(fn) {
			listeners.add(fn);
			return () => listeners.delete(fn);
		}
	};
	if (channel) {
		channel.onmessage = (e: MessageEvent) => {
			const data = e.data as { type?: string } | null;
			if (data?.type === 'take_over' && state === 'owner' && owner.onTakeOverRequest?.()) {
				// Let go, then queue up again behind the tab that asked.
				owner.release();
				void owner.claim().catch(() => undefined);
			}
		};
	}
	return owner;
}
