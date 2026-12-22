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
		expect(await deleteAll({ ids: ['a', 'b', 'c', 'd'] }, s.send)).toEqual({ deleted: 3, left: 1 });
		expect(s.asked[1]).toEqual({ ids: ['d'] });
	});

	it('sends a filter again until nothing remains, and stops when nothing can be deleted', async () => {
		const filter = { direction: 'inbound', to: '2026-12-07T09:00:00.000Z' };
		const failed = [{ id: 'x', result: 'failed' as const }];
		const s = server([
			{ matched: 300, deleted: 200, remaining: 100, items: [] },
			{ matched: 100, deleted: 99, remaining: 1, items: failed },
			{ matched: 1, deleted: 0, remaining: 1, items: failed }
		]);
		expect(await deleteAll(filter, s.send)).toEqual({ deleted: 299, left: 1 });
		expect(s.asked).toEqual([filter, filter, filter]);
	});
});
