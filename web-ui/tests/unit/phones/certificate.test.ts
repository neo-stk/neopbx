import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import PhonePage from '../../../src/routes/(console)/admin/devices/phones/[id]/+page.svelte';
import phone from '../../fixtures/phones/phone.json';
import { fakeServer, ok } from '../public/fake-server.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: '1' }, url: new URL('http://localhost/admin/devices/phones/1') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/ui/dialogs.svelte.ts', () => ({ confirm: vi.fn(async () => true) }));

const reset = '/api/phones/1/provisioning/reset-certificate';
const label = { name: en.phones.reset_certificate };

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	setCsrfToken('test');
	session.permissions = ['device.view', 'device.edit'];
});

afterEach(() => {
	vi.unstubAllGlobals();
	session.permissions = [];
});

function showPhone() {
	const server = fakeServer();
	server.reply('GET /api/phones/1', ok({ ...phone.data, certificate_bound: true }));
	server.reply(`POST ${reset}`, ok(phone.data));
	render(PhonePage);
	return server;
}

test('a phone editor cannot reset the certificate requirement', async () => {
	showPhone();
	await screen.findByRole('button', { name: en.phones.open_window });
	expect(screen.queryByRole('button', label)).toBeNull();
});

test('an admin confirms the selected phone and resets only the version on screen', async () => {
	session.permissions = [...session.permissions, 'server.config'];
	const server = showPhone();
	const button = await screen.findByRole('button', label);
	vi.mocked(confirm).mockResolvedValueOnce(false);
	await fireEvent.click(button);
	expect(confirm).toHaveBeenCalledWith(
		expect.objectContaining({ message: en.phones.reset_certificate_confirm.replace('{mac}', phone.data.mac) })
	);
	expect(server.posted(`POST ${reset}`)).toHaveLength(0);
	await fireEvent.click(button);
	await screen.findByText(en.phones.reset_certificate_done);
	expect(server.posted(`POST ${reset}`)).toHaveLength(1);
	const request = vi.mocked(fetch).mock.calls.find(([url]) => String(url).endsWith(reset));
	expect(new Headers(request?.[1]?.headers).get('If-Match')).toBe(`"${phone.data.updated_at}"`);
	expect(screen.queryByRole('button', label)).toBeNull();
});
