/**
 * Status and forwarding pages against a seeded server. Ben Schulz
 * (e2e_user, extension 301) changes his own status, rules, exceptions and
 * schedule and puts everything back; Clara Fernhill (owner) reads the
 * list of statuses and opens extension 200, whose rules the seed set.
 * Everything that changes Ben's status or forwarding belongs in this file.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/forwarding
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, nextRequest, open } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test.describe('my status', () => {
	test.use({ role: 'user' });

	test('sets a status with a message for a while, and back', async ({ page }) => {
		await page.goto(`${UI}/status`);
		await expect(page.getByRole('heading', { level: 1, name: 'Status and forwarding' })).toBeVisible();
		// The seed left Ben at lunch with a message, until a time
		await expect(page.getByText('Back at 1 pm')).toBeVisible();
		await expect(page.getByText(/^Until .+, then Available$/)).toBeVisible();
		await expect(page.getByText('Dial *32 on a phone')).toBeVisible();
		await expectNoAxeViolations(page);

		await page.getByRole('radio', { name: /Do not disturb/ }).check();
		await page.getByRole('textbox', { name: 'Message' }).fill('In a workshop');
		await page.getByRole('combobox', { name: 'For how long' }).selectOption('3600');
		await page.getByRole('button', { name: 'Set status' }).click();
		await expect(page.getByText('Status set to Do not disturb.')).toBeVisible();
		await expect(page.getByText('In a workshop', { exact: true })).toBeVisible();

		await page.getByRole('radio', { name: /^Available/ }).check();
		await page.getByRole('textbox', { name: 'Message' }).fill('');
		await page.getByRole('combobox', { name: 'For how long' }).selectOption('0');
		await page.getByRole('button', { name: 'Set status' }).click();
		await expect(page.getByText('Status set to Available.')).toBeVisible();
	});

	test('forwards unanswered calls to my mobile, saved and still there after a reload', async ({ page }) => {
		await page.goto(`${UI}/status`);
		const rules = page.locator('.forwarding-form');
		const noAnswer = rules.getByRole('combobox', {
			name: 'Where calls go for When nobody answers: all callers'
		});
		await expect(rules.getByRole('tab', { name: 'Available' })).toHaveAttribute('aria-selected', 'true');
		await rules.getByRole('textbox', { name: 'Mobile number' }).fill('030 23125092');
		await rules.getByRole('checkbox', { name: 'Same for all callers' }).first().check();
		await noAnswer.selectOption('my_mobile');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();

		await page.reload();
		await expect(rules.getByRole('textbox', { name: 'Mobile number' })).toHaveValue('+493023125092');
		await expect(noAnswer).toHaveValue('my_mobile');
		await expectNoAxeViolations(page);

		// An incomplete rule is refused before it goes out
		await noAnswer.selectOption('extension');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('A rule of Available misses its extension or number.')).toBeVisible();

		// Back as it was
		await noAnswer.selectOption('');
		await rules.getByRole('textbox', { name: 'Mobile number' }).fill('');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();
	});

	test('forwards unanswered calls to the shared mailbox, and back', async ({ page }) => {
		await open(page, '/phone/status', 'Status and forwarding');
		const rules = page.locator('.forwarding-form');
		await rules.getByRole('checkbox', { name: 'Same for all callers' }).first().check();
		const noAnswer = rules.getByRole('combobox', {
			name: 'Where calls go for When nobody answers: all callers'
		});
		await noAnswer.selectOption('voicemail');
		const box = rules.getByRole('combobox', { name: 'Mailbox for When nobody answers: all callers' });
		await expect(box.locator('option')).toContainText([
			'Choose a mailbox',
			'301 Ben Schulz',
			'690 Support mailbox'
		]);
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('A rule of Available misses its extension or number.')).toBeVisible();
		await box.selectOption({ label: '690 Support mailbox' });
		const saved = nextRequest(page, 'PATCH', /\/forwarding$/);
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		expect(JSON.stringify(bodyOf(await saved))).toContain('"kind":"voicemail"');
		await expect(page.getByText('Forwarding saved.')).toBeVisible();

		await page.reload();
		await expect(noAnswer).toHaveValue('voicemail');
		await expect(box.locator('option:checked')).toHaveText('690 Support mailbox');
		await expectNoAxeViolations(page);

		await noAnswer.selectOption('');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();
	});
	test('adds an exception and a schedule time, and deletes both', async ({ page }) => {
		await page.goto(`${UI}/status`);
		await page.getByRole('button', { name: 'Add exception' }).click();
		const sheet = page.getByRole('dialog', { name: 'Add exception' });
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Hidden numbers');
		await sheet.getByRole('textbox', { name: 'Callers' }).fill('anonymous');
		await sheet
			.getByRole('combobox', { name: 'Where calls go for Send the calls to' })
			.selectOption('my_mobile');
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Add exception' }).click();
		await expect(sheet).toBeHidden();
		await expectToast(page, 'Exception saved.');
		const row = page.getByRole('row', { name: /Hidden numbers/ });
		await expect(row).toBeVisible();
		await expect(row.getByText('My mobile')).toBeVisible();

		await row.getByRole('button', { name: /Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await page
			.getByRole('dialog', { name: 'Delete exception' })
			.getByRole('button', { name: 'Delete' })
			.click();
		await expectToast(page, 'Exception deleted.');
		await expect(row).toHaveCount(0);

		await page.getByRole('button', { name: 'Add time' }).click();
		const dialog = page.getByRole('dialog', { name: 'Change the status at a time' });
		await dialog.getByLabel('Time').fill('17:30');
		await dialog.getByRole('combobox', { name: 'Status' }).selectOption('away');
		await dialog.getByRole('button', { name: 'Add time' }).click();
		await expectToast(page, 'Time added.');
		const entry = page.getByRole('row', { name: /17:30/ });
		await expect(entry.getByText('Monday to Friday')).toBeVisible();
		await entry.getByRole('button', { name: /Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await page.getByRole('dialog', { name: 'Delete time' }).getByRole('button', { name: 'Delete' }).click();
		await expectToast(page, 'Time deleted.');
		await expect(entry).toHaveCount(0);
	});

	test('an exception follows the office hours, goes to a queue and comes back unanswered', async ({
		page
	}) => {
		await page.goto(`${UI}/status`);
		await page.getByRole('button', { name: 'Add exception' }).click();
		const sheet = page.getByRole('dialog', { name: 'Add exception' });
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Evenings');
		await sheet.getByRole('combobox', { name: 'Applies' }).selectOption({ label: 'Outside office hours' });
		await expect(sheet.getByLabel('From')).toHaveCount(0);
		await sheet
			.getByRole('combobox', { name: 'Where calls go for Send the calls to' })
			.selectOption({ label: 'Queue' });
		await sheet.getByRole('button', { name: 'Add exception' }).click();
		await expect(sheet.getByText('Choose an extension or enter a number.')).toBeVisible();
		await sheet
			.getByRole('combobox', { name: 'Destination for Send the calls to' })
			.selectOption({ index: 1 });
		await sheet.getByRole('checkbox', { name: 'Ring here again when nobody answers there' }).check();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Add exception' }).click();
		await expect(sheet).toBeHidden();
		const row = page.getByRole('row', { name: /Evenings/ });
		await expect(row.getByText('Outside office hours')).toBeVisible();
		await expect(row.getByText(/^Queue /)).toBeVisible();

		// Opened again it holds what was saved
		await row.getByRole('button', { name: /Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Edit' }).click();
		const edit = page.getByRole('dialog', { name: 'Edit exception' });
		await expect(edit.getByRole('combobox', { name: 'Applies' })).toHaveValue('out_of_office');
		await expect(edit.getByRole('combobox', { name: 'Where calls go for Send the calls to' })).toHaveValue(
			'queue'
		);
		await edit.getByRole('button', { name: 'Cancel' }).click();

		await row.getByRole('button', { name: /Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await page
			.getByRole('dialog', { name: 'Delete exception' })
			.getByRole('button', { name: 'Delete' })
			.click();
		await expect(row).toHaveCount(0);
	});

	test('the status changes with the office hours', async ({ page }) => {
		await page.goto(`${UI}/status`);
		const form = page.locator('.forwarding-form');
		const follow = form.getByRole('checkbox', { name: 'Change the status with the office hours' });
		await follow.setChecked(true);
		await form.getByRole('combobox', { name: 'Outside office hours' }).selectOption('away');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();
		await page.reload();
		await expect(form.getByRole('combobox', { name: 'Outside office hours' })).toHaveValue('away');
		await form.getByRole('combobox', { name: 'Outside office hours' }).selectOption('dnd');
		await follow.setChecked(false);
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();
	});

	test('a user has no access to Supervisor Live via /statuses', async ({ page }) => {
		await page.goto(`${UI}/statuses`);
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('statuses of others', () => {
	test('the live board shows statuses and opens an extension with its rules', async ({ page }) => {
		await page.goto(`${UI}/statuses`);
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		await expect(page.getByText(/In the quarterly review/)).toBeVisible();
		await page.getByLabel('Search extensions').fill('Mira');
		const agents = page.getByRole('region', { name: 'Agents' });
		await expect(agents.getByText('Ben Schulz')).toHaveCount(0);
		await expect(agents.getByText('Mira Novak')).toBeVisible();
		await page.getByLabel('Search extensions').fill('');

		await agents.getByRole('link', { name: 'Clara Fernhill' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Status of 200 Clara Fernhill' })).toBeVisible();
		const hamburg = page.getByRole('row', { name: /Hamburg office/ });
		await expect(hamburg.getByText('Monday to Friday, 09:00 to 17:00')).toBeVisible();
		await expect(page.getByRole('row', { name: /12:00/ })).toBeVisible();
		// The seed named the second own status of extension 200
		await expect(page.getByRole('tab', { name: 'At a customer' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});
