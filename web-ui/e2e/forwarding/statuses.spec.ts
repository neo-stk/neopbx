/**
 * Status and forwarding pages against a seeded server. Ben Schulz
 * (e2e_user, extension 301) changes his own status, rules, exceptions and
 * schedule and puts everything back; Clara Fernhill (owner) reads the
 * list of statuses and opens extension 200, whose rules the seed set.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/forwarding
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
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
