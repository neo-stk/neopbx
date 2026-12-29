/**
 * A person's own devices in the web caller (docs/own-devices.md), signed
 * in as Ben Schulz (e2e_user, extension 301): Your devices on the
 * settings page lists his desk phone, the browser and the desktop app
 * devseed's own-devices step gave him, and this browser ("Chrome on …"
 * from its User-Agent), which became a
 * device of its own when the page asked for its login. He renames and
 * removes what his clients made; the desk phone stays the admin's.
 *
 * Against the server with the simulated Asterisk (E2E_LIVE_URL), a call
 * to Ben that his desk phone answers shows in the browser as "In a call
 * with … on Desk phone." with Take it here, and goes away when it ends.
 * Taking it needs a browser that can register, which the browser call
 * specs (e2e/calls/devices.spec.ts) do against a real Asterisk.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test webcaller/devices
 */
import type { BrowserContext } from '@playwright/test';
import { ALONE_WAIT, holdAlone } from '../alone.ts';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, dialog, nextRequest, open } from '../people/actions.ts';
import { LIVE, LIVE_PASSWORD, endAll, extensionId, makeCall } from '../call-pages/actions.ts';
import { ROLES, UI } from '../roles.ts';
import { signInApi, type ApiSession } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// Without Asterisk the SIP socket is refused; the softphone says so on the page
test.use({ allowProblems: /\/ws\/sip|WebSocket connection/ });

test.describe('Your devices', () => {
	test.use({ role: 'user' });

	test('lists the devices, renames one and removes this browser', async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await open(page, '/phone/settings/devices', 'Devices');
		// Other workers' browsers signed in as Ben add devices of their own
		// meanwhile, so the test looks for its devices instead of counting
		const list = page.getByRole('list', { name: 'Your devices' });
		const desk = list.getByRole('listitem').filter({ hasText: 'Desk phone' });
		await expect(desk).toContainText('Set up by an administrator');
		await expect(desk.getByRole('button', { name: /^Actions for/ })).toHaveCount(0);
		const desktop = list.getByRole('listitem').filter({ hasText: 'Desktop app on fernhill-ben' });
		await expect(desktop).toContainText('Desktop app');
		await expect(desktop).toContainText('Last used');
		// Named from the browser's User-Agent
		const here = list.getByRole('listitem').filter({ hasText: 'This device' });
		await expect(here).toContainText(/Chrome on \w+/);
		await expect(here.locator('.detail')).toHaveText(
			/^This device\. Browser(, (connected|not connected))?\./
		);
		const box = await here.boundingBox();
		expect(box && box.height >= 56).toBe(true);
		const hereName = (await here.locator('.name').textContent())?.trim() ?? '';
		await expectNoAxeViolations(page);

		// Rename the browser devseed made; a second run finds the new name
		const firefox = list.getByRole('listitem').filter({ hasText: /Firefox on Linux|Home laptop/ });
		const before =
			(await firefox.getByRole('button', { name: /^Actions for/ }).getAttribute('aria-label')) ?? '';
		const next = before.includes('Home laptop') ? 'Firefox on Linux' : 'Home laptop';
		await firefox.getByRole('button', { name: /^Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Rename…' }).click();
		const ask = dialog(page, 'Rename device');
		await ask.getByRole('textbox', { name: 'Name' }).fill(next);
		const renamed = nextRequest(page, 'PATCH', /^\/api\/me\/devices\/\d+$/);
		await ask.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await renamed)).toEqual({ name: next });
		await expect(page.getByText(`The device is now called ${next}.`)).toBeVisible();
		await expect(list.getByRole('listitem').filter({ hasText: next })).toHaveCount(1);

		// Remove this browser's own device: confirmation explains this browser stops ringing,
		// and removing it does not say an administrator switched it off
		await here.getByRole('button', { name: /^Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Remove…' }).click();
		const removed = nextRequest(page, 'DELETE', /^\/api\/me\/devices\/\d+$/);
		const askRemove = dialog(page, `Remove ${hereName}?`);
		await expect(askRemove).toContainText('This browser stops ringing');
		await askRemove.getByRole('button', { name: 'Remove', exact: true }).click();
		const id = new URL((await removed).url()).pathname.split('/').pop();
		await expect(page.getByText(`${hereName} was removed.`)).toBeVisible();
		await expect(
			page.getByText('This device was removed. Connect again to make and take calls here.')
		).toBeVisible();
		await expect(page.getByText('Ask an administrator to switch it on.')).toHaveCount(0);
		await expect(list.getByRole('listitem').filter({ hasText: 'This device' })).toHaveCount(0);
		await expect(desk).toHaveCount(1);
		const left = (await (await page.request.get('/api/me/devices?limit=200')).json()) as {
			data: { items: { id: string }[] };
		};
		expect(left.data.items.map((d) => d.id)).not.toContain(id);

		// Clicking Try again requests fresh credentials for a new device
		const creds = nextRequest(page, 'POST', /^\/api\/webcaller\/credentials$/);
		await page.getByRole('button', { name: 'Try again' }).click();
		await creds;
		await expect(list.getByRole('listitem').filter({ hasText: 'This device' })).toHaveCount(1);
	});
});

test.describe('a call on another device', () => {
	test.skip(
		!LIVE || !LIVE_PASSWORD,
		'E2E_LIVE_URL and E2E_LIVE_SECRETS_DIR name no server with a simulated Asterisk'
	);
	test.describe.configure({ mode: 'serial' });
	test.use({ role: 'anonymous', baseURL: LIVE });

	let owner: ApiSession;
	let manager: ApiSession;
	let giveBack = () => {};

	test.beforeAll(async () => {
		test.setTimeout(ALONE_WAIT + 30_000);
		giveBack = await holdAlone('calls of the simulated Asterisk');
		owner = await signInApi(LIVE, ROLES.owner, LIVE_PASSWORD);
		manager = await signInApi(LIVE, ROLES.manager, LIVE_PASSWORD);
		await endAll(owner);
	});

	test.afterAll(async () => {
		await endAll(owner);
		await owner.ctx.dispose();
		await manager.ctx.dispose();
		giveBack();
	});

	async function signIn(context: BrowserContext): Promise<void> {
		const s = await signInApi(LIVE, ROLES.user, LIVE_PASSWORD);
		await context.addCookies((await s.ctx.storageState()).cookies);
		await s.ctx.dispose();
	}

	test('shows the call with Take it here while it lasts', async ({ page, context }) => {
		await signIn(context);
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await page.goto(`${UI}/phone`);
		await expect(page.locator('.np-app')).toBeVisible();
		// Mira Novak (300) calls Ben (301); both desk phones answer after a few seconds
		await makeCall(manager, '301', await extensionId(manager, '300'));
		const banner = page.getByRole('group', { name: 'In a call on your Desk phone' });
		await expect(banner).toContainText('Mira Novak', { timeout: 30_000 });
		// This browser cannot register with a simulated Asterisk, so it cannot take the call
		await expect(banner.getByRole('button', { name: 'Take it here' })).toBeDisabled();
		await expectNoAxeViolations(page);
		await endAll(owner);
		await expect(banner).toHaveCount(0, { timeout: 30_000 });
	});
});
