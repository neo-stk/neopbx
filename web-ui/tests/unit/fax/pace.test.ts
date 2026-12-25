// @vitest-environment node
/**
 * How a running fax moves between two messages (src/lib/fax/pace.ts). The
 * apps draw the same: apps/mobile/test/features/fax/fax_pace_test.dart has
 * the same table.
 */
import { describe, expect, test } from 'vitest';
import { faxShare, leftOf, pageShare, paceOf, type Pace } from '../../../src/lib/fax/pace.ts';

const pace = (over: Partial<Pace>): Pace => ({
	page: 1,
	pagesDone: 0,
	elapsedMs: 0,
	estimateMs: 40_000,
	leftMs: 0,
	at: 1_000,
	...over
});

describe('a page that goes over', () => {
	test.each([
		// elapsed as the server said it, ms since it came, the share
		['at its start', 0, 0, 0],
		['a quarter in', 10_000, 0, 0.25],
		['the same, half of it since the message', 5_000, 5_000, 0.25],
		['still even at 85 percent', 34_000, 0, 0.85],
		['at its estimate it has slowed', 40_000, 0, 0.945],
		['twice as long as it should', 80_000, 0, 0.99],
		['an hour late it still is not over', 3_600_000, 0, 0.99]
	])('%s', (_, elapsedMs, since, want) => {
		expect(pageShare(pace({ elapsedMs }), 1_000 + since)).toBeCloseTo(want, 2);
	});

	test('never goes back and never ends on its own', () => {
		let before = -1;
		for (let ms = 0; ms < 400_000; ms += 250) {
			const share = pageShare(pace({}), 1_000 + ms);
			expect(share).toBeGreaterThanOrEqual(before);
			expect(share).toBeLessThan(1);
			before = share;
		}
	});

	test('without a size or a page nothing is guessed', () => {
		expect(pageShare(pace({ estimateMs: 0 }), 60_000)).toBe(0);
		expect(pageShare(pace({ page: 0 }), 60_000)).toBe(0);
	});

	test('a clock that stands behind the message counts as its moment', () => {
		expect(pageShare(pace({ elapsedMs: 10_000 }), 0)).toBeCloseTo(0.25);
	});
});

describe('the bar of a fax', () => {
	test('has the pages over and the share of the one going', () => {
		expect(faxShare(pace({ page: 3, pagesDone: 2, elapsedMs: 20_000 }), 4, 1_000)).toBeCloseTo(2.5 / 4);
		// The last page: over only when the server says so
		expect(faxShare(pace({ page: 4, pagesDone: 3, elapsedMs: 900_000 }), 4, 1_000)).toBeLessThan(1);
		expect(faxShare(pace({ page: 4, pagesDone: 4 }), 4, 1_000)).toBe(1);
	});

	test('shows the page alone while nobody knows how many come', () => {
		expect(faxShare(pace({ page: 2, pagesDone: 1, elapsedMs: 10_000 }), 0, 1_000)).toBeCloseTo(0.25);
		// Over, and the next one not named yet
		expect(faxShare(pace({ page: 2, pagesDone: 2 }), 0, 1_000)).toBe(1);
	});
});

describe('the time left', () => {
	test.each([
		[200_000, { words: 'minutes', count: 3 }],
		[91_000, { words: 'minutes', count: 2 }],
		[70_000, { words: 'minute' }],
		[40_000, { words: 'under_minute' }],
		[9_000, { words: 'seconds' }],
		[0, null]
	])('%i ms', (leftMs, want) => {
		expect(leftOf(pace({ leftMs, estimateMs: Math.min(leftMs, 40_000) }), 1_000)).toEqual(want);
	});

	test('runs down, but the pages to come still wait behind a slow one', () => {
		// 40 s for this page and 120 s after it
		const p = pace({ leftMs: 160_000 });
		expect(leftOf(p, 1_000 + 60_000)).toEqual({ words: 'minutes', count: 2 });
		expect(leftOf(p, 1_000 + 600_000)).toEqual({ words: 'minutes', count: 2 });
		// Nothing after this page: a slow one has a few seconds left
		expect(leftOf(pace({ leftMs: 40_000 }), 1_000 + 600_000)).toEqual({ words: 'seconds' });
	});
});

test('what the server sent counts from the moment it came', () => {
	const m = { page: 1, pages_done: 0, page_elapsed_ms: 5, page_estimate_ms: 10, left_ms: 5 };
	const first = paceOf(m);
	expect(paceOf(m).at).toBe(first.at);
	// A server from before the members: nothing moves
	expect(pageShare(paceOf({ page: 1 }), 1e9)).toBe(0);
});
