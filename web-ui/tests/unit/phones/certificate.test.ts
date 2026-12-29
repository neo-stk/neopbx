import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import PhonePage from '../../../src/routes/(console)/admin/devices/phones/[id]/+page.svelte';
import phone from '../../fixtures/phones/phone.json';
import provisioning from '../../fixtures/phones/provisioning.json';
import vendors from '../../fixtures/phones/vendors.json';
import { fail, fakeServer, ok } from '../public/fake-server.ts';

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

type Changes = Partial<typeof phone.data> & { warnings?: { code: string; message: string }[] };

function showPhone(allowed = false, response = ok(phone.data), changes: Changes = {}) {
	const server = fakeServer();
	server.reply('GET /api/provisioning/vendors', ok(vendors.data));
	server.reply(
		'GET /api/phones/1',
		ok({ ...phone.data, certificate_bound: true, can_reset_certificate: allowed, ...changes })
	);
	server.reply(`POST ${reset}`, response);
	render(PhonePage);
	return server;
}

async function openMore() {
	await fireEvent.click(await screen.findByRole('button', { name: en.extensions.more }));
	await screen.findByRole('menuitem', { name: en.phones.rotate_menu });
}

test('a phone editor cannot reset the certificate requirement', async () => {
	showPhone(true);
	await openMore();
	expect(screen.queryByRole('menuitem', label)).toBeNull();
});

test('system settings and editing another department do not offer phone actions here', async () => {
	session.permissions = [...session.permissions, 'server.config'];
	showPhone(false, ok(phone.data), { can_edit: false });
	await screen.findByText(en.phones.facts_title);
	for (const name of [en.phones.reboot_menu, en.phones.open_window, en.extensions.more]) {
		expect(screen.queryByRole('button', { name })).toBeNull();
	}
});

test('More keeps the URL confirmation and switches redirect actions after each change', async () => {
	const server = showPhone();
	const path = '/api/phones/1/redirect';
	server.reply(`POST ${path}`, ok({ ...phone.data, redirect: 'yealink-rps' }));
	server.reply(`DELETE ${path}`, ok(phone.data));
	await screen.findByRole('button', { name: en.phones.open_window });
	expect(screen.getByRole('button', { name: en.phones.reboot_menu })).toBeTruthy();
	expect(screen.queryByRole('button', { name: en.phones.rotate_menu })).toBeNull();
	await openMore();
	vi.mocked(confirm).mockResolvedValueOnce(false);
	await fireEvent.click(screen.getByRole('menuitem', { name: en.phones.rotate_menu }));
	expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ message: en.phones.rotate_confirm }));
	expect(server.posted('POST /api/phones/1/provisioning/rotate')).toHaveLength(0);
	await openMore();
	expect(screen.queryByRole('menuitem', { name: en.phones.redirect_remove })).toBeNull();
	await fireEvent.click(screen.getByRole('menuitem', { name: en.phones.redirect_set }));
	await screen.findByText(en.phones.redirect_set_done);
	await openMore();
	expect(screen.queryByRole('menuitem', { name: en.phones.redirect_set })).toBeNull();
	await fireEvent.click(screen.getByRole('menuitem', { name: en.phones.redirect_remove }));
	await screen.findByText(en.phones.redirect_removed_done);
	expect(server.posted(`POST ${path}`)).toHaveLength(1);
	expect(server.posted(`DELETE ${path}`)).toHaveLength(1);
});

test('a new URL says how the phone gets it, and a phone that waits for its window says so until it is open', async () => {
	const warnings = [{ code: 'window_closed', message: en.phones.reason_window_closed }];
	const server = showPhone(false, ok(phone.data), { warnings });
	server.reply('POST /api/phones/1/provisioning/rotate', ok({ ...provisioning.data, redirect_error: null }));
	server.reply('POST /api/phones/1/provisioning/window', ok(phone.data));
	await screen.findAllByText(en.phones.reason_window_closed);
	vi.mocked(confirm).mockResolvedValueOnce(true);
	await openMore();
	await fireEvent.click(screen.getByRole('menuitem', { name: en.phones.rotate_menu }));
	await screen.findByText(`${en.phones.rotate_done} ${en.phones.rotate_next}`);
	await fireEvent.click(screen.getByRole('button', { name: en.phones.open_window }));
	await screen.findByText(en.phones.window_done);
	expect(screen.queryByText(en.phones.reason_window_closed)).toBeNull();
});

test('More leaves out redirect for a vendor without that service', async () => {
	showPhone(false, ok(phone.data), { vendor: 'fanvil' });
	await openMore();
	expect(screen.getAllByRole('menuitem')).toHaveLength(1);
});

test('a stale reset explains how to reload without retrying it', async () => {
	session.permissions = [...session.permissions, 'server.config'];
	const server = showPhone(true, fail(412, 'changed_meanwhile', en.api_errors.changed_meanwhile));
	await openMore();
	await fireEvent.click(screen.getByRole('menuitem', label));
	await screen.findByText(en.api_errors.changed_meanwhile);
	expect(server.posted(`POST ${reset}`)).toHaveLength(1);
	expect(screen.queryByText(en.phones.reset_certificate_done)).toBeNull();
});

test('an admin confirms the selected phone and resets only the version on screen', async () => {
	session.permissions = [...session.permissions, 'server.config'];
	const server = showPhone(true);
	await openMore();
	vi.mocked(confirm).mockResolvedValueOnce(false);
	await fireEvent.click(screen.getByRole('menuitem', label));
	expect(confirm).toHaveBeenCalledWith(
		expect.objectContaining({ message: en.phones.reset_certificate_confirm.replace('{mac}', phone.data.mac) })
	);
	expect(server.posted(`POST ${reset}`)).toHaveLength(0);
	await openMore();
	await fireEvent.click(screen.getByRole('menuitem', label));
	await screen.findByText(en.phones.reset_certificate_done);
	expect(server.posted(`POST ${reset}`)).toHaveLength(1);
	const request = vi.mocked(fetch).mock.calls.find(([url]) => String(url).endsWith(reset));
	expect(new Headers(request?.[1]?.headers).get('If-Match')).toBe(`"${phone.data.updated_at}"`);
	await openMore();
	expect(screen.queryByRole('menuitem', label)).toBeNull();
});

test('an open preview shows the files as they are after a change', async () => {
	const server = showPhone();
	const files = (content: string) => ok({ files: [{ name: 'phone.cfg', content, warnings: [] }] });
	server.reply('GET /api/phones/1/config', files('url = old'));
	server.reply('POST /api/phones/1/provisioning/rotate', ok({ ...provisioning.data, redirect_error: null }));
	const title = await screen.findByText(en.phones.preview_title);
	const details = title.closest('details')!;
	details.open = true;
	await fireEvent(details, new Event('toggle'));
	await screen.findByText(/url = old/);
	server.reply('GET /api/phones/1/config', files('url = new'));
	await openMore();
	await fireEvent.click(screen.getByRole('menuitem', { name: en.phones.rotate_menu }));
	await screen.findByText(/url = new/);
	expect(screen.queryByText(/url = old/)).toBeNull();
});
