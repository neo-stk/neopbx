// @vitest-environment node
/**
 * Every box of a query comes page by page: a server has a box for every
 * person, more than one page of the API holds (500).
 */
import { beforeEach, expect, test, vi } from 'vitest';

const client = vi.hoisted(() => ({ api: vi.fn() }));
vi.mock('#lib/api/client.ts', async (original) => ({ ...(await original<object>()), ...client }));

const { everyBox } = await import('../../../src/lib/api/fax.ts');

const boxes = Array.from({ length: 1203 }, (_, i) => ({ id: String(i + 1) }));

beforeEach(() => {
	client.api.mockImplementation(
		(_schema: unknown, _path: string, o: { query: { limit: number; offset: number } }) =>
			Promise.resolve({
				items: boxes.slice(o.query.offset, o.query.offset + o.query.limit),
				total: boxes.length,
				limit: o.query.limit,
				offset: o.query.offset
			})
	);
});

test('reads every page and no more', async () => {
	const got = await everyBox({ mine: false });
	expect(got.map((b) => b.id)).toEqual(boxes.map((b) => b.id));
	expect(client.api.mock.calls.map((c) => (c[2] as { query: { offset: number } }).query.offset)).toEqual([
		0, 500, 1000
	]);
});

test('stops on an empty page even when the total says more', async () => {
	client.api.mockResolvedValueOnce({ items: [], total: 9, limit: 500, offset: 0 });
	expect(await everyBox()).toEqual([]);
	expect(client.api).toHaveBeenCalledTimes(1);
});
