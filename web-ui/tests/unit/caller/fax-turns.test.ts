// @vitest-environment node
/**
 * The page's one line at the server's fax drawing (#1540): one request at
 * a time, what matters most first, a request that is no longer wanted out
 * of the line, and a page the server refuses for now asked again after
 * its Retry-After, a few times, before it counts as failed.
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { PRIORITY, faxPictures } from '../../../src/lib/fax/pictures.svelte.ts';
import { RETRIES, TURN_LIMIT_MS, Turns, retryWait } from '../../../src/lib/fax/turns.ts';

/** A promise one resolves by hand */
function gate() {
	let open = () => {};
	const p = new Promise<void>((r) => (open = r));
	return { p, open };
}

describe('the line', () => {
	test('runs one at a time, the lowest priority first, then in the order asked', async () => {
		const turns = new Turns();
		const ran: string[] = [];
		const first = gate();
		const all = [
			turns.take('a', 2, async () => {
				ran.push('a');
				await first.p;
			}),
			turns.take('b', 3, async () => void ran.push('b')),
			turns.take('c', 2, async () => void ran.push('c')),
			turns.take('d', 1, async () => void ran.push('d'))
		];
		expect(ran).toEqual(['a']);
		expect(turns.waiting).toEqual(['d', 'c', 'b']);
		first.open();
		await Promise.all(all);
		expect(ran).toEqual(['a', 'd', 'c', 'b']);
	});

	test('a request that is no longer wanted leaves the line, and one moved up runs sooner', async () => {
		const turns = new Turns();
		const ran: string[] = [];
		const first = gate();
		const a = turns.take('a', 1, () => first.p.then(() => void ran.push('a')));
		const b = turns.take('b', 2, async () => void ran.push('b'));
		const c = turns.take('c', 3, async () => void ran.push('c'));
		const stop = new AbortController();
		const d = turns.take('d', 2, async () => void ran.push('d'), stop.signal);
		expect(turns.drop('b')).toBe(true);
		stop.abort();
		turns.reprioritize('c', 0);
		first.open();
		await a;
		await c;
		await expect(b).rejects.toThrow('left the line');
		await expect(d).rejects.toThrow('left the line');
		expect(ran).toEqual(['a', 'c']);
	});

	test('a request that never settles holds the line only up to the limit', async () => {
		vi.useFakeTimers();
		try {
			const turns = new Turns();
			const ran: string[] = [];
			void turns.take('hangs', 1, () => new Promise<void>(() => void ran.push('hangs')));
			const next = turns.take('next', 2, async () => void ran.push('next'));
			await vi.advanceTimersByTimeAsync(TURN_LIMIT_MS - 1);
			expect(ran).toEqual(['hangs']);
			await vi.advanceTimersByTimeAsync(1);
			await next;
			expect(ran).toEqual(['hangs', 'next']);
		} finally {
			vi.useRealTimers();
		}
	});

	test("waits the server's Retry-After, kept between 1 and 20 seconds", () => {
		expect(retryWait('5')).toBe(5000);
		expect(retryWait('0')).toBe(1000);
		expect(retryWait('600')).toBe(20_000);
		expect(retryWait(null, 4)).toBe(4000);
		expect(retryWait('soon')).toBe(2000);
	});
});

describe('the pictures under the limit', () => {
	let answers: (() => Response)[];
	let asked: string[];

	beforeEach(() => {
		vi.useFakeTimers();
		answers = [];
		asked = [];
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				asked.push(url);
				const next = answers.shift();
				return next ? next() : ({ ok: true, status: 200, blob: async () => 'png' } as unknown as Response);
			})
		);
		URL.createObjectURL = () => 'blob:x';
		URL.revokeObjectURL = () => undefined;
		faxPictures.forget();
	});

	afterEach(() => {
		faxPictures.forget();
		vi.useRealTimers();
		vi.unstubAllGlobals();
	});

	const busy = (status: number, after: string) =>
		({ ok: false, status, headers: new Headers({ 'Retry-After': after }) }) as unknown as Response;

	test("a page refused for now is asked again after the server's wait, and then drawn", async () => {
		answers.push(() => busy(429, '3'));
		const done = faxPictures.load('7', 1, 640, PRIORITY.big);
		await vi.advanceTimersByTimeAsync(0);
		expect(asked).toHaveLength(1);
		await vi.advanceTimersByTimeAsync(2900);
		expect(asked).toHaveLength(1);
		await vi.advanceTimersByTimeAsync(200);
		await done;
		expect(asked).toHaveLength(2);
		expect(faxPictures.url('7', 1, 640)).toBe('blob:x');
		expect(faxPictures.failed('7', 1, 640)).toBe(false);
	});

	test('a page refused every time counts as failed after a few tries, and Try again asks anew', async () => {
		for (let i = 0; i <= RETRIES; i++) answers.push(() => busy(503, '1'));
		const done = faxPictures.load('7', 2, 640);
		await vi.advanceTimersByTimeAsync(10_000);
		await done;
		expect(asked).toHaveLength(RETRIES + 1);
		expect(faxPictures.failed('7', 2, 640)).toBe(true);
		await faxPictures.retry('7', 2, 640);
		expect(faxPictures.url('7', 2, 640)).toBe('blob:x');
	});

	test('a page whose fetch hangs is stopped at the limit and asked again, and the line moves on', async () => {
		let calls = 0;
		const stopped: boolean[] = [];
		vi.stubGlobal(
			'fetch',
			vi.fn((url: string, init: RequestInit) => {
				asked.push(url);
				if (++calls > 1)
					return Promise.resolve({ ok: true, status: 200, blob: async () => 'png' } as unknown as Response);
				// The first try never answers until it is stopped
				return new Promise((_, reject) =>
					init.signal?.addEventListener('abort', () => {
						stopped.push(true);
						reject(new DOMException('stopped', 'AbortError'));
					})
				);
			})
		);
		const one = faxPictures.load('7', 1, 640, PRIORITY.big);
		const two = faxPictures.load('7', 2, 640, PRIORITY.shown);
		await vi.advanceTimersByTimeAsync(TURN_LIMIT_MS + 30_000);
		await Promise.all([one, two]);
		expect(stopped).toEqual([true]);
		expect(faxPictures.url('7', 1, 640)).toBe('blob:x');
		expect(faxPictures.url('7', 2, 640)).toBe('blob:x');
	});

	test('a page the network fails is asked again and then says it failed, never stays blank', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				asked.push(url);
				throw new TypeError('Failed to fetch');
			})
		);
		const done = faxPictures.load('7', 3, 640, PRIORITY.big);
		await vi.advanceTimersByTimeAsync(60_000);
		await done;
		expect(asked).toHaveLength(RETRIES + 1);
		expect(faxPictures.failed('7', 3, 640)).toBe(true);
	});

	test('a refused page asked again keeps the place a page in view gave it', async () => {
		const held = gate();
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				asked.push(url);
				if (asked.length === 1) return busy(429, '1');
				if (asked.length === 2) await held.p;
				return { ok: true, status: 200, blob: async () => 'png' } as unknown as Response;
			})
		);
		// Page 5 is read ahead and refused; it comes into view while it waits to be asked again
		void faxPictures.load('7', 5, 1200, PRIORITY.ahead);
		await vi.advanceTimersByTimeAsync(0);
		void faxPictures.load('7', 5, 1200, PRIORITY.big);
		void faxPictures.load('7', 6, 320, PRIORITY.shown);
		void faxPictures.load('7', 7, 320, PRIORITY.shown);
		await vi.advanceTimersByTimeAsync(1000);
		held.open();
		await vi.advanceTimersByTimeAsync(0);
		expect(asked.map((u) => /pages\/(\d+)/.exec(u)?.[1])).toEqual(['5', '6', '5', '7']);
	});

	test('the page in view goes before pages that left the view, which leave the line', async () => {
		const held = gate();
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				asked.push(url);
				// The first page is being drawn while the person scrolls
				if (asked.length === 1) await held.p;
				return { ok: true, status: 200, blob: async () => 'png' } as unknown as Response;
			})
		);
		void faxPictures.load('7', 1, 320, PRIORITY.shown);
		await vi.advanceTimersByTimeAsync(0);
		// A fast scroll: pages 2 to 4 come into view and go again, then page 9 is the one in view
		for (const p of [2, 3, 4]) void faxPictures.load('7', p, 320, PRIORITY.shown);
		for (const p of [2, 3, 4]) faxPictures.drop('7', p, 320);
		void faxPictures.load('7', 10, 1200, PRIORITY.ahead);
		const nine = faxPictures.load('7', 9, 1200, PRIORITY.big);
		held.open();
		await nine;
		await vi.advanceTimersByTimeAsync(0);
		expect(asked.map((u) => /pages\/(\d+)/.exec(u)?.[1])).toEqual(['1', '9', '10']);
	});
});
