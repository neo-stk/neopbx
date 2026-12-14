import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import PhonePage from '../../../src/routes/(console)/admin/devices/phones/[id]/+page.svelte';
import phone from '../../fixtures/phones/phone.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '1' }, url: new URL('http://localhost/admin/devices/phones/1') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/ui/dialogs.svelte.ts', () => ({ confirm: vi.fn(async () => true) }));

afterEach(() => {
	vi.unstubAllGlobals();
	session.permissions = [];
});

test('deleting a phone sends the version on screen and reports a stale copy', async () => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('test');
	session.permissions = ['device.view', 'device.edit'];
	const server = fakeServer();
	server.reply('GET /api/phones/1', ok(phone.data));
	server.reply('DELETE /api/phones/1', fail(412, 'changed_meanwhile', en.api_errors.changed_meanwhile));
	render(PhonePage);
	await fireEvent.click(await screen.findByRole('button', { name: en.phones.delete_menu }));
	await screen.findByText(en.api_errors.changed_meanwhile);
	const deletes = vi.mocked(fetch).mock.calls.filter(([, options]) => options?.method === 'DELETE');
	expect(deletes).toHaveLength(1);
	expect(new Headers(deletes[0]?.[1]?.headers).get('If-Match')).toBe(`"${phone.data.updated_at}"`);
});
