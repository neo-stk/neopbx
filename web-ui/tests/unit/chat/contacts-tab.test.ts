/** The contacts of Messaging: a search or a filter begins at the first page */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import ContactsTab from '../../../src/routes/(console)/admin/messaging/ContactsTab.svelte';
import { fakeServer, ok } from '../public/fake-server.ts';

const at = '2026-12-01T08:00:00.000Z';
const contact = {
	id: '1',
	department_id: '1',
	channel: 'sms',
	address: '+493023125417',
	name: 'Ada Lang',
	opted_out: false,
	opted_out_at: null,
	created_at: at,
	updated_at: at
};
let server: ReturnType<typeof fakeServer>;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	server = fakeServer();
	const page = ok({ items: [contact], total: 120, limit: 50, offset: 0 });
	server.reply('GET /api/chat/contacts', ...Array.from({ length: 6 }, () => page));
});
afterEach(() => vi.unstubAllGlobals());

const asked = () => server.sent.map((s) => new URL(s.url, 'http://localhost').searchParams);

test('a search and the opted-out filter ask for the first page only', async () => {
	render(ContactsTab);
	const next = await screen.findByRole('button', { name: en.pagination.next });
	await fireEvent.click(next);
	await waitFor(() => expect(asked()).toHaveLength(2));
	expect(asked()[1]!.get('offset')).toBe('50');
	await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'ada' } });
	await waitFor(() => expect(asked()).toHaveLength(3));
	expect(asked()[2]!.get('offset')).toBe('0');

	await fireEvent.click(next);
	await waitFor(() => expect(asked()).toHaveLength(4));
	await fireEvent.click(screen.getByRole('checkbox', { name: en.chat.contacts.only_opted_out }));
	await waitFor(() => expect(asked()).toHaveLength(5));
	expect([asked()[4]!.get('opted_out'), asked()[4]!.get('offset')]).toEqual(['true', '0']);
});
