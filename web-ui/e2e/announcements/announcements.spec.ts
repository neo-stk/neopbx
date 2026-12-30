/**
 * Announcements against a seeded server (.github/test-stack/up.sh): one is
 * added with its recording, a menu plays it by name and dials by name, a
 * holiday plays it, it cannot be deleted while they do, and everything
 * goes back as it was. A user sees none of it. The tests change the
 * server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test announcements
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** A second of a 440 Hz tone as a 16-bit 8 kHz WAV file */
function tone(): Buffer {
	const rate = 8000;
	const b = Buffer.alloc(44 + 2 * rate);
	b.write('RIFF', 0);
	b.writeUInt32LE(36 + 2 * rate, 4);
	b.write('WAVEfmt ', 8);
	b.writeUInt32LE(16, 16);
	b.writeUInt16LE(1, 20);
	b.writeUInt16LE(1, 22);
	b.writeUInt32LE(rate, 24);
	b.writeUInt32LE(rate * 2, 28);
	b.writeUInt16LE(2, 32);
	b.writeUInt16LE(16, 34);
	b.write('data', 36);
	b.writeUInt32LE(2 * rate, 40);
	for (let i = 0; i < rate; i++)
		b.writeInt16LE(Math.round(Math.sin((2 * Math.PI * 440 * i) / rate) * 8000), 44 + 2 * i);
	return b;
}
const file = (name: string) => ({ name, mimeType: 'audio/wav', buffer: tone() });

const list = (page: Page) => page.getByRole('table', { name: 'Announcements' });
const openList = (page: Page) => open(page, '/admin/incoming-calls/announcements', 'Announcements');

async function openMenu(page: Page) {
	await open(page, '/admin/incoming-calls/menus', 'Menus');
	await page.getByRole('row', { name: /After hours/ }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'After hours' })).toBeVisible();
}

test.describe('Announcements', () => {
	test('one is added with its recording, and gets another language', async ({ page }) => {
		await openList(page);
		await page.getByRole('button', { name: 'Add announcement' }).click();
		const add = dialog(page, 'Add announcement');
		await add.getByRole('button', { name: 'Add announcement' }).click();
		await expect(add.getByText('Give the announcement a name.')).toBeVisible();
		await add.getByRole('textbox', { name: 'Name' }).fill('Stocktaking');
		await add.getByLabel('Recording', { exact: true }).setInputFiles(file('stocktaking.wav'));
		await expectNoAxeViolations(page);
		await add.getByRole('button', { name: 'Add announcement' }).click();
		await expect(add).toBeHidden();
		const row = list(page).getByRole('row', { name: /^Stocktaking/ });
		await expect(row).toContainText('All languages');
		await expect(row).toContainText('Not used');

		await row.click();
		const sheet = dialog(page, 'Stocktaking');
		await sheet.getByRole('combobox', { name: 'Language' }).selectOption('de');
		await sheet.getByLabel('Recording', { exact: true }).setInputFiles(file('inventur.wav'));
		await sheet.getByRole('button', { name: 'Upload' }).click();
		await expect(sheet.locator('li.recording')).toHaveCount(2);
		const src = await sheet.locator('li.recording[data-language="de"] audio').getAttribute('src');
		const answer = await page.request.get(new URL(src ?? '', page.url()).toString());
		expect(answer.headers()['content-type']).toBe('audio/wav');
		await expectNoAxeViolations(page);
	});

	test('a menu plays it and dials by name', async ({ page }) => {
		await openMenu(page);
		await page
			.locator('li.greeting[data-language="default"]')
			.getByRole('combobox', { name: 'Starts with' })
			.selectOption({ label: 'Announcement: Stocktaking' });
		await page.getByRole('button', { name: 'Add key' }).click();
		const key = page.locator('tr.option[data-key="1"]');
		await key.locator('.option-action').selectOption({ label: 'Dial by name' });
		await key.locator('.option-prompt').selectOption({ label: 'To find someone by name, press the key' });
		const sent = nextRequest(page, 'PATCH', /^\/api\/ivr-menus\/\d+$/);
		await page.getByRole('button', { name: 'Save the menu' }).click();
		const body = bodyOf(await sent) as { options: { action: string }[]; greetings: { prompt: string }[] };
		expect(body.options.some((o) => o.action === 'dial_by_name')).toBe(true);
		expect(body.greetings[0]?.prompt).toMatch(/^announcement\.\d+$/);
		expect((await (await sent).response())?.status()).toBe(200);
		await page.reload();
		await expect(page.locator('tr.option[data-key="1"] .option-action')).toHaveValue('dial_by_name');
	});

	test('a holiday offers it, and it stays while something plays it', async ({ page, problems }) => {
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		await page.getByRole('link', { name: /Support hotline/ }).click();
		await page.getByRole('button', { name: 'Add holiday' }).click();
		const d = dialog(page, 'Add a holiday');
		await d.getByRole('textbox', { name: 'Name' }).fill('Inventory day');
		await d.getByLabel('First day').fill('2027-01-04');
		await d.getByRole('combobox', { name: 'Announcement' }).selectOption({ label: 'Stocktaking' });
		await d.getByRole('button', { name: 'Add holiday' }).click();
		await expect(page.getByText('Announcement: Stocktaking')).toBeVisible();

		await openList(page);
		await expect(list(page).getByRole('row', { name: /^Stocktaking/ })).toContainText('Menu After hours');
		problems.allow.push(/http 409: DELETE .*\/api\/announcements\/\d+$|status of 409/);
		await rowMenu(page, 'Actions for Stocktaking', 'Delete…');
		await confirm(page, 'Delete announcement', 'Delete');
		// The toast, and its words for screen readers beside it
		await expect(page.getByText(/Something still plays this announcement/).first()).toBeVisible();
		await expect(list(page).getByRole('row', { name: /^Stocktaking/ })).toBeVisible();
	});

	test('it goes once the menu plays something else', async ({ page }) => {
		await openMenu(page);
		await page
			.locator('li.greeting[data-language="default"]')
			.getByRole('combobox', { name: 'Starts with' })
			.selectOption({ label: 'Our office is closed at the moment' });
		await page.locator('tr.option[data-key="1"]').getByRole('button').click();
		const sent = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && /\/api\/ivr-menus\/\d+$/.test(r.url())
		);
		await page.getByRole('button', { name: 'Save the menu' }).click();
		expect((await sent).ok()).toBe(true);
		await openList(page);
		await rowMenu(page, 'Actions for Stocktaking', 'Delete…');
		await confirm(page, 'Delete announcement', 'Delete');
		await expectToast(page, 'Stocktaking was deleted.');
		await expect(list(page).getByRole('row', { name: /^Stocktaking/ })).toHaveCount(0);
	});
});

test.describe('Announcements as a user', () => {
	test.use({ role: 'user' });
	test('are closed', async ({ page }) => {
		await page.goto(`${UI}/admin/incoming-calls/announcements`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});
