// @vitest-environment node
/**
 * The follow-up list of abandoned queue calls in the web caller (#309): the
 * server's list, handled entries leave at once, and the events that read
 * it again.
 */
import { beforeEach, expect, test, vi } from 'vitest';

const api = vi.hoisted(() => ({ listQueueMissed: vi.fn(), handleQueueMissed: vi.fn() }));
vi.mock('#lib/api/queues.ts', async (original) => ({ ...(await original<object>()), ...api }));

const { QueueMissed } = await import('../../../src/lib/caller/queuemissed.svelte.ts');

const entry = (id: string) => ({
	call_id: id,
	queue: { id: '7', number: '701', name: 'Support' },
	number: '+493023125417',
	name: 'Nordlicht Bäckerei',
	started_at: '2026-12-16T10:00:00.000Z',
	waited_ms: 42000
});

beforeEach(() => {
	vi.resetAllMocks();
	api.listQueueMissed.mockResolvedValue([entry('c1'), entry('c2')]);
	api.handleQueueMissed.mockResolvedValue(undefined);
});

test('the list is the server list', async () => {
	const q = new QueueMissed();
	await q.load();
	expect(q.items.map((m) => m.call_id)).toEqual(['c1', 'c2']);
});

test('a handled entry leaves the list at once and the server hears how', async () => {
	const q = new QueueMissed();
	await q.load();
	api.listQueueMissed.mockResolvedValue([entry('c2')]);
	const done = q.handle(q.items[0]!, true);
	expect(q.items.map((m) => m.call_id)).toEqual(['c2']);
	await done;
	expect(api.handleQueueMissed).toHaveBeenCalledWith('c1', true);
});

test('queue changes, handled entries and a new socket read the list again; other events do not', () => {
	const q = new QueueMissed();
	for (const type of ['queue.missed_handled', 'queue.changed', 'resync'])
		expect(q.changes({ type })).toBe(true);
	for (const type of ['call.ended', 'chat.message', 'parking.changed'])
		expect(q.changes({ type })).toBe(false);
});
