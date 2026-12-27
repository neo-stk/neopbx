// @vitest-environment node
/**
 * The lists a page shows or searches whole come page by page: the server
 * gives at most 500 entries at once.
 */
import { beforeEach, expect, test, vi } from 'vitest';

const client = vi.hoisted(() => ({ api: vi.fn() }));
vi.mock('#lib/api/client.ts', async (original) => ({ ...(await original<object>()), ...client }));

const { listSMSNumbers } = await import('../../src/lib/api/chat.ts');
const { listDetection, listLineDetection } = await import('../../src/lib/api/fax.ts');
const { deviceChoices, extensionChoices } = await import('../../src/lib/api/hotdesk.ts');
const { listExtensions } = await import('../../src/lib/api/phones.ts');
const { allTrunks } = await import('../../src/lib/api/recordings.ts');
const { listWeakPasswords } = await import('../../src/lib/api/security.ts');

const all = Array.from({ length: 1203 }, (_, i) => ({ id: String(i + 1) }));

beforeEach(() => {
	client.api.mockImplementation(
		async (_schema: unknown, _path: string, o: { query: { limit: number; offset?: number } }) => {
			const { limit, offset = 0 } = o.query;
			return { items: all.slice(offset, offset + Math.min(limit, 500)), total: all.length, limit, offset };
		}
	);
});

test.each<[string, () => Promise<unknown>]>([
	['the numbers that take faxes', listDetection],
	['the lines that take faxes', listLineDetection],
	['the accounts with weak passwords', listWeakPasswords],
	['the extensions of the device picker', listExtensions],
	['the extensions of the other pickers', extensionChoices],
	['the devices', deviceChoices],
	['the trunks', allTrunks],
	['the SMS numbers', listSMSNumbers]
])('%s are all there', async (_name, list) => {
	expect(await list()).toEqual(all);
});
