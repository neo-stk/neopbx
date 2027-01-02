/**
 * Taking faxes where the number is, against a seeded server
 * (.github/test-stack/up.sh): the one switch "This number also takes faxes" on a number's
 * page (on with the box the server picks, another box chosen, off, and it
 * stays), the mark and the same words in the row menu of the number list, the switch for a line's calls that
 * match no entered number, the one switch on a person's page, and the one
 * fax entry of the menu for roles with and without fax.view and fax.edit.
 * The tests change the seeded numbers, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test fax/listen
 */
import type { Locator, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, nextRequest, open } from '../people/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The fax switch of the page, with the lines under it */
function faxSwitch(page: Page, name: string | RegExp): { box: Locator; lines: Locator } {
	const box = page.getByRole('checkbox', { name, exact: true });
	return { box, lines: page.locator('.fax-switch').filter({ has: box }) };
}

async function openNumber(page: Page, number: string) {
	await open(page, '/admin/incoming-calls', 'Numbers');
	await page.getByRole('link', { name: new RegExp(`^${number.replaceAll('+', '\\+')}`) }).click();
	await expect(page.getByRole('heading', { level: 1, name: number })).toBeVisible();
}

test.describe('taking faxes as the owner', () => {
	test('a number takes faxes with one switch, into the box the server picks', async ({ page }) => {
		await openNumber(page, '+49 30 23125 006');
		const { box, lines } = faxSwitch(page, 'This number also takes faxes');
		await expect(box).not.toBeChecked();
		const on = nextRequest(page, 'PUT', /^\/api\/fax\/detection\/\d+$/);
		await box.click();
		// No box in the request: the server picks the department's box
		expect(bodyOf(await on)).toEqual({});
		await expect(box).toBeChecked();
		await expect(lines).toContainText('Faxes go to Office fax.');
		// Under a heading of its own, apart from the path and its Save, and it says it acts at once
		await expect(page.getByRole('heading', { level: 2, name: 'Fax', exact: true })).toBeVisible();
		await expect(
			page.locator('form').getByRole('checkbox', { name: 'This number also takes faxes', exact: true })
		).toHaveCount(0);
		await expect(lines).toContainText('Applies at once.');
		await expectNoAxeViolations(page);

		// Another box, from Change: the box in use, then department and team boxes; a person's only by search
		await lines.getByRole('button', { name: 'Change' }).click();
		const pick = lines.getByRole('combobox', { name: 'Faxes go to' });
		await expect(pick.locator('option').first()).toHaveText('Office fax');
		await expect(pick.locator('option', { hasText: 'Ben Schulz' })).toHaveCount(0);
		await lines.getByRole('searchbox', { name: "Find a person's box" }).fill('ben sch');
		await expect(pick.locator('option', { hasText: 'Ben Schulz' })).toHaveCount(1);
		await lines.getByRole('searchbox', { name: "Find a person's box" }).fill('');
		const chosen = nextRequest(page, 'PUT', /^\/api\/fax\/detection\/\d+$/);
		await pick.selectOption({ label: 'Invoices' });
		expect(bodyOf(await chosen)).toMatchObject({ box_id: expect.any(String) });
		await expect(lines).toContainText('Faxes go to Invoices.');
		await page.reload();
		await expect(faxSwitch(page, 'This number also takes faxes').lines).toContainText(
			'Faxes go to Invoices.'
		);

		// Off, and it stays off
		const off = nextRequest(page, 'DELETE', /^\/api\/fax\/detection\/\d+$/);
		await faxSwitch(page, 'This number also takes faxes').box.click();
		await off;
		await expect(faxSwitch(page, 'This number also takes faxes').box).not.toBeChecked();
		await page.reload();
		await expect(faxSwitch(page, 'This number also takes faxes').box).not.toBeChecked();
		await expect(page.getByText(/^Faxes go to/)).toHaveCount(0);
	});

	test('the number list marks the numbers that take faxes and turns it on from the row', async ({ page }) => {
		await open(page, '/admin/incoming-calls', 'Numbers');
		const main = page.getByRole('listitem').filter({ hasText: '+49 30 23125 000' });
		await expect(main.getByText('Takes faxes')).toHaveCount(1);
		const row = page.getByRole('listitem').filter({ hasText: '+49 30 23125 007' });
		await expect(row.getByText('Takes faxes')).toHaveCount(0);

		// The same words as the switch, ticked or not
		await row.getByRole('button', { name: 'Actions for +49 30 23125 007' }).click();
		const item = page.getByRole('menuitemcheckbox', { name: 'Takes faxes' });
		await expect(item).not.toBeChecked();
		await item.click();
		await expect(page.getByText('+49 30 23125 007 takes faxes into Office fax.').first()).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(row.locator('.fax-mark')).toHaveCount(1);
		await expectNoAxeViolations(page);

		await row.getByRole('button', { name: 'Actions for +49 30 23125 007' }).click();
		await expect(page.getByRole('menuitemcheckbox', { name: 'Takes faxes' })).toBeChecked();
		await page.getByRole('menuitemcheckbox', { name: 'Takes faxes' }).click();
		await expect(page.getByText('+49 30 23125 007 no longer takes faxes.').first()).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(row.locator('.fax-mark')).toHaveCount(0);
	});

	test("a line's calls for numbers not entered take faxes with one switch", async ({ page }) => {
		await open(page, '/admin/lines', 'Providers');
		await page.getByRole('link', { name: 'Fernhill backup line' }).first().click();
		await expect(page.getByRole('heading', { level: 1, name: 'Fernhill backup line' })).toBeVisible();
		const name = 'Calls for numbers not entered here also take faxes';
		const { box, lines } = faxSwitch(page, name);
		await expect(page.locator('form').getByRole('checkbox', { name, exact: true })).toHaveCount(0);
		// A run cut short may have left it on: start from off
		if (await box.isChecked()) {
			await box.click();
			await expect(box).not.toBeChecked();
		}
		const on = nextRequest(page, 'PUT', /^\/api\/fax\/detection\/lines\/\d+$/);
		await box.click();
		// A line of no department takes the default department's box
		expect(bodyOf(await on)).toMatchObject({ box_id: expect.any(String) });
		await expect(lines).toContainText('Faxes go to Office fax.');
		await expectNoAxeViolations(page);
		await page.reload();
		await expect(faxSwitch(page, name).box).toBeChecked();

		const off = nextRequest(page, 'DELETE', /^\/api\/fax\/detection\/lines\/\d+$/);
		await faxSwitch(page, name).box.click();
		await off;
		// The switch moves once the server took it; a reload before that would cut the request
		await expect(faxSwitch(page, name).box).not.toBeChecked();
		await page.reload();
		await expect(faxSwitch(page, name).box).not.toBeChecked();
	});

	test("a person's numbers take faxes with one switch on their page", async ({ page }) => {
		await open(page, '/admin/people', 'People');
		await page.getByRole('link', { name: 'Ben Schulz' }).first().click();
		await expect(page.getByRole('heading', { level: 1, name: 'Ben Schulz' })).toBeVisible();
		const { box, lines } = faxSwitch(page, 'Takes faxes on their number');
		await expect(lines).toContainText('+49 30 23125 004');
		// Another spec of this folder may have let the number take faxes: start from off
		if (await box.isChecked()) {
			await box.click();
			await expect(box).not.toBeChecked();
		}
		const on = nextRequest(page, 'PUT', /^\/api\/users\/\d+\/fax$/);
		await box.click();
		await on;
		await expect(box).toBeChecked();
		await expect(lines).toContainText('Faxes go to Ben Schulz.');
		await expectNoAxeViolations(page);
		await page.reload();
		await expect(faxSwitch(page, 'Takes faxes on their number').box).toBeChecked();

		const off = nextRequest(page, 'DELETE', /^\/api\/users\/\d+\/fax$/);
		await faxSwitch(page, 'Takes faxes on their number').box.click();
		await off;
		// The switch moves once the server took it; a reload before that would cut the request
		await expect(faxSwitch(page, 'Takes faxes on their number').box).not.toBeChecked();
		await page.reload();
		await expect(faxSwitch(page, 'Takes faxes on their number').box).not.toBeChecked();
	});

	test('a person without a number of their own has no switch', async ({ page }) => {
		await open(page, '/admin/people', 'People');
		await page.getByRole('link', { name: 'Lukas Meyer' }).first().click();
		await expect(page.getByRole('heading', { level: 1, name: 'Lukas Meyer' })).toBeVisible();
		await expect(page.getByRole('checkbox', { name: /^Takes faxes/ })).toHaveCount(0);
	});

	test('fax has one entry: Supervisor, Calls, Faxes, and the old address leads there', async ({
		page,
		problems
	}) => {
		// The list opens the newest fax, and another file's test may delete that one meanwhile
		problems.allow.push(/^http 404: GET .*\/api\/faxes\/\d+(\/pages\/\d+\?width=\d+)?$|status of 404/);
		await open(page, '/admin/incoming-calls', 'Numbers');
		await expect(page.getByRole('link', { name: 'Fax numbers' })).toHaveCount(0);
		await page.goto(`${UI}/admin/incoming-calls/fax`);
		await expect(page).toHaveURL(/\/supervisor\/calls\/faxes\?tab=boxes$/);
		// One side list, the entry's: Call log, Faxes, Fax boxes (#1548)
		const tabs = page.getByRole('navigation', { name: 'Calls' });
		await expect(tabs.getByRole('link', { name: 'Fax boxes' })).toHaveAttribute('aria-current', 'page');
		await expect(tabs.getByRole('link', { name: 'Faxes', exact: true })).toBeVisible();
		await expect(tabs.getByRole('link', { name: 'Call log' })).toBeVisible();
		await expect(page.getByRole('tab')).toHaveCount(0);
		await tabs.getByRole('link', { name: 'Faxes', exact: true }).click();
		await expect(page).toHaveURL(/\/supervisor\/calls\/faxes$/);
		await expect(tabs.getByRole('link', { name: 'Faxes', exact: true })).toHaveAttribute(
			'aria-current',
			'page'
		);
	});
});

test.describe('the fax entry for a receptionist', () => {
	test.use({ role: 'receptionist' });

	test('reads the faxes of the boxes in reach and cannot change boxes', async ({ page }) => {
		await open(page, '/supervisor/calls/faxes?tab=boxes', 'Fax boxes');
		await expect(page.getByRole('rowheader', { name: 'Office fax' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Add a box' })).toHaveCount(0);
		// A colleague's own box is theirs alone (P107)
		await expect(page.getByRole('rowheader', { name: 'Ben Schulz', exact: true })).toHaveCount(0);
	});
});

test.describe('the fax entry for a user', () => {
	test.use({ role: 'user', allowProblems: /status of 403/ });

	test('has no Faxes under Supervisor', async ({ page }) => {
		await page.goto(`${UI}/supervisor/calls/faxes`);
		await expect(page.getByRole('link', { name: 'Faxes' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add a box' })).toHaveCount(0);
	});
});
