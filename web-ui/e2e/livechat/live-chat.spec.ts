/**
 * The Live chat page against a seeded server (docs/live-chat.md): the
 * widgets "Website" (Fernhill IT, chats to the support queue, calls to
 * the front desk) and "Shop" (Sales, German, no calls), and the visitors
 * Pia Brandt (on the site now), Jonas Keller (rated the chat) and Lena
 * Vogt (left a message). The tests add, change and delete a widget of
 * their own, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test livechat
 */
import type { Locator, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { confirm, dialog, open, rowMenu, stepUp } from '../people/actions.ts';
import { UI, e2ePassword } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** Step-up challenges on block/lift writes are expected */
test.use({ allowProblems: /http 403: (POST|DELETE) .*\/api\/live-chat\/|status of 403/ });

async function stepUpIfAsked(page: Page, done: Locator) {
	const asked = dialog(page, 'Confirm it is you');
	await expect(asked.or(done).first()).toBeVisible({ timeout: 30_000 });
	if (await asked.isVisible()) await stepUp(page, e2ePassword());
}

const NAME = 'Contract site';

test.describe('Live chat as the owner', () => {
	test('lists the seeded widgets with their sites and destinations, and axe finds nothing', async ({
		page
	}) => {
		await open(page, '/admin/messaging/live-chat', /^(Messaging|Live chat)$/);
		const site = page.getByRole('row', { name: /Website/ });
		await expect(site).toContainText('https://fernhill.example, https://www.fernhill.example');
		await expect(site).toContainText('700');
		await expect(site).toContainText('601');
		const shop = page.getByRole('row', { name: /Shop/ });
		await expect(shop).toContainText('Off');
		await expectNoAxeViolations(page);
	});

	test('adds a widget, shows its embed code, and refuses a site without https', async ({ page }) => {
		await open(page, '/admin/messaging/live-chat', /^(Messaging|Live chat)$/);
		await page.getByRole('button', { name: 'Add widget' }).click();
		const sheet = dialog(page, 'Add a live chat widget');
		await sheet.getByRole('textbox', { name: /^Name/ }).fill(NAME);
		await sheet.getByLabel('Sites the widget answers').fill('http://contract.fernhill.example');
		await sheet.getByRole('button', { name: 'Add widget' }).click();
		await expect(
			sheet.getByText(
				'http://contract.fernhill.example is no site address. Write it like https://www.example.com.'
			)
		).toBeVisible();
		await sheet.getByLabel('Sites the widget answers').fill('https://contract.fernhill.example/');
		await sheet.getByRole('checkbox', { name: /Visitors can call from the browser/ }).click();
		await sheet.getByRole('button', { name: 'Add widget' }).click();
		await expect(sheet.getByText('Pick where calls go.')).toBeVisible();
		await sheet.getByRole('checkbox', { name: /Visitors can call from the browser/ }).click();
		const created = page.waitForResponse(
			(r) => r.request().method() === 'POST' && r.url().endsWith('/api/live-chat/widgets')
		);
		await sheet.getByRole('button', { name: 'Add widget' }).click();
		expect((await created).status()).toBe(201);
		await expect(
			page.getByText(`${NAME} was added. Put its embed code into the website.`).first()
		).toBeVisible();
		const embed = dialog(page, `Embed code of ${NAME}`);
		await expect(embed).toContainText('/widget/v1/widget.js');
		await expect(embed).toContainText('data-neopbx-widget=');
		await expect(embed).toContainText('Sites: https://contract.fernhill.example');
		await expectNoAxeViolations(page);
		await embed.getByRole('button', { name: 'Close' }).last().click();
		await expect(page.getByRole('row', { name: new RegExp(NAME) })).toContainText(
			'Only the form for a message'
		);
	});

	test('changes the look and the German texts of the widget', async ({ page }) => {
		await open(page, '/admin/messaging/live-chat', /^(Messaging|Live chat)$/);
		await page.getByRole('row', { name: new RegExp(NAME) }).click();
		const sheet = dialog(page, `Edit ${NAME}`);
		await sheet.getByLabel('Position').selectOption('start');
		await sheet.getByLabel('Texts in').selectOption('de');
		await sheet.getByLabel('Title').fill('Fragen?');
		const saved = page.waitForRequest(
			(r) => r.method() === 'PATCH' && /\/api\/live-chat\/widgets\/\d+$/.test(r.url())
		);
		await sheet.getByRole('button', { name: 'Save' }).click();
		const body = (await saved).postDataJSON() as Record<string, unknown>;
		expect(Object.keys(body).sort()).toEqual(['look', 'texts']);
		expect((body.look as { position: string }).position).toBe('start');
		expect(body.texts).toEqual({
			de: { title: 'Fragen?', greeting_online: '', greeting_offline: '', privacy_notice: '' }
		});
		await expect(page.getByText(`${NAME} was saved.`).first()).toBeVisible();
	});

	test('only a limit changed sends only limits', async ({ page }) => {
		await open(page, '/admin/messaging/live-chat', /^(Messaging|Live chat)$/);
		await page.getByRole('row', { name: new RegExp(NAME) }).click();
		const sheet = dialog(page, `Edit ${NAME}`);
		await sheet.getByLabel('New chats per address and day').fill('9');
		const saved = page.waitForRequest(
			(r) => r.method() === 'PATCH' && /\/api\/live-chat\/widgets\/\d+$/.test(r.url())
		);
		await sheet.getByRole('button', { name: 'Save' }).click();
		const body = (await saved).postDataJSON() as Record<string, unknown>;
		expect(Object.keys(body)).toEqual(['limits']);
		expect((body.limits as { chats_per_day: number }).chats_per_day).toBe(9);
		await expect(page.getByText(`${NAME} was saved.`).first()).toBeVisible();
	});

	test('a new key and the delete are confirmed first', async ({ page }) => {
		await open(page, '/admin/messaging/live-chat', /^(Messaging|Live chat)$/);
		await rowMenu(page, `Actions for ${NAME}`, 'New key…');
		await confirm(page, 'Give the widget a new key?', 'New key');
		await expect(
			page.getByText(`${NAME} has a new key. Put the new embed code into the website.`).first()
		).toBeVisible();
		await rowMenu(page, `Actions for ${NAME}`, 'Delete…');
		await confirm(page, 'Delete the widget?', 'Delete');
		await expect(page.getByText(`${NAME} was deleted.`).first()).toBeVisible();
		await expect(page.getByRole('row', { name: new RegExp(NAME) })).toHaveCount(0);
	});

	test('the visitors show what agents may know, as text', async ({ page }) => {
		await page.goto(`${UI}/live-chat?tab=visitors`);
		await expect(page.getByRole('heading', { level: 1, name: /^(Messaging|Live chat)$/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /Lena Vogt/ })).toContainText('Message left');
		await expect(page.getByRole('row', { name: /Jonas Keller/ })).toContainText('Ended');
		await expectNoAxeViolations(page);
		await page.getByRole('row', { name: /Jonas Keller/ }).click();
		const sheet = dialog(page, 'Jonas Keller');
		await expect(sheet).toContainText('Good: Quick and friendly.');
		await expect(sheet).toContainText('198.51.100.23');
		await expect(sheet).toContainText('Edge, Windows');
		await expect(sheet.getByRole('link', { name: 'Contact' })).toHaveAttribute(
			'href',
			'https://www.fernhill.example/contact'
		);
		await expect(sheet.getByRole('button', { name: 'End chat' })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('an agent ends the chat of the visitor on the site', async ({ page }) => {
		await page.goto(`${UI}/live-chat?tab=visitors`);
		await page.getByRole('row', { name: /Pia Brandt/ }).click();
		const sheet = dialog(page, 'Pia Brandt');
		await expect(sheet).toContainText('Backup for small offices');
		await sheet.getByRole('button', { name: 'End chat' }).click();
		await expect(sheet.getByText('The chat ended. The visitor sees it.')).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'End chat' })).toHaveCount(0);
	});

	test('blocks a visitor per department after a step-up, lists it and lifts it', async ({ page }) => {
		await page.goto(`${UI}/live-chat?tab=visitors`);
		await page.getByRole('row', { name: /Jonas Keller/ }).click();
		const sheet = dialog(page, 'Jonas Keller');
		await sheet.getByRole('button', { name: 'Block address…' }).click();
		const dlg = dialog(page, 'Block 198.51.100.23?');
		await expect(dlg).toContainText("this department's chat widgets");
		await dlg.getByLabel('Reason').fill('Repeated spam');
		await dlg.getByRole('button', { name: 'Block address' }).click();
		const blockedToast = page.locator('.toast-message', { hasText: '198.51.100.23 is blocked until' });
		await stepUpIfAsked(page, blockedToast);
		await expect(blockedToast).toBeVisible({ timeout: 30_000 });

		await page.getByRole('tab', { name: 'Blocked addresses' }).click();
		await expect(page).toHaveURL(/tab=blocks/);
		const row = page.getByRole('row', { name: /198\.51\.100\.23/ });
		await expect(row).toContainText('Repeated spam');
		await expect(row).toContainText('Fernhill IT');
		await expectNoAxeViolations(page);

		await rowMenu(page, 'Actions for 198.51.100.23', 'Lift block…');
		await confirm(page, 'Lift the block?', 'Lift block');
		const liftedToast = page.locator('.toast-message', {
			hasText: 'The block on 198.51.100.23 was lifted.'
		});
		await stepUpIfAsked(page, liftedToast);
		await expect(liftedToast).toBeVisible({ timeout: 30_000 });
		await expect(page.getByRole('row', { name: /198\.51\.100\.23/ })).toHaveCount(0);
	});
});

test.describe('Live chat as a user', () => {
	test.use({ role: 'user' });

	test('sees no widgets, no blocked addresses tab and none of the other departments’ visitors', async ({
		page
	}) => {
		await page.goto(`${UI}/live-chat`);
		await expect(page.getByRole('heading', { level: 1, name: /^(Messaging|Live chat)$/ })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Widgets' })).toHaveCount(0);
		await expect(page.getByRole('tab', { name: 'Blocked addresses' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add widget' })).toHaveCount(0);
		await expect(page.getByText('No visitor yet.').first()).toBeVisible();
		await expectNoAxeViolations(page);
	});
});
