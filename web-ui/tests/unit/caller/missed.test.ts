// @vitest-environment node
/**
 * The count of missed calls not seen yet comes from the server and is
 * shared by every device of the account: opening Recent marks them seen
 * there, and calls.missed_seen from another device clears the count here.
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

const api = vi.hoisted(() => ({ getMyMissedCalls: vi.fn(), markMyMissedCallsSeen: vi.fn() }));

vi.mock('#lib/api/calls.ts', async (original) => ({ ...(await original<object>()), ...api }));

const { Missed, JOURNAL_DELAY_MS } = await import('../../../src/lib/caller/missed.svelte.ts');

beforeEach(() => {
	vi.resetAllMocks();
	api.getMyMissedCalls.mockResolvedValue({ unseen: 3, seen_at: null });
	api.markMyMissedCallsSeen.mockResolvedValue({ unseen: 0, seen_at: '2026-12-16T10:00:00.000Z' });
});

afterEach(() => vi.useRealTimers());

describe('missed calls not seen yet', () => {
	test('the count is the server count', async () => {
		const m = new Missed();
		await m.load();
		expect(m.unseen).toBe(3);
	});

	test('marking them seen asks the server and takes its answer', async () => {
		const m = new Missed();
		await m.load();
		await m.seen();
		expect(api.markMyMissedCallsSeen).toHaveBeenCalledTimes(1);
		expect(m.unseen).toBe(0);
	});

	test('nothing to mark asks nothing', async () => {
		api.getMyMissedCalls.mockResolvedValue({ unseen: 0, seen_at: null });
		const m = new Missed();
		await m.load();
		await m.seen();
		expect(api.markMyMissedCallsSeen).not.toHaveBeenCalled();
	});

	test('another device marking them seen clears the count', async () => {
		const m = new Missed();
		await m.load();
		m.event({ type: 'calls.missed_seen', missed_calls: { unseen: 0, seen_at: '2026-12-16T10:00:00.000Z' } });
		expect(m.unseen).toBe(0);
	});

	test('a count read before the other device marked them does not bring them back', async () => {
		const m = new Missed();
		let answer: (v: unknown) => void = () => undefined;
		api.getMyMissedCalls.mockReturnValue(new Promise((r) => (answer = r)));
		const loading = m.load();
		m.event({ type: 'calls.missed_seen', missed_calls: { unseen: 0, seen_at: null } });
		answer({ unseen: 3, seen_at: null });
		await loading;
		expect(m.unseen).toBe(0);
	});

	test('a call that ended reads the count again once the journal has it', async () => {
		vi.useFakeTimers();
		const m = new Missed();
		await m.load();
		api.getMyMissedCalls.mockResolvedValue({ unseen: 4, seen_at: null });
		m.event({ type: 'call.ended', call: { id: '9' } });
		expect(m.unseen).toBe(3);
		await vi.advanceTimersByTimeAsync(JOURNAL_DELAY_MS);
		expect(m.unseen).toBe(4);
	});

	test('without an extension the count is 0 and events change nothing', async () => {
		const m = new Missed();
		await m.load();
		m.reset();
		m.event({ type: 'resync' });
		await m.seen();
		expect(m.unseen).toBe(0);
		expect(api.getMyMissedCalls).toHaveBeenCalledTimes(1);
		expect(api.markMyMissedCallsSeen).not.toHaveBeenCalled();
	});
});
