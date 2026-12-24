/**
 * Lookup providers (docs/lookup.md) against a seeded server
 * (.github/test-stack/up.sh) and its fake NeoDesk: the seeded providers in
 * their order, the test of a number that finds a NeoDesk person with their
 * computers, provider search and the web caller's lookups, a
 * provider added from the generic template after a step-up, moved, switched
 * off and deleted, and what a manager sees. The tests change the server's
 * data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test lookup
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUpIfAsked } from '../people/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The step-up the first change asks for is no failure */
test.use({ allowProblems: /http 403: (POST|PATCH|PUT|DELETE) .*\/api\/lookup|status of 403/ });

const PAGE = 'Settings';

/** Writes wait for the store's one write connection, which other suites on a busy machine hold */
const SLOW = 30_000;

/** A toast; the screen reader's announcer holds the same sentence */
const toast = (page: Page, text: string) => page.locator('.toast-message', { hasText: text });

test.describe('Lookup providers', () => {
	test('lists the seeded providers in their order; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/settings/integrations/lookup', PAGE);
		const rows = page.getByRole('table', { name: 'Providers' }).getByRole('row');
		await expect(rows.nth(1)).toContainText('NeoDesk');
		await expect(rows.nth(2)).toContainText('Fernhill CRM');
		await expect(page.getByRole('row', { name: /Fernhill CRM/ })).toContainText('Sales');
		await expect(page.getByRole('row', { name: /Fernhill CRM/ })).toContainText('Logs calls');
		await expect(page.getByRole('row', { name: /Fernhill CRM/ })).toContainText('Off');
		await expectNoAxeViolations(page);
	});

	test('a test with a number finds a NeoDesk person and links their computers', async ({ page }) => {
		await open(page, '/admin/settings/integrations/lookup', PAGE);
		await rowMenu(page, 'Actions for NeoDesk', 'Test with a number…');
		const d = dialog(page, 'Test NeoDesk');
		await d.getByRole('textbox', { name: /^Number/ }).fill('+49 30 23125700');
		await d.getByRole('button', { name: 'Ask' }).click();
		await expect(d.getByText(/^Found in \d+ ms\.$/)).toBeVisible();
		await expect(d.getByRole('heading', { name: 'Nora Vogel' })).toBeVisible();
		const laptop = d.getByRole('link', { name: 'Open a remote session to VOGEL-LAPTOP' });
		await expect(laptop).toHaveAttribute('href', /\/remote\/481516234$/);
		await expect(laptop).toHaveAttribute('target', '_blank');
		await expect(
			d.getByText(/^GET http:\/\/127\.0\.0\.1:\d+\/api\/integrations\/neopbx\/contacts\?number=/)
		).toBeVisible();
		await expectNoAxeViolations(page);

		await d.getByRole('textbox', { name: /^Number/ }).fill('+49 30 23125799');
		await d.getByRole('button', { name: 'Ask' }).click();
		await expect(d.getByText('The provider knows nobody with +493023125799.')).toBeVisible();
		await d.getByRole('button', { name: 'Close' }).first().click();
		await page.reload();
		await expect(page.getByRole('row', { name: /NeoDesk/ })).toContainText('Answers');
	});

	test('a failing provider says why', async ({ page }) => {
		await open(page, '/admin/settings/integrations/lookup', PAGE);
		await rowMenu(page, 'Actions for Fernhill CRM', 'Test with a number…');
		const d = dialog(page, 'Test Fernhill CRM');
		await d.getByRole('textbox', { name: /^Number/ }).fill('+49 30 23125700');
		await d.getByRole('button', { name: 'Ask' }).click();
		// Looking up a host nobody has takes a name server its time
		await expect(d.getByText('The provider could not be reached.').first()).toBeVisible({ timeout: SLOW });
	});

	test('adds a provider from the generic template after a step-up, moves it, switches it off and deletes it', async ({
		page
	}) => {
		await open(page, '/admin/settings/integrations/lookup', PAGE);
		await page.getByRole('button', { name: 'Add provider' }).click();
		const s = dialog(page, 'Add a lookup provider');
		await s
			.getByRole('combobox', { name: 'Template' })
			.selectOption({ label: 'Contact API with JSON (example)' });
		await s.getByRole('textbox', { name: /^Name/ }).fill('Ticket desk');
		await s.getByRole('textbox', { name: /^Address/ }).fill('https://tickets.fernhill.example/api');
		await s.getByLabel(/^Key, token or password/).fill('made-up-key');
		await s.getByRole('checkbox', { name: 'Support' }).check();
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/lookup\/providers$/);
		await s.getByRole('button', { name: 'Add provider' }).click();
		const body = bodyOf(await sent);
		expect(body).toMatchObject({
			template: 'rest_json',
			name: 'Ticket desk',
			auth_kind: 'api_key',
			secret: 'made-up-key'
		});
		const added = toast(page, 'Ticket desk was added.');
		await stepUpIfAsked(page, added);
		await expect(added).toBeVisible({ timeout: SLOW });
		const row = page.getByRole('row', { name: /Ticket desk/ });
		await expect(row).toContainText('Support');
		await expect(row).not.toContainText('made-up-key');

		const ordered = nextRequest(page, 'PUT', /^\/api\/lookup\/providers\/order$/);
		await rowMenu(page, 'Actions for Ticket desk', 'Move up');
		const ids = bodyOf(await ordered).ids as string[];
		await expect(toast(page, 'Ticket desk has a new place in the order.')).toBeVisible({ timeout: SLOW });
		const rows = page.getByRole('table', { name: 'Providers' }).getByRole('row');
		await expect(rows.nth(2)).toContainText('Ticket desk');
		expect(ids).toHaveLength(3);

		await rowMenu(page, 'Actions for Ticket desk', 'Switch off');
		await expect(toast(page, 'Ticket desk is off.')).toBeVisible({ timeout: SLOW });
		await expect(page.getByRole('row', { name: /Ticket desk/ })).toContainText('Off');

		await rowMenu(page, 'Actions for Ticket desk', 'Delete…');
		await confirm(page, 'Delete the lookup provider?', 'Delete');
		await expect(toast(page, 'Ticket desk was deleted.')).toBeVisible({ timeout: SLOW });
		await expect(page.getByRole('row', { name: /Ticket desk/ })).toHaveCount(0);
	});
});

test.describe('The web caller', () => {
	test.use({ role: 'user' });

	test('can name the other party of an own recent call', async ({ page }) => {
		const res = await page.request.get('/api/phonebook/lookup?number=300');
		expect(res.status()).toBe(200);
		expect((await res.json()).data).toMatchObject({ source: 'extension', name: 'Mira Novak' });
	});

	test('cannot look up an unrelated number or search for contacts', async ({ page }) => {
		const number = await page.request.get('/api/phonebook/lookup?number=%2B493023125700');
		expect(number.status()).toBe(404);
		expect((await number.json()).code).toBe('call_not_found');
		const search = await page.request.get('/api/lookup/search?q=vogel');
		expect(search.status()).toBe(403);
		expect((await search.json()).code).toBe('permission_denied');
	});

	test('cannot see or change the providers', async ({ page }) => {
		const res = await page.request.get('/api/lookup/providers');
		expect(res.status()).toBe(403);
	});
});

test.describe('A receptionist', () => {
	test.use({ role: 'receptionist' });

	test('can search NeoDesk for contacts and their devices', async ({ page }) => {
		const res = await page.request.get('/api/lookup/search?q=vogel');
		expect(res.status()).toBe(200);
		const { data } = await res.json();
		const contact = data.items.find((item: { name: string }) => item.name === 'Nora Vogel');
		expect(contact).toMatchObject({
			provider_name: 'NeoDesk',
			devices: [{ name: 'VOGEL-LAPTOP' }, { name: 'VOGEL-EMPFANG' }]
		});
	});
});

test.describe('A manager', () => {
	test.use({ role: 'manager' });

	test('has no lookup providers in the navigation', async ({ page }) => {
		await page.goto('/admin/settings');
		await expect(page.getByRole('link', { name: 'Lookup providers' })).toHaveCount(0);
	});
});
