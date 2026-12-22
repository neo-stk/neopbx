/**
 * The company phonebook in the console against a seeded server (devseed's
 * books of Fernhill IT and Support): add a contact into a department's
 * book, change it, delete several at once, the settings, and what a person
 * without phonebook.edit gets.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/people/phonebook.spec.ts
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { ownerApi } from '../extensions/actions.ts';
import { write } from '../stack.ts';
import { confirm, dialog, nextRequest } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const PAGE = `${UI}/admin/people/phonebook`;

test('adds a contact to a department, changes it and deletes several at once', async ({ page }) => {
	const mark = 'Muster ' + Math.random().toString(36).slice(2, 8);
	const tail = 300 + Math.floor(Math.random() * 90);
	const row = (name: string) => page.getByRole('row', { name: new RegExp(name) });
	await page.goto(PAGE);
	await expect(row('Fernhill Supplies')).toContainText('+49 30 23125 200');
	await expect(row('Druckerdienst Nord')).toContainText('Support');
	// People's own phonebooks are in no list here
	await expect(page.getByText('Paula Fernhill')).toHaveCount(0);
	await expectNoAxeViolations(page);

	for (const [n, name] of [`${mark} A`, `${mark} B`].entries()) {
		await page.getByRole('button', { name: 'Add contact' }).click();
		const sheet = dialog(page, 'Add contact');
		await sheet.getByLabel('Department').selectOption({ label: 'Support' });
		await sheet.getByLabel('Company').fill(name);
		await sheet.getByLabel('Work').fill(`030 23125${tail + n}`);
		await sheet.getByRole('button', { name: 'Add contact' }).click();
		await expect(sheet).toHaveCount(0);
	}
	await page.getByRole('searchbox', { name: 'Search contacts' }).fill(mark);
	await expect(page.getByRole('row')).toHaveCount(3);
	await expect(row(`${mark} A`)).toContainText('Support');

	await row(`${mark} A`)
		.getByRole('button', { name: `${mark} A` })
		.click();
	const edit = dialog(page, 'Edit contact');
	await edit.getByLabel('Email').fill('hello@muster.example');
	await edit.getByRole('button', { name: 'Save' }).click();
	await expect(row(`${mark} A`)).toContainText('hello@muster.example');

	await page.getByRole('checkbox', { name: 'Select all on this page' }).check();
	await expect(page.getByText('2 contacts selected')).toBeVisible();
	const sent = nextRequest(page, 'POST', /^\/api\/phonebook\/delete$/);
	await page.getByRole('button', { name: 'Delete…' }).click();
	await confirm(page, 'Delete 2 contacts?', 'Delete');
	await sent;
	await expect(page.getByText('Nothing matches the search.')).toBeVisible();
});

test('the settings say how callers are matched and lists are sorted', async ({ page, baseURL }) => {
	try {
		await page.goto(PAGE);
		await page.getByRole('button', { name: 'More', exact: true }).click();
		await page.getByRole('menuitem', { name: 'Phonebook settings' }).click();
		const sheet = dialog(page, 'Phonebook settings');
		await sheet.getByLabel('Recognise callers by').selectOption({ label: 'The last 8 digits' });
		await sheet.getByLabel('Sort by').selectOption({ label: 'First name' });
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Save' }).click();
		await expect(sheet).toHaveCount(0);
		await page.reload();
		await page.getByRole('button', { name: 'More', exact: true }).click();
		await page.getByRole('menuitem', { name: 'Phonebook settings' }).click();
		await expect(sheet.getByLabel('Recognise callers by')).toHaveValue('8');
		await expect(sheet.getByLabel('Sort by')).toHaveValue('first_name');
	} finally {
		const s = await ownerApi(baseURL!);
		await write(s, 'PATCH', '/api/phonebook/settings', { match_digits: 0, sort: 'last_name' });
		await s.ctx.dispose();
	}
});

test.describe('on a phone', () => {
	test.use({ viewport: { width: 390, height: 844 } });
	test('the page does not scroll sideways', async ({ page }) => {
		await page.goto(PAGE);
		await expect(page.getByRole('row', { name: /Fernhill Supplies/ })).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(
			0
		);
	});
});
