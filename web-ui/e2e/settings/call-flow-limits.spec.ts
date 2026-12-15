/**
 * Settings › Server, Call flow messages against a seeded server
 * (.github/test-stack/up.sh): the five limits on what call flows send
 * (#1644). The owner changes one and it stays after a reload; another
 * administrator reads it back; a value out of range is named at its field;
 * a manager, who has no server.config, sees no settings and cannot change
 * the limits through the API. The server's limits are put back at the end.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test call-flow-limits
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession } from '../stack.ts';
import { openMore, owner, ownerSteppedUp, saveChanges } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const PATH = '/api/call-flows/settings';
let before: Record<string, unknown> | null = null;

async function openLimits(page: import('@playwright/test').Page): Promise<void> {
	await page.goto(`${UI}/admin/settings/server`);
	await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
	await openMore(page, 'Call flow messages');
}

test.beforeAll(async ({ baseURL }) => {
	const s = await owner(baseURL!);
	before = (await (await s.ctx.get(PATH)).json()).data;
	await s.ctx.dispose();
});

test.afterAll(async ({ baseURL }) => {
	if (!before) return;
	await ownerSteppedUp(baseURL!);
	const s = await owner(baseURL!);
	await s.ctx.fetch(PATH, { method: 'PATCH', headers: { 'X-CSRF-Token': s.csrf }, data: before });
	await s.ctx.dispose();
});

test('the owner changes a limit, a value out of range is named at its field, and axe finds nothing', async ({
	page,
	baseURL
}) => {
	await ownerSteppedUp(baseURL!);
	await openLimits(page);
	const texts = page.getByRole('textbox', { name: 'Texts per flow and hour' });
	await expect(texts).toHaveValue(String(before!.sms_per_flow_hour));
	await expectNoAxeViolations(page);
	await expect(
		page.getByText(/Every message a flow tries counts, also one that is not delivered\./)
	).toBeVisible();
	// The seeded server's number format decides the separator
	await expect(page.getByText(/^From 1 to 10\D?000\. A new server has 20\.$/)).toBeVisible();
	await texts.fill('0');
	await expect(page.getByText(/^Enter a whole number from 1 to 10\D?000\.$/)).toBeVisible();
	await texts.fill('25');
	await saveChanges(page);
	await page.reload();
	await openMore(page, 'Call flow messages');
	await expect(page.getByRole('textbox', { name: 'Texts per flow and hour' })).toHaveValue('25');
});

test.describe('another administrator', () => {
	test.use({ role: 'system_admin' });
	test('reads the saved limit back', async ({ page }) => {
		await openLimits(page);
		await expect(page.getByRole('textbox', { name: 'Texts per flow and hour' })).toHaveValue('25');
	});
});

test.describe('a manager', () => {
	test.use({ role: 'manager' });
	test('sees no limits and cannot change them', async ({ page, baseURL }) => {
		await page.goto(`${UI}/admin/settings/server`);
		await expect(page.getByRole('textbox', { name: 'Texts per flow and hour' })).toHaveCount(0);
		const s = await keptSession(baseURL!, authFile('manager'));
		const read = await s.ctx.get(PATH);
		const change = await s.ctx.fetch(PATH, {
			method: 'PATCH',
			headers: { 'X-CSRF-Token': s.csrf },
			data: { sms_per_flow_hour: 9999 }
		});
		await s.ctx.dispose();
		expect(read.status()).toBe(403);
		expect(change.status()).toBe(403);
	});
});
