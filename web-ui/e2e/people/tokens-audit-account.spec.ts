/**
 * API tokens, Audit log, Your account and Settings › Sign-in, as an owner,
 * against the fixture server's sample data (tests/fixtures/accounts).
 * Steps in actions.ts.
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, createToken, dialog, nextRequest, open, rowMenu, stepUp } from './actions.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES !== '1', 'the sample data is the fixture server’s');

test.describe('API tokens', () => {
	test.use({ allowProblems: [/http 403: POST .*\/api\/tokens$|status of 403/] });

	test('lists the tokens with what they may do, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/settings/integrations/tokens', 'Settings');
		await expect(page.getByRole('row', { name: /Backup script/ })).toContainText('All my permissions');
		await expect(page.getByRole('row', { name: /Wallboard/ })).toContainText('2 permissions');
		await expectNoAxeViolations(page);
	});

	test('a scoped token is sent with its permissions after the step-up and its secret is shown once', async ({
		page
	}) => {
		await open(page, '/admin/settings/integrations/tokens', 'Settings');
		await createToken(page, 'Reports export', ['Run reports']);
		const sent = nextRequest(page, 'POST', /^\/api\/tokens$/);
		await stepUp(page, 'correct horse');
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Reports export',
			full: false,
			permissions: ['report.view'],
			read_only: false
		});
		const sheet = dialog(page, 'Token created');
		await expect(sheet.getByText('Copy the token now. It is not shown again.')).toBeVisible();
		await expect(sheet.getByText('npt_9nwgttgvh6y3_example-token-not-real')).toBeVisible();
		await expect(sheet.getByRole('button', { name: /Copy/ })).toBeVisible();
	});

	test("Everyone's goes into the address and asks the server for all", async ({ page }) => {
		await open(page, '/admin/settings/integrations/tokens', 'Settings');
		// Click to call on the same page lists the person's own tokens too: wait for the one with all=1
		const sent = page.waitForRequest(
			(r) =>
				r.method() === 'GET' &&
				new URL(r.url()).pathname === '/api/tokens' &&
				new URL(r.url()).searchParams.get('all') === '1'
		);
		await page.getByRole('button', { name: "Everyone's" }).click();
		await sent;
		await expect(page).toHaveURL(/\/admin\/settings\/integrations\?tokens=all#api-tokens$/);
	});

	test('revoke asks first', async ({ page }) => {
		await open(page, '/admin/settings/integrations/tokens', 'Settings');
		await rowMenu(page, 'Actions for Wallboard', 'Revoke…');
		const sent = nextRequest(page, 'DELETE', /^\/api\/tokens\/[a-z0-9]+$/);
		await confirm(page, 'Revoke this token?', 'Revoke');
		await sent;
		await expect(page.getByText('Wallboard revoked.')).toBeVisible();
	});
});

test.describe('Audit log', () => {
	test('the area filter asks the server for the actions under it; an entry opens with its details', async ({
		page
	}) => {
		await open(page, '/admin/settings/logs', 'Settings');
		await expect(page.getByText('21 entries')).toBeVisible();
		await expect(page.getByRole('table', { name: 'Audit log' }).getByRole('row')).toHaveCount(11);
		const sent = nextRequest(page, 'GET', /^\/api\/audit-log$/);
		await page.getByRole('combobox', { name: 'Area' }).selectOption({ label: 'Roles' });
		expect(new URL((await sent).url()).searchParams.get('action')).toBe('role.');
		await expect(page).toHaveURL(/area=role/);

		await page
			.getByRole('button', { name: /ago|Just now|Dec/ })
			.first()
			.click();
		const sheet = page.getByRole('dialog');
		await expect(sheet.getByRole('heading', { name: 'Details' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('Your account', () => {
	test('profile saves the name; axe finds nothing', async ({ page }) => {
		await open(page, '/account', 'Your account');
		await page.getByLabel('First name').fill('Erika M.');
		const sent = nextRequest(page, 'PATCH', /^\/api\/me$/);
		await page.getByRole('button', { name: 'Save profile' }).click();
		expect(bodyOf(await sent)).toMatchObject({ first_name: 'Erika M.' });
		await expect(page.getByText('Profile saved.')).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a new password typed twice differently is refused at the field', async ({ page }) => {
		await open(page, '/account', 'Your account');
		await page.getByLabel('Current password').fill('correct horse');
		await page.getByLabel('New password', { exact: true }).fill('a much longer one');
		await page.getByLabel('New password again').fill('a different one');
		await page.getByRole('button', { name: 'Change password' }).click();
		await expect(page.getByText('The two passwords are not the same.')).toBeVisible();
	});

	test('setting up the second factor shows the QR code and the key', async ({ page }) => {
		await open(page, '/account', 'Your account');
		await page.getByRole('button', { name: 'Set up' }).click();
		await expect(page.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible();
		await expect(page.getByText('JBSWY3DPEHPK3PXP')).toBeVisible();
		await page.getByLabel('Code from the app').fill('12');
		await page.getByRole('button', { name: 'Turn on' }).click();
		await expect(page.getByText('Enter the 6 digits the app shows.')).toBeVisible();
	});

	test('sessions name the browser and mark this one', async ({ page }) => {
		await open(page, '/account', 'Your account');
		const sessions = page.getByRole('list', { name: 'Sessions' });
		await expect(sessions.getByText('This browser')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Sign out everywhere…' })).toBeVisible();
	});
});

test.describe('Settings › Sign-in', () => {
	test.use({
		allowProblems: [/http 403: (PATCH .*\/settings\/accounts|POST .*\/auth\/step-up)|status of 403/]
	});

	test('a changed value is saved in seconds after the password is given again', async ({ page }) => {
		await open(page, '/settings?tab=signin', 'Settings');
		await expectNoAxeViolations(page);
		await page.getByLabel('Sign out after idle minutes').fill('45');
		await expect(page.getByText('1 unsaved change')).toBeVisible();
		await page.getByRole('button', { name: 'Save changes' }).click();
		await stepUp(page, 'wrong one');
		await expect(dialog(page, 'Confirm it is you').getByText('The password or code is wrong.')).toBeVisible();
		const sent = nextRequest(page, 'PATCH', /^\/api\/settings\/accounts$/);
		await stepUp(page, 'correct horse');
		expect(bodyOf(await sent)).toEqual({ session_idle_seconds: 2700 });
		await expect(page.getByText(/^Saved: Sign out after idle minutes/)).toBeVisible();
	});

	test('General has the multi-company switch', async ({ page }) => {
		await open(page, '/settings', 'Settings');
		await openMore(page, 'More general settings');
		await expect(page.getByRole('checkbox', { name: 'Multi-company mode' })).not.toBeChecked();
	});
});
