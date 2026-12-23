/**
 * A shared mailbox of a test's own, for tests that change greetings: two
 * tests that run at the same time, or twice, never meet in one mailbox.
 */
import { test as base } from '../fixtures.ts';
import { authFile } from '../roles.ts';
import { keptSession, uniqueName, write } from '../stack.ts';

/** `ownBox` is the id of a new shared mailbox, deleted after the test */
export const test = base.extend<{ ownBox: string }>({
	ownBox: async ({ baseURL }, use) => {
		const owner = await keptSession(baseURL!, authFile('owner'));
		// Seven digits from 5, away from the seed's numbers
		const number = String(5_000_000 + Math.floor(Math.random() * 1_000_000));
		const { id } = await write<{ id: string }>(owner, 'POST', '/api/voicemail/boxes', {
			name: uniqueName('Greetings'),
			number
		});
		await use(id);
		await write(owner, 'DELETE', `/api/voicemail/boxes/${id}`);
		await owner.ctx.dispose();
	}
});
