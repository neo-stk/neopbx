/**
 * Sign-in through the identity provider and the directory, and their
 * settings, against a seeded server (.github/test-stack/up.sh). The stack
 * runs "devseed fake-idp": a fake OpenID Connect provider whose sign-in
 * page has a button per invented person, and a fake LDAP directory. The
 * seed points the provider Fernhill Login and the directory at them.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test identity
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, e2ePassword, stackSecret } from '../roles.ts';
import { confirm, dialog, open, rowMenu, stepUp } from '../people/actions.ts';
import { uniqueName } from '../stack.ts';
import { consoleDrawn } from '../shell/frame.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.skip(!stackSecret('fake_idp_client_secret'), 'needs the fake provider of the test stack');

/** The console's start page has drawn (the shell or web caller is there) */
async function expectConsole(page: Page) {
	await expect(consoleDrawn(page)).toBeVisible({ timeout: 15_000 });
}

/** The toast with this sentence (the live region says it too, out of sight) */
const toastSaying = (page: Page, text: string) => page.locator('.toast-message').filter({ hasText: text });

async function account(page: Page) {
	return (await (await page.request.get(`${UI}/api/me`)).json()) as { data: Record<string, unknown> };
}

test.describe('the sign-in page', () => {
	// The refused password is part of the test; Chromium logs it as a console error too
	test.use({
		role: 'anonymous',
		allowProblems: /http 401: POST .*\/api\/auth\/login|status of 401|\/ws\/sip|WebSocket connection/
	});

	test('signs a new person in through the provider and gives the mapped role', async ({ page }) => {
		await page.goto(`${UI}/login?return=%2Faccount`);
		await page.getByRole('link', { name: 'Sign in with Fernhill Login' }).click();
		// The fake provider's own page
		await page.getByRole('button', { name: 'Nora Vogel' }).click();
		await expectConsole(page);
		await expect(page).toHaveURL(/\/account$/);
		const me = (await account(page)).data;
		expect(me).toMatchObject({
			username: 'nora.vogel',
			identity_source: 'oidc',
			identity_provider_name: 'Fernhill Login'
		});
		expect(me.memberships).toEqual([
			expect.objectContaining({ department_name: 'Support', role: 'manager' })
		]);
		await expect(page.getByText('Fernhill Login (single sign-on)')).toBeVisible();
	});

	test('the buttons and the directory line pass axe, and a refusal is said above the form', async ({
		page
	}) => {
		await page.goto(`${UI}/login`);
		await expect(page.getByRole('link', { name: 'Sign in with Fernhill Login' })).toBeVisible();
		await expect(
			page.getByText('You can also use your company directory username and password.')
		).toBeVisible();
		await expectNoAxeViolations(page);
		await page.goto(`${UI}/login?error=no_account`);
		await expect(page.getByRole('alert')).toContainText(
			'You have no account here yet. Ask an administrator.'
		);
		await expect(page).toHaveURL(/\/login$/);
	});

	test('signs a person in with the directory password on the form', async ({ page }) => {
		await page.goto(`${UI}/login`);
		await page.getByLabel('Username').fill('lena.richter');
		await page.getByLabel('Password', { exact: false }).first().fill(stackSecret('fake_ldap_password'));
		await page.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expectConsole(page);
		const me = (await account(page)).data;
		expect(me).toMatchObject({ username: 'lena.richter', identity_source: 'ldap', has_password: false });
		expect(me.memberships).toEqual([
			expect.objectContaining({ department_name: 'Fernhill IT', role: 'receptionist' })
		]);
	});

	test('a wrong directory password is refused like any wrong password', async ({ page }) => {
		await page.goto(`${UI}/login`);
		await page.getByLabel('Username').fill('paul.schmitt');
		await page.getByLabel('Password', { exact: false }).first().fill('not-the-password');
		await page.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expect(page.getByRole('alert')).toContainText('Wrong username or password.');
	});
});

test.describe('Settings › Single sign-on', () => {
	// The first save asks for the password again: the server answers 403 step_up_required
	test.use({
		role: 'owner',
		allowProblems: /http 403: POST .*\/api\/settings\/oidc\/providers|status of 403/
	});

	test('lists the seeded provider, edits it in the sheet and passes axe', async ({ page }) => {
		await open(page, '/settings?tab=sso', 'Settings');
		const row = page
			.getByRole('list', { name: 'Identity providers' })
			.getByRole('listitem')
			.filter({ hasText: 'Fernhill Login' });
		await expect(row.getByText('On the sign-in page')).toBeVisible();
		await expectNoAxeViolations(page);
		await rowMenu(page, 'Actions for Fernhill Login', 'Edit');
		const sheet = dialog(page, 'Edit provider');
		await expect(sheet.getByText('A secret is stored. Type a new one to replace it.')).toBeVisible();
		await expect(sheet.getByText(/\/api\/auth\/oidc\/callback$/)).toBeVisible();
		await sheet.getByRole('button', { name: 'Test discovery' }).click();
		await expect(
			sheet.getByText(/^Discovery works: issuer http:\/\/127\.0\.0\.1:\d+, 1 signing keys\.$/)
		).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Cancel' }).click();
		await expect(sheet).toBeHidden();
	});

	test('adds a provider after the password, then removes it', async ({ page }) => {
		const name = uniqueName('Partner Login');
		await open(page, '/settings?tab=sso', 'Settings');
		await page.getByRole('button', { name: 'Add provider' }).click();
		const sheet = dialog(page, 'Add provider');
		await sheet.getByRole('textbox', { name: /^Name/ }).fill(name);
		await sheet
			.getByRole('textbox', { name: /^Issuer URL/ })
			.fill('https://login.partner.example/realms/partner');
		await sheet.getByRole('textbox', { name: /^Client ID/ }).fill('neopbx-partner');
		await sheet.getByRole('checkbox', { name: /Show on the sign-in page/ }).uncheck();
		await sheet.getByRole('button', { name: 'Add provider' }).click();
		// The password again, unless this session proved it within the last five minutes
		const saved = toastSaying(page, `${name} saved.`);
		const asked = dialog(page, 'Confirm it is you');
		await expect(saved.or(asked)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(saved).toBeVisible();
		const row = page
			.getByRole('list', { name: 'Identity providers' })
			.getByRole('listitem')
			.filter({ hasText: name });
		await expect(row.getByText('Off', { exact: true })).toBeVisible();
		await rowMenu(page, `Actions for ${name}`, 'Remove…');
		await confirm(page, 'Remove provider', 'Remove');
		await expect(toastSaying(page, `${name} removed.`)).toBeVisible();
		await expect(row).toBeHidden();
	});
});

test.describe('Settings › Directory', () => {
	test.use({ role: 'owner' });

	test('shows the settings without the password and tests a person', async ({ page }) => {
		await open(page, '/settings?tab=directory', 'Settings');
		await expect(page.getByRole('textbox', { name: 'Host' })).toHaveValue('127.0.0.1');
		await page.locator('details#ldap-more > summary').click();
		await expect(page.getByLabel('Service account password')).toHaveValue('');
		await expect(page.getByText('A password is stored. Type a new one to replace it.')).toBeVisible();
		await page.getByLabel('Username to look up').fill('lena.richter');
		await page.getByRole('button', { name: 'Test connection' }).click();
		await expect(page.getByText(/^Found Lena Richter\. Groups: /)).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test.describe('the sync', () => {
		// The first request may ask for the password again
		test.use({ allowProblems: /http 403: POST .*\/api\/settings\/ldap\/sync|status of 403/ });

		test('Sync now says what the directory gives', async ({ page }) => {
			await open(page, '/settings?tab=directory', 'Settings');
			await page.locator('details#ldap-more > summary').click();
			await page.getByRole('button', { name: 'Sync now…' }).click();
			const nothing = page.locator('#ldap-sync').getByText('Everything is up to date.');
			const plan = dialog(page, 'Sync the accounts with the directory?');
			// Asked only when nobody confirmed the password in the last minutes
			const confirmFirst = dialog(page, 'Confirm it is you');
			await expect(confirmFirst.or(nothing).or(plan)).toBeVisible();
			if (await confirmFirst.isVisible()) await stepUp(page, e2ePassword());
			await expect(nothing.or(plan)).toBeVisible();
			if (await plan.isVisible()) {
				await expect(plan.getByText(/People found: \d+\./)).toBeVisible();
				await confirm(page, 'Sync the accounts with the directory?', 'Sync');
				await expect(page.locator('#ldap-sync').getByText('Last sync')).toBeVisible();
			}
		});
	});

	test('a user without the permission does not get the tabs', async ({ browser }) => {
		const ctx = await browser.newContext({ storageState: 'e2e/.auth/manager.json' });
		const page = await ctx.newPage();
		await page.goto(`${UI}/settings?tab=sso`);
		await expect(page.getByRole('link', { name: 'Single sign-on' })).toBeHidden();
		await ctx.close();
	});
});
