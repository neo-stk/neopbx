/**
 * People against a seeded server (Fernhill IT, cmd/devseed): Add a person
 * makes the account and its extension with the next free number of the
 * department, the person's page shows them and saves a change, and a group
 * admin of Sales sees Sales's people only. The test stack runs without
 * Asterisk, so every reach of a person with devices is "Not known".
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/people/people-stack.spec.ts
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { uniqueName, write } from '../stack.ts';
import { ownerApi } from '../extensions/actions.ts';
import { addPerson, dialog, nextRequest } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

/**
 * Deletes the account the test made and its extension through the API: only
 * the person whose username is exactly that one, never another the search
 * also finds.
 */
async function cleanUp(baseURL: string, username: string): Promise<void> {
	const s = await ownerApi(baseURL);
	try {
		const res = await s.ctx.get(`/api/people?q=${encodeURIComponent(username)}`);
		const items = (
			(await res.json()) as {
				data: { items: { user: { id: string; username: string }; extension: { id: string } | null }[] };
			}
		).data.items;
		for (const p of items.filter((p) => p.user.username === username)) {
			if (p.extension) await write(s, 'DELETE', `/api/extensions/${p.extension.id}`);
			await write(s, 'DELETE', `/api/users/${p.user.id}`);
		}
	} finally {
		await s.ctx.dispose();
	}
}

test('lists the seeded people with what a caller meets, and axe finds nothing', async ({ page }) => {
	await page.goto(`${UI}/admin/people`);
	await expect(page.getByRole('heading', { level: 1, name: 'People' })).toBeVisible();
	const rows = page.getByRole('list', { name: 'People' });
	await expect(rows.getByRole('link', { name: /^Lea Brandt 202/ })).toBeVisible();
	await expect(rows.getByRole('link', { name: /^Clara Fernhill/ })).toBeVisible();
	await expect(page.getByText('This server runs without the phone engine')).toBeVisible();
	await expectNoAxeViolations(page);
});

test('Add a person makes the account and the next free extension, and the page saves a change', async ({
	page,
	baseURL
}) => {
	const username = uniqueName('hannah');
	try {
		await page.goto(`${UI}/admin/people`);
		// One request makes the account and the extension (#812)
		const person = nextRequest(page, 'POST', /^\/api\/people$/);
		await addPerson(page, {
			username,
			firstName: 'Hannah',
			lastName: 'Richter',
			email: `${username}@fernhill.example`
		});
		const number = (JSON.parse((await person).postData() ?? '{}') as { extension: { number: string } })
			.extension.number;
		expect(number).toMatch(/^[1-9]\d+$/);
		const sheet = dialog(page, 'Ready for Hannah Richter');
		await expect(sheet.getByText(`Extension ${number} created`)).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'Invite to the app' })).toBeVisible();
		await sheet.getByRole('button', { name: 'Done' }).click();

		await page.getByRole('searchbox', { name: 'Search name or extension' }).fill(username);
		// The whole list holds her too: a click before the search has applied can
		// go down on her row and come up on the one that took its place, and
		// then opens nobody
		await expect(page.getByRole('list', { name: 'People' }).getByRole('link')).toHaveCount(1);
		await page.getByRole('link', { name: /^Hannah Richter/ }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Hannah Richter' })).toBeVisible();
		await expect(page.getByText(`Extension ${number}`, { exact: true })).toBeVisible();
		await expect(page.getByText('No desk phone or app is linked yet.')).toBeVisible();
		await page.getByLabel('Last name').fill('Richter-Lang');
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && /\/api\/users\/\d+$/.test(r.url())
		);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		expect((await saved).ok()).toBe(true);
		await expect(page.getByRole('heading', { level: 1, name: 'Hannah Richter-Lang' })).toBeVisible();
	} finally {
		await cleanUp(baseURL!, username);
	}
});

test.describe('a group admin of Sales', () => {
	test.use({ role: 'group_admin' });

	test("sees Sales's people only", async ({ page }) => {
		await page.goto(`${UI}/admin/people`);
		const rows = page.getByRole('list', { name: 'People' });
		await expect(rows.getByRole('link', { name: /^Tobias Lang/ })).toBeVisible();
		await expect(rows.getByRole('link', { name: /^Clara Fernhill/ })).toHaveCount(0);
	});
});

test.describe('a user', () => {
	test.use({ role: 'user' });

	test('may not open People', async ({ page }) => {
		await page.goto(`${UI}/admin/people`);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
	});
});
