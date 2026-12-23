/**
 * Hot desking against a seeded server (.github/test-stack/up.sh): the two
 * shared desk phones of extension 290 with Mira logged in at the first,
 * Jonas logged in at the second and out again, a login made elsewhere that
 * the server pushes to the open page, a logout time changed, a
 * new desk phone shared and no longer shared, a simple PIN refused before
 * it is sent, a person setting their own PIN on My status, and who may
 * see the page. The specs change the same desks,
 * so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callfeatures
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUp } from '../people/actions.ts';
import { deleteDevice, extensionId, makeDeskPhone, ownerApi, pick, read, said } from './actions.ts';
import { e2ePassword } from '../roles.ts';
import { write } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test('lists the shared phones, who is logged in and the dial code, and axe finds nothing', async ({
	page
}) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	await expect(page.locator('main tbody tr:not(.spacer)')).toHaveCount(2);
	const window = page.getByRole('row', { name: /Desk by the window/ });
	await expect(window).toContainText('Mira Novak (300)');
	await expect(window).toContainText('Never');
	await expect(window).toContainText('290');
	await expect(page.getByRole('row', { name: /Desk by the door/ })).toContainText('Nobody');
	await expect(page.getByRole('region', { name: 'Logging in by phone' })).toContainText('*77*');
	await expectNoAxeViolations(page);
});

test.describe('the dial code', () => {
	/** A browser session proves the password before the settings change */
	test.use({ allowProblems: /http 403: PATCH .*\/api\/hotdesk\/settings$|status of 403/ });

	test('changes after the password again and goes back', async ({ page }) => {
		await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
		const region = page.getByRole('region', { name: 'Logging in by phone' });
		await page.getByRole('button', { name: 'Change dial code…' }).click();
		const d = dialog(page, 'Logging in by phone');
		await d.getByRole('textbox', { name: /^Dial code/ }).fill('*78*');
		const sent = nextRequest(page, 'PATCH', /^\/api\/hotdesk\/settings$/);
		await d.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toEqual({ dial_code: '*78*' });
		// Unless a step-up of an earlier test still counts
		const done = said(page, 'The dial code was saved.');
		const asked = dialog(page, 'Confirm it is you');
		await expect(asked.or(done).first()).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(done).toBeVisible();
		await expect(region).toContainText('*78*');

		await page.getByRole('button', { name: 'Change dial code…' }).click();
		await d.getByRole('textbox', { name: /^Dial code/ }).fill('*77*');
		await d.getByRole('button', { name: 'Save' }).click();
		await expect(region).toContainText('*77*');
	});
});

test('logs Jonas in at the free desk and out again', async ({ page }) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	await rowMenu(page, 'Actions for Desk by the door', 'Log someone in…');
	const d = dialog(page, 'Log someone in at Desk by the door');
	await pick(d.getByRole('combobox', { name: /^Extension/ }), /^201 /);
	const login = nextRequest(page, 'POST', /^\/api\/hotdesk\/devices\/\d+\/login$/);
	await d.getByRole('button', { name: 'Log in' }).click();
	expect(bodyOf(await login)).toHaveProperty('extension_id');
	await expect(said(page, /is logged in at Desk by the door\./)).toBeVisible();
	const door = page.getByRole('row', { name: /Desk by the door/ });
	await expect(door).toContainText('(201)');

	const logout = nextRequest(page, 'POST', /^\/api\/hotdesk\/devices\/\d+\/logout$/);
	await rowMenu(page, 'Actions for Desk by the door', 'Log out');
	await logout;
	await expect(said(page, 'Desk by the door is logged out.')).toBeVisible();
	await expect(door).toContainText('Nobody');
});

test('shows a login made elsewhere at once, because the server pushes it', async ({ page, baseURL }) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	const door = page.getByRole('row', { name: /Desk by the door/ });
	await expect(door).toContainText('Nobody');
	const desks = await read<{ items: { device_id: string; name: string }[] }>(
		baseURL!,
		'/api/hotdesk/devices'
	);
	const id = desks.items.find((d) => d.name === 'Desk by the door')!.device_id;
	const s = await ownerApi(baseURL!);
	// The page loads by itself only every 30 s: within 10 s only the push
	// over the events socket shows the change.
	await write(s, 'POST', `/api/hotdesk/devices/${id}/login`, {
		extension_id: await extensionId(baseURL!, '201')
	});
	await expect(door).toContainText('(201)', { timeout: 10_000 });
	await write(s, 'POST', `/api/hotdesk/devices/${id}/logout`);
	await expect(door).toContainText('Nobody', { timeout: 10_000 });
});

test('changes the logout time of a desk', async ({ page }) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	await rowMenu(page, 'Actions for Desk by the door', 'Settings…');
	const d = dialog(page, 'Settings of Desk by the door');
	await d.getByLabel(/^Logs out at/).fill('19:30');
	const saved = nextRequest(page, 'PUT', /^\/api\/hotdesk\/devices\/\d+$/);
	await d.getByRole('button', { name: 'Save' }).click();
	expect(bodyOf(await saved)).toEqual({ logout_time: '19:30', idle_calls: 'emergency' });
	const door = page.getByRole('row', { name: /Desk by the door/ });
	await expect(door).toContainText('19:30');

	await rowMenu(page, 'Actions for Desk by the door', 'Settings…');
	await d.getByLabel(/^Logs out at/).fill('18:00');
	await d.getByRole('button', { name: 'Save' }).click();
	await expect(door).toContainText('18:00');

	await rowMenu(page, 'Actions for Desk by the door', 'Settings…');
	await d.getByLabel(/^Logs out at/).clear();
	await d.getByRole('button', { name: 'Save' }).click();
	await expect(door).toContainText('Never');
});

test('says what a desk calls while nobody is logged in', async ({ page }) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	const d = dialog(page, 'Settings of Desk by the door');
	const rule = d.getByRole('combobox', { name: 'While nobody is logged in' });
	for (const [name, value] of [
		[/^Whatever/, 'all'],
		[/^Emergency/, 'emergency']
	] as const) {
		await rowMenu(page, 'Actions for Desk by the door', 'Settings…');
		await pick(rule, name);
		const saved = nextRequest(page, 'PUT', /^\/api\/hotdesk\/devices\/\d+$/);
		await d.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await saved)).toHaveProperty('idle_calls', value);
		await expect(d).toBeHidden();
	}
});

test('shares a new desk phone and stops sharing it', async ({ page, baseURL }) => {
	const id = await makeDeskPhone(baseURL!, '290', 'E2E spare desk');
	try {
		await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
		await page.getByRole('button', { name: 'Share a phone' }).click();
		const d = dialog(page, 'Share a desk phone');
		await pick(d.getByRole('combobox', { name: /^Phone/ }), /E2E spare desk/);
		const shared = nextRequest(page, 'PUT', new RegExp(`^/api/hotdesk/devices/${id}$`));
		await d.getByRole('button', { name: 'Share' }).click();
		await shared;
		await expect(said(page, 'E2E spare desk is shared now.')).toBeVisible();
		await expect(page.getByRole('row', { name: /E2E spare desk/ })).toBeVisible();

		await rowMenu(page, 'Actions for E2E spare desk', 'Stop sharing…');
		await confirm(page, 'Stop sharing the phone?', 'Stop sharing');
		await expect(said(page, 'E2E spare desk is no longer shared.')).toBeVisible();
		await expect(page.getByRole('row', { name: /E2E spare desk/ })).toHaveCount(0);
	} finally {
		await deleteDevice(baseURL!, id);
	}
});

test('a simple PIN is refused before it is sent', async ({ page }) => {
	await open(page, '/admin/devices/hot-desking', /^(Devices|Hot desking)$/);
	let sent = false;
	page.on('request', (r) => {
		if (r.method() === 'PATCH' && r.url().endsWith('/hotdesk')) sent = true;
	});
	await page.getByRole('button', { name: 'Who may log in…' }).click();
	const d = dialog(page, 'Who may log in at shared phones');
	await pick(d.getByRole('combobox', { name: /^Extension/ }), /^202 /);
	await d.getByRole('checkbox', { name: /May log in at shared phones/ }).check();
	await d.getByLabel(/^PIN/).fill('1111');
	await d.getByRole('button', { name: 'Save' }).click();
	await expect(d.getByText(/This PIN is too simple/)).toBeVisible();
	await d.getByRole('button', { name: 'Cancel' }).click();
	expect(sent).toBe(false);
});

test.describe('as Mira, who may log in at shared phones', () => {
	test.use({ role: 'manager' });

	test('sets her own PIN on My status', async ({ page }) => {
		await open(page, '/phone/status', 'Status and forwarding');
		const part = page.getByRole('region', { name: 'PIN for shared phones' });
		await expect(part.getByText(/You have a PIN/)).toBeVisible();
		await part.getByLabel(/^New PIN/).fill('1234');
		await part.getByRole('button', { name: 'Save PIN' }).click();
		await expect(part.getByText(/This PIN is too simple/)).toBeVisible();
		await part.getByLabel(/^New PIN/).fill('80264');
		const saved = nextRequest(page, 'PATCH', /^\/api\/extensions\/\d+\/hotdesk$/);
		await part.getByRole('button', { name: 'Save PIN' }).click();
		expect(bodyOf(await saved)).toEqual({ pin: '80264' });
		await expect(part.getByText('Your PIN was saved.')).toBeVisible();
		await expect(part.getByLabel(/^New PIN/)).toHaveValue('');
		await expectNoAxeViolations(page);
	});
});

test.describe('as a person without device permissions', () => {
	test.use({ role: 'user' });

	test('finds no hot desking page', async ({ page }) => {
		await open(page, '/hot-desking', "You don't have access to this page");
	});
});
