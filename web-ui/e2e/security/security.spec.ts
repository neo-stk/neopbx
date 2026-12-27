/**
 * Security against a seeded server (.github/test-stack/up.sh), as its
 * owner: the seeded blocked and allowed addresses, a network blocked with
 * an end and removed again after a step-up, a block that keeps a remote
 * site out lifted on Admin Home, an address checked, the
 * thresholds saved and put back, a feed added and removed, the events of
 * the automatic blocks, the password rules, and a department's own call
 * limits; the page closed to a manager. The browser comes from the
 * loopback address, which no entry can block. The tests share the server,
 * so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test security
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import {
	answerStepUps,
	askForPassword,
	confirm,
	dialog,
	nextRequest,
	open,
	rowMenu,
	stepUpIfAsked
} from '../people/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The step-up's first refusal, and the refusal of a block of the server's own address, are no failures */
test.use({
	allowProblems:
		/http 40[03]: (GET|POST|PUT|PATCH|DELETE) .*\/api\/security|status of 40[03]|http 403: POST .*\/auth\/step-up/
});

async function openTab(page: Page, tab = '') {
	await open(
		page,
		tab ? `/admin/settings/security/protection?tab=${tab}` : '/admin/settings/security/protection',
		'Settings'
	);
	await expect(page.getByRole('heading', { level: 2, name: 'Sign-in and security' })).toBeVisible();
}

async function openDisclosure(page: Page, id: string) {
	const d = page.locator(`details#${id}`);
	if ((await d.getAttribute('open')) === null) {
		await d.locator('> summary').click();
	}
}

const list = (page: Page) => page.getByRole('list', { name: 'Blocked and allowed addresses' });
/** One row of a row list, found by its text */
const rowOf = (page: Page, name: string | RegExp, listName?: string) =>
	(listName ? page.getByRole('list', { name: listName }) : page)
		.getByRole('listitem')
		.filter({ hasText: name });

test.beforeEach(({ page }) => answerStepUps(page));

test('shows the seeded addresses with their reasons, in light and dark, and axe finds nothing', async ({
	page
}) => {
	await openTab(page);
	await expect(list(page)).toContainText('203.0.113.0/24');
	await expect(list(page)).toContainText('Scanner network seen on the test instance');
	await expect(list(page)).toContainText('Wrong SIP passwords');
	await expect(list(page)).toContainText('Fernhill office network');
	await expect(page.getByText(/Your address: 127\.0\.0\.1\./)).toBeVisible();
	await expectNoAxeViolations(page);
	await page.emulateMedia({ colorScheme: 'dark' });
	await expectNoAxeViolations(page);
});

test('blocks a network with an end and removes it again', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Add address' }).click();
	const sheet = dialog(page, 'Add an address');
	await sheet.getByLabel(/Address, network or range/).fill('198.51.100.64/26');
	await sheet.getByLabel('Reason').fill('Scans from the e2e run');
	await sheet.getByLabel('Ends').selectOption('day');
	const sent = nextRequest(page, 'POST', /^\/api\/security\/addresses$/);
	await sheet.getByRole('button', { name: 'Add', exact: true }).click();
	expect((await sent).postDataJSON()).toMatchObject({ action: 'block', address: '198.51.100.64/26' });
	await stepUpIfAsked(page, page.getByText('The address is on the list.'));
	await expect(page.getByText('The address is on the list.').first()).toBeVisible();
	await expect(list(page)).toContainText('Scans from the e2e run');

	await rowMenu(page, 'Actions for 198.51.100.64/26', /Remove/);
	await confirm(page, 'Remove this entry?', 'Remove');
	await expect(page.getByText('The entry is removed.').first()).toBeVisible();
	await expect(list(page)).not.toContainText('198.51.100.64/26');
});

test('removes several addresses at once', async ({ page }) => {
	await openTab(page);
	for (const address of ['198.51.100.131', '198.51.100.132']) {
		await page.getByRole('button', { name: 'Add address' }).click();
		const sheet = dialog(page, 'Add an address');
		await sheet.getByLabel(/Address, network or range/).fill(address);
		await sheet.getByRole('button', { name: 'Add', exact: true }).click();
		await stepUpIfAsked(page, rowOf(page, address, 'Blocked and allowed addresses'));
		await expect(rowOf(page, address, 'Blocked and allowed addresses')).toBeVisible();
	}
	await page.getByRole('checkbox', { name: 'Select 198.51.100.131' }).check();
	await page.getByRole('checkbox', { name: 'Select 198.51.100.132' }).check();
	await expect(page.getByText('Selected: 2')).toBeVisible();
	await expectNoAxeViolations(page);
	await page.locator('.selection-bar').getByRole('button', { name: 'Remove…' }).click();
	await confirm(page, 'Remove addresses', 'Remove');
	await stepUpIfAsked(page, page.getByText('Entries removed: 2.').first());
	await expect(page.getByText('Entries removed: 2.').first()).toBeVisible();
	await expect(list(page)).not.toContainText('198.51.100.131');
	await expect(list(page)).toContainText('203.0.113.0/24');
	// A source offers all of its entries at once
	await page.getByRole('combobox', { name: 'Source' }).selectOption('sip_password');
	await expect(page.getByRole('button', { name: /^Remove all \d+…$/ })).toBeVisible();
	await expect(list(page)).not.toContainText('203.0.113.0/24');
});

test('Admin Home names a block that keeps a site out and lifts it after a step-up', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Add address' }).click();
	const sheet = dialog(page, 'Add an address');
	await sheet.getByLabel(/Address, network or range/).fill('198.51.100.24');
	await sheet.getByRole('button', { name: 'Add', exact: true }).click();
	await stepUpIfAsked(page, rowOf(page, '198.51.100.24', 'Blocked and allowed addresses'));

	await open(page, '/admin', 'Home');
	const row = rowOf(page, "Potsdam warehouse can't connect: 198.51.100.24 is blocked");
	await expect(row).toBeVisible();
	await askForPassword(page, '**/api/security/addresses/*', 1);
	await row.getByRole('button', { name: 'Unblock' }).click();
	await expect(page.getByText('The entry is removed.').first()).toBeVisible();
	await expect(row).toBeHidden();
});

test('refuses a block of its own address', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Add address' }).click();
	const sheet = dialog(page, 'Add an address');
	await sheet.getByLabel(/Address, network or range/).fill('127.0.0.0/8');
	await sheet.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(sheet.getByText("The server's own addresses cannot be blocked.")).toBeVisible();
	await sheet.getByRole('button', { name: 'Cancel' }).click();
});

test('checks an address against the list', async ({ page }) => {
	await openTab(page);
	await openDisclosure(page, 'attack-protection-more');
	await page.getByLabel('Address', { exact: true }).fill('203.0.113.99');
	await page.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByText('203.0.113.99 is blocked.')).toBeVisible();
	await page.getByLabel('Address', { exact: true }).fill('192.0.2.44');
	await page.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByText('192.0.2.44 is allowed.')).toBeVisible();
});

test('saves a threshold and puts it back', async ({ page }) => {
	await openTab(page, 'protection');
	const field = page.getByRole('spinbutton', { name: 'Wrong passwords' });
	await expect(field).toHaveValue('10');
	await field.fill('6');
	const sent = nextRequest(page, 'PATCH', /^\/api\/security\/settings$/);
	await page.getByRole('button', { name: /^Save/ }).click();
	expect((await sent).postDataJSON()).toEqual({ sip_password_failures: 6 });
	await stepUpIfAsked(page, page.getByText('Saved: Wrong passwords 6.').first());
	await expect(page.getByText('Saved: Wrong passwords 6.').first()).toBeVisible();
	await page.reload();
	await expect(page.getByRole('spinbutton', { name: 'Wrong passwords' })).toHaveValue('6');
	await page.getByRole('spinbutton', { name: 'Wrong passwords' }).fill('10');
	await page.getByRole('button', { name: /^Save/ }).click();
	await expect(page.getByText('Saved: Wrong passwords 10.').first()).toBeVisible();
});

test('adds a feed that is off and removes it', async ({ page }) => {
	await openTab(page, 'feeds');
	await expect(page.getByRole('list', { name: 'Address feeds' })).toContainText('Example SIP scanner list');
	await page.getByRole('button', { name: 'Add feed' }).click();
	const sheet = dialog(page, 'Add a feed');
	await sheet.getByLabel('Name').fill('E2E list');
	await sheet.getByLabel('Address of the list').fill('https://lists.fernhill-it.example/e2e.txt');
	await sheet.getByRole('checkbox', { name: 'Use this feed' }).uncheck();
	await sheet.getByRole('button', { name: 'Save' }).click();
	await stepUpIfAsked(page, page.getByText('The feed is saved.'));
	await expect(page.getByRole('list', { name: 'Address feeds' })).toContainText('E2E list');
	await rowMenu(page, 'Actions for E2E list', /Remove/);
	await confirm(page, 'Remove this feed?', 'Remove');
	await expect(page.getByText('The feed is removed.').first()).toBeVisible();
});

test('lists the events of the automatic blocks and filters them', async ({ page }) => {
	await openTab(page, 'events');
	const table = page.getByRole('list', { name: 'Security events' });
	await expect(table).toContainText('198.51.100.23');
	await expect(table).toContainText('last user dev-200');
	await page.getByRole('combobox', { name: 'Kind of event' }).selectOption('spared');
	await expect(table).toContainText('192.0.2.44');
	await expect(table).not.toContainText('198.51.100.23');
});

test('shows the password rules and the call limits of each department', async ({ page }) => {
	await openTab(page, 'passwords');
	await expect(page.getByRole('spinbutton', { name: 'Fewest characters' })).toHaveValue('8');
	await openDisclosure(page, 'password-more');
	await expect(page.getByText('No account has a weak password.').first()).toBeVisible();
	await openTab(page, 'limits');
	await openDisclosure(page, 'call-limits-more');
	await expect(rowOf(page, 'Sales', 'Departments')).toContainText('Own limits');
	await expect(rowOf(page, 'Support', 'Departments')).toContainText("The server's limits");
	await expectNoAxeViolations(page);
});

test('gives a department its own limit and takes it away again', async ({ page }) => {
	await openTab(page, 'limits');
	await openDisclosure(page, 'call-limits-more');
	await rowOf(page, 'Accounting', 'Departments')
		.getByRole('button', { name: /Change limits/ })
		.click();
	const sheet = dialog(page, 'Limits of Accounting');
	await sheet.getByRole('checkbox', { name: 'Outside calls at once per extension' }).check();
	await sheet.getByRole('spinbutton', { name: 'Outside calls at once per extension' }).fill('1');
	const sent = nextRequest(page, 'PUT', /^\/api\/security\/call-limits\/departments\/\d+$/);
	await sheet.getByRole('button', { name: 'Save' }).click();
	expect((await sent).postDataJSON()).toMatchObject({ max_outbound_calls: 1, allowed_countries: null });
	await stepUpIfAsked(page, page.getByText("The department's limits are saved."));
	const row = rowOf(page, 'Accounting', 'Departments');
	await expect(row).toContainText('Own limits');
	await expect(row).toContainText('1 call at once');
	await row.getByRole('button', { name: /Change limits/ }).click();
	await dialog(page, 'Limits of Accounting')
		.getByRole('checkbox', { name: 'Outside calls at once per extension' })
		.uncheck();
	await dialog(page, 'Limits of Accounting').getByRole('button', { name: 'Save' }).click();
	await expect(rowOf(page, 'Accounting', 'Departments')).toContainText("The server's limits");
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });

	test('the page is not offered', async ({ page }) => {
		await page.goto('/security');
		await expect(page.getByRole('list', { name: 'Blocked and allowed addresses' })).toBeHidden();
		await expect(page.getByRole('link', { name: 'Security' })).toBeHidden();
	});
});
