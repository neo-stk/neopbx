/** The key by which the server knows a guest again who joins twice from one tab (browser.ts) */
import { afterEach, expect, test, vi } from 'vitest';
import * as api from '../../../src/lib/api/meetings.ts';

afterEach(() => {
	vi.restoreAllMocks();
	sessionStorage.clear();
});

/** The key two joins of a page send that was just loaded */
async function keys(): Promise<string[]> {
	vi.resetModules();
	const sent: string[] = [];
	vi.doMock('#lib/api/meetings.ts', () => ({
		...api,
		joinMeeting: async (_link: string, _name: string, _passcode: string, key: string) => sent.push(key)
	}));
	const { browserDeps } = await import('../../../src/lib/meetings/browser.ts');
	const deps = browserDeps();
	await deps.join('l1', 'Kai', '');
	await deps.join('l1', 'Kai', '');
	return sent;
}

test('a tab sends the same key with each join, also after the page was loaded anew', async () => {
	const [first, again] = await keys();
	expect(first).toMatch(/^[A-Za-z0-9_-]{22,64}$/);
	expect(again).toBe(first);
	expect(await keys()).toEqual([first, first]);
	sessionStorage.clear();
	expect((await keys())[0]).not.toBe(first);
});

test('without storage the key lasts as long as the page', async () => {
	vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
		throw new Error('off');
	});
	vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
		throw new Error('off');
	});
	const [first, again] = await keys();
	expect(first).toMatch(/^[0-9a-f]{48}$/);
	expect(again).toBe(first);
});
