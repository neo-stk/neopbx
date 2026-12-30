/**
 * A visitor on a company's website and an agent in the console, through
 * the real server (docs/live-chat.md). The test serves a page with the
 * embed tag on http://localhost:<port>, an origin of its own, and makes a
 * widget for it as the owner. The widget draws itself in a closed shadow
 * root; the visitor's page opens it for the test, so Playwright can find
 * the widget's controls.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test livechat
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { dialog } from '../people/actions.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';
import { visitorPage, website, type Website } from './site.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const server = (process.env.NEOPBX_URL ?? '').replace(/\/$/, '');

let owner: ApiSession;
let site: Website;
let other: Website;
let widgetId = '';
let publicKey = '';

test.beforeAll(async () => {
	owner = await keptSession(server, authFile('owner'));
	site = await website(() => publicKey);
	other = await website(() => publicKey);
	const w = await write<{ id: string; public_key: string }>(owner, 'POST', '/api/live-chat/widgets', {
		name: 'Visitor test',
		allowed_origins: [site.origin],
		prechat: { name: 'required', email: 'optional', phone: 'off' }
	});
	widgetId = w.id;
	publicKey = w.public_key;
});

test.afterAll(async () => {
	if (widgetId) await write(owner, 'DELETE', `/api/live-chat/widgets/${widgetId}`);
	await site?.close();
	await other?.close();
	await owner?.ctx.dispose();
});

test('the widget shows on a listed site in the visitor’s language, and the page’s styles do not reach it', async ({
	browser
}) => {
	const page = await visitorPage(browser, site.origin, 'de-DE');
	const open = page.getByRole('button', { name: 'Chatte mit uns' });
	await expect(open).toBeVisible();
	expect(await open.evaluate((b) => getComputedStyle(b).color)).not.toBe('rgb(255, 0, 0)');
	await open.click();
	const panel = page.getByRole('dialog');
	await expect(panel).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(panel).toBeHidden();
	await expect(open).toBeFocused();
	await page.context().close();
});

test('a site the widget does not list gets no widget', async ({ browser }) => {
	// The server answers 403 without a CORS header, so the browser
	// refuses the answer to the page.
	let refused: Promise<import('@playwright/test').Request> | undefined;
	const page = await visitorPage(browser, other.origin, 'en-GB', (p) => {
		refused = p.waitForEvent('requestfailed', (r) => r.url().includes('/config'));
	});
	await refused;
	await expect(page.getByRole('button', { name: 'Chat with us' })).toHaveCount(0);
	await page.context().close();
});

test('nobody to chat with: the visitor leaves a message, and the agent finds it with the page', async ({
	browser,
	page
}) => {
	const visitor = await visitorPage(browser, site.origin);
	await visitor.getByRole('button', { name: 'Chat with us' }).click();
	await expect(visitor.getByText('We are not available right now.', { exact: false })).toBeVisible();
	await visitor.getByLabel('Name').fill('Pia <img src=x onerror=alert(1)>');
	await visitor.getByLabel('Mail').fill('pia.brandt@example.com');
	await visitor.getByLabel('Message', { exact: true }).fill('<script>alert(1)</script> Please call me back.');
	await visitor.getByRole('button', { name: 'Send message' }).click();
	await expect(visitor.getByRole('status')).toHaveText('Thank you. We will get back to you.', {
		timeout: 30_000
	});
	await visitor.context().close();

	await page.goto(`${UI}/live-chat?tab=visitors`);
	const row = page.getByRole('row', { name: /Pia <img src=x onerror=alert\(1\)>/ });
	await expect(row).toContainText('Message left');
	await expect(row).toContainText('Backup for small offices');
	await row.click();
	const sheet = dialog(page, /Pia <img/);
	await expect(sheet.locator('img')).toHaveCount(0);
	await expect(sheet).toContainText('Visitor test');
	await expect(sheet.getByRole('link', { name: 'Backup for small offices' })).toHaveAttribute(
		'href',
		`${site.origin}/`
	);
	await expectNoAxeViolations(page);
});

test('a destination nobody answers offers only the offline form', async ({ browser }) => {
	// 212 "Warehouse" is an extension without a person: nobody takes its chats.
	const exts = await owner.ctx.get('/api/extensions?q=212');
	const warehouse = (
		(await exts.json()) as { data: { items: { id: string; number: string }[] } }
	).data.items.find((x) => x.number === '212');
	await write(owner, 'PATCH', `/api/live-chat/widgets/${widgetId}`, {
		destination: { kind: 'extension', id: warehouse!.id }
	});
	const visitor = await visitorPage(browser, site.origin);
	await visitor.getByRole('button', { name: 'Chat with us' }).click();
	await expect(visitor.getByText('We are not available right now.', { exact: false })).toBeVisible();
	await expect(visitor.getByRole('button', { name: 'Send message' })).toBeVisible();
	await expect(visitor.getByRole('button', { name: 'Start the chat' })).toHaveCount(0);
	await visitor.context().close();
});
