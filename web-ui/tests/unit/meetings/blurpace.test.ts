import { expect, test } from 'vitest';
import { Pace } from '../../../src/lib/meetings/blurpace.ts';

/** Pictures one after the other, each `took` ms, for `ms`; whether the device was called slow, and when */
function run(pace: Pace, from: number, ms: number, took: number): number | null {
	for (let at = from; at < from + ms; at += Math.max(33, took)) if (pace.slow(at, took)) return at - from;
	return null;
}

test('a device below ten pictures a second is too slow, one above is not', () => {
	expect(run(new Pace(), 0, 60_000, 90)).toBeNull();
	const at = run(new Pace(), 0, 60_000, 130);
	expect(at).toBeGreaterThan(7000);
	expect(at).toBeLessThan(9000);
});

test('neither the start nor a short load counts', () => {
	const pace = new Pace();
	expect(run(pace, 0, 2900, 600)).toBeNull();
	expect(run(pace, 3000, 4000, 40)).toBeNull();
	expect(run(pace, 7000, 900, 300)).toBeNull();
	expect(run(pace, 8000, 30_000, 40)).toBeNull();
	// A load that stays does
	expect(run(pace, 40_000, 30_000, 200)).not.toBeNull();
});
