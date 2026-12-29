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
		expect(await deleteAll(['a', 'b', 'c', 'd'], s.send)).toEqual({
			deleted: 3,
			failed: 0,
			left: 1
		});
		expect(s.asked[1]).toEqual({ ids: ['d'] });
	});

	it('sends only the confirmed ids, even across batches and retries', async () => {
		const ids = Array.from({ length: 201 }, (_, i) => String(i));
		const s = server([
			{ matched: 200, deleted: 199, remaining: 1, items: [{ id: '199', result: 'pending' }] },
			{ matched: 1, deleted: 0, remaining: 0, items: [{ id: '199', result: 'failed' }] },
			{ matched: 1, deleted: 1, remaining: 0, items: [{ id: '200', result: 'deleted' }] }
		]);
		expect(await deleteAll(ids, s.send)).toEqual({ deleted: 200, failed: 1, left: 0 });
		expect(s.asked).toEqual([{ ids: ids.slice(0, 200) }, { ids: ['199'] }, { ids: ['200'] }]);
	});

	it('says how many are deleted when the connection drops between two parts, and nothing when none is', async () => {
		const ids = Array.from({ length: 201 }, (_, i) => String(i));
		const s = server([{ matched: 200, deleted: 200, remaining: 0, items: [] }]);
		expect(await deleteAll(ids, s.send)).toEqual({
			deleted: 200,
			failed: 0,
			left: 1,
			stopped: new Error('one request too many')
		});
		await expect(deleteAll(ids, server([]).send)).rejects.toThrow('one request too many');
	});
});
