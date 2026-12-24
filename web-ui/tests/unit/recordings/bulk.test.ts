// @vitest-environment node
import { describe, expect, it } from 'vitest';
import type { RecordingsChoice, RecordingsDeleted } from '#lib/api/recordings.ts';
import { deleteAll } from '#lib/recordings/bulk.ts';

/** A server that answers one request after the other and keeps what it was asked */
function server(answers: RecordingsDeleted[]) {
	const asked: RecordingsChoice[] = [];
	return {
		asked,
		send: (c: RecordingsChoice) => {
			asked.push(c);
			const next = answers.shift();
			return next ? Promise.resolve(next) : Promise.reject(new Error('one request too many'));
		}
	};
}

describe('deleting several recordings', () => {
	it('goes on with those the server did not get to, and counts what stays', async () => {
		const s = server([
			{
				matched: 4,
				deleted: 2,
				remaining: 1,
				items: [
					{ id: 'a', result: 'deleted' },
					{ id: 'b', result: 'forbidden' },
					{ id: 'c', result: 'deleted' },
					{ id: 'd', result: 'pending' }
				]
			},
			{ matched: 1, deleted: 1, remaining: 0, items: [{ id: 'd', result: 'deleted' }] }
		]);
		expect(await deleteAll({ ids: ['a', 'b', 'c', 'd'] }, s.send)).toEqual({
			deleted: 3,
			failed: 0,
			left: 1
		});
		expect(s.asked[1]).toEqual({ ids: ['d'] });
	});

	it('sends a filter again until nothing remains, and stops when nothing can be deleted', async () => {
		const filter = { direction: 'inbound', to: '2026-12-07T09:00:00.000Z' };
		const s = server([
			{ matched: 300, deleted: 200, remaining: 100, items: [] },
			{ matched: 100, deleted: 0, remaining: 100, items: [{ id: 'x', result: 'pending' }] }
		]);
		expect(await deleteAll(filter, s.send)).toEqual({ deleted: 200, failed: 0, left: 100 });
		expect(s.asked).toEqual([filter, filter]);
	});

	it('goes past the ones whose copy cannot be removed, and tries each of them once', async () => {
		const filter = { direction: 'inbound', to: '2026-12-07T09:00:00.000Z' };
		const failed = (n: number) =>
			Array.from({ length: n }, (_, i) => ({ id: `f${i}`, result: 'failed' as const }));
		const s = server([
			{ matched: 350, deleted: 0, remaining: 150, items: failed(200) },
			// They match again, behind the 150 that nobody tried yet
			{ matched: 350, deleted: 150, remaining: 150, items: failed(50) },
			{ matched: 200, deleted: 0, remaining: 0, items: failed(200) }
		]);
		expect(await deleteAll(filter, s.send)).toEqual({ deleted: 150, failed: 200, left: 0 });
		expect(s.asked).toHaveLength(3);
	});
});
