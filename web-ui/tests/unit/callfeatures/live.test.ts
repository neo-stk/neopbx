// @vitest-environment node
/**
 * The live events of parking, conference rooms and hot desking: which
 * events load a page again, and that several in a moment load once.
 */
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { PUSH_WAIT, reloadOnPush, reloadsFor } from '../../../src/lib/callfeatures/live.ts';
import { dispatch } from '../../../src/lib/shell/live-events.svelte.ts';
import { setLivePaused } from '#lib/state/live-updates.svelte.ts';

describe('which pushes load a page again', () => {
	test('each page loads on its own kind, on resync and when the link comes back', () => {
		expect(reloadsFor('parking', { type: 'parking.changed', slot: { id: '3' } })).toBe(true);
		expect(reloadsFor('parking', { type: 'conference.changed' })).toBe(false);
		expect(reloadsFor('hotdesk', { type: 'hotdesk.changed' })).toBe(true);
		expect(reloadsFor('hotdesk', { type: 'call.started' })).toBe(false);
		expect(reloadsFor('conference', { type: 'conference.changed', room: { id: '2' } })).toBe(true);
		for (const kind of ['parking', 'conference', 'hotdesk'] as const) {
			expect(reloadsFor(kind, { type: 'resync' })).toBe(true);
			expect(reloadsFor(kind, { type: 'pbx.link' })).toBe(true);
		}
	});

	test("a room's page loads only for its own room", () => {
		expect(reloadsFor('conference', { type: 'conference.changed', room: { id: '2' } }, '2')).toBe(true);
		expect(reloadsFor('conference', { type: 'conference.changed', room: { id: '5' } }, '2')).toBe(false);
		expect(reloadsFor('conference', { type: 'conference.changed' }, '2')).toBe(false);
		expect(reloadsFor('conference', { type: 'resync' }, '2')).toBe(true);
	});
});

describe('loading on a push', () => {
	beforeEach(() => vi.useFakeTimers());
	afterEach(() => {
		setLivePaused(false);
		vi.useRealTimers();
	});

	test('several changes in a moment load once, and other kinds not at all', async () => {
		const load = vi.fn(() => Promise.resolve());
		const stop = reloadOnPush('parking', load);
		dispatch({ type: 'parking.changed', slot: { id: '3' } });
		dispatch({
			type: 'batch',
			events: [{ type: 'parking.changed', slot: { id: '4' } }, { type: 'call.started' }]
		});
		await vi.advanceTimersByTimeAsync(PUSH_WAIT + 10);
		expect(load).toHaveBeenCalledTimes(1);
		dispatch({ type: 'hotdesk.changed', desk: { device_id: '9' } });
		await vi.advanceTimersByTimeAsync(PUSH_WAIT + 10);
		expect(load).toHaveBeenCalledTimes(1);
		stop();
		dispatch({ type: 'parking.changed', slot: { id: '3' } });
		await vi.advanceTimersByTimeAsync(PUSH_WAIT + 10);
		expect(load).toHaveBeenCalledTimes(1);
	});

	test('a push while live updates are paused loads nothing', async () => {
		const load = vi.fn(() => Promise.resolve());
		const stop = reloadOnPush('hotdesk', load);
		setLivePaused(true);
		dispatch({ type: 'hotdesk.changed', desk: { device_id: '9' } });
		await vi.advanceTimersByTimeAsync(PUSH_WAIT + 10);
		expect(load).not.toHaveBeenCalled();
		stop();
	});

	test('a failed load is left to the page', async () => {
		const load = vi.fn(() => Promise.reject(new Error('down')));
		const stop = reloadOnPush('conference', load, '2');
		dispatch({ type: 'conference.changed', room: { id: '2' } });
		await vi.advanceTimersByTimeAsync(PUSH_WAIT + 10);
		expect(load).toHaveBeenCalledTimes(1);
		stop();
	});
});
