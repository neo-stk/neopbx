/** The page of a person's boxes: another box begins at its newest messages */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { page } from '$app/state';
import ManagePage from '../../../src/routes/(console)/phone/voicemail/manage/+page.svelte';
import messages from '../../fixtures/voicemail/messages.json';
import mine from '../../fixtures/voicemail/my-boxes.json';
import { fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', async () => {
	const { SvelteURL } = await import('svelte/reactivity');
	return { page: { url: new SvelteURL('http://localhost/phone/voicemail/manage') } };
});
vi.mock('$app/navigation', () => ({
	goto: vi.fn(async (to: string) => {
		(page.url as URL).search = new URL(to, 'http://localhost').search;
	})
}));

beforeEach(() => setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]));
afterEach(() => vi.unstubAllGlobals());

test('another box opens on its first page', async () => {
	const server = fakeServer();
	const list = ok({ ...messages.data, total: 120 });
	server.reply('GET /api/voicemail/my-boxes', ok(mine.data), ok(mine.data));
	server.reply('GET /api/voicemail/boxes/6/messages', list, list);
	server.reply('GET /api/voicemail/boxes/10/messages', list, list);
	const offsets = (box: string) =>
		server.sent
			.filter((s) => s.url.startsWith(`/api/voicemail/boxes/${box}/messages`))
			.map((s) => new URL(s.url, 'http://localhost').searchParams.get('offset'));

	render(ManagePage);
	await fireEvent.click(await screen.findByRole('button', { name: en.pagination.next }));
	await waitFor(() => expect(offsets('6')).toEqual(['0', '50']));
	await fireEvent.click(screen.getByText(/Support mailbox/));
	await waitFor(() => expect(offsets('10')).toEqual(['0']));
});
