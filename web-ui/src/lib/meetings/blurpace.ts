/** What the page and its blur worker say to each other, and when a device is too slow for the blur. */

export type ToBlur =
	| { kind: 'start'; turn: number; rate: number }
	/** null: the camera has no picture yet */
	| { kind: 'picture'; turn: number; picture: ImageBitmap | null }
	| { kind: 'stop'; turn: number };

export type FromBlur =
	| { kind: 'next'; turn: number }
	| { kind: 'picture'; turn: number; picture: ImageBitmap }
	| { kind: 'slow'; turn: number }
	| { kind: 'failed'; turn: number; why: string };

/** Below ten pictures a second movement stutters */
export const SLOW_MS = 100;
/** The first pictures take longer: the browser still compiles */
export const WARM_UP_MS = 3000;
/** A short load of the machine does not turn the blur off */
export const WINDOW_MS = 5000;

/** Says once the pictures of the last seconds took too long on average */
export class Pace {
	private began = -1;
	private from = -1;
	private sum = 0;
	private count = 0;

	/** A picture begun at `at` took `took` ms */
	slow(at: number, took: number): boolean {
		if (this.began < 0) this.began = at;
		if (at - this.began < WARM_UP_MS) return false;
		if (this.from < 0) this.from = at;
		this.sum += took;
		this.count++;
		if (at + took - this.from < WINDOW_MS) return false;
		const slow = this.sum / this.count > SLOW_MS;
		this.from = at + took;
		this.sum = this.count = 0;
		return slow;
	}
}
