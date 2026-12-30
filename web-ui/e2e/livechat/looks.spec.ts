/**
 * A widget's look from the sheet to the website (#617, docs/live-chat.md "The
 * look"): the owner gives it an icon, IBM Plex Sans and an opening and sees it
 * in the preview; Ben Schulz agrees on Your account that visitors see his
 * picture; a visitor on the website sees all of it. Runs in Chromium and
 * Firefox.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test livechat/looks
 */
import { readFileSync } from 'node:fs';
import path from 'node:path';
import type { Locator } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';
import { visitorPage, website, type Website } from './site.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.setTimeout(120_000);
test.use({ allowProblems: /\/ws\/sip|WebSocket connection/ });

const server = (process.env.NEOPBX_URL ?? '').replace(/\/$/, '');
const picture = {
	name: 'picture.png',
	mimeType: 'image/png',
	buffer: readFileSync(path.join(import.meta.dirname, '../../static/img/brand/app-icon-180.png'))
};

let owner: ApiSession;
let ben: ApiSession;
let site: Website;
let widgetId = '';
let publicKey = '';

test.beforeAll(async () => {
	owner = await keptSession(server, authFile('owner'));
	ben = await keptSession(server, authFile('user'));
	site = await website(() => publicKey);
	const get = async <T>(url: string): Promise<T> =>
		((await (await owner.ctx.get(url)).json()) as { data: T }).data;
	const me = ((await (await ben.ctx.get('/api/me')).json()) as { data: { id: string } }).data;
	const exts = await get<{ items: { id: string; account_id: string | null }[] }>('/api/extensions?limit=200');
	const w = await write<{ id: string; public_key: string }>(owner, 'POST', '/api/live-chat/widgets', {
		name: 'Look test',
		allowed_origins: [site.origin],
		challenge: 'off',
		destination: { kind: 'extension', id: exts.items.find((e) => e.account_id === me.id)!.id },
		prechat: { name: 'off', email: 'off', phone: 'off' }
	});
	widgetId = w.id;
	publicKey = w.public_key;
});

test.afterAll(async () => {
	if (widgetId) await write(owner, 'DELETE', `/api/live-chat/widgets/${widgetId}`);
	await write(ben, 'PATCH', '/api/me', { picture_on_websites: false });
	await write(ben, 'DELETE', '/api/me/avatar');
	await site?.close();
	await owner?.ctx.dispose();
	await ben?.ctx.dispose();
});

/** Whether the browser has loaded and drawn the picture */
const drawn = (img: Locator) => img.evaluate((e: HTMLImageElement) => e.complete && e.naturalWidth > 0);

test('the look a widget gets in the console is the look on the website, with the picture of an agent who agreed', async ({
	browser
}) => {
	const admin = await browser.newContext({ storageState: authFile('owner') });
	const page = await admin.newPage();
	await page.goto(`${UI}/admin/messaging/live-chat`);
	await page.getByRole('button', { name: 'Actions for Look test' }).click();
	await page.getByRole('menuitem', { name: /^Edit/ }).click();
	const sheet = page.getByRole('dialog', { name: /Look test/ });
	await sheet.locator('.icon-field input[type=file]').setInputFiles(picture);
	await sheet.getByLabel('Font', { exact: true }).selectOption({ label: 'IBM Plex Sans' });
	await sheet.getByLabel('How the chat opens').selectOption({ label: 'Slide up' });
	await expect(sheet.getByRole('group', { name: 'Preview' })).toBeVisible();
	await expect
		.poll(() =>
			page.evaluate(() => document.fonts.check('16px NeoPBXWidget', 'a') && document.fonts.size > 0)
		)
		.toBe(true);
	await expectNoAxeViolations(page, '.widget-sheet');
	await sheet.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(sheet).toBeHidden();
	await admin.close();

	// Ben chooses a picture and agrees
	const account = await browser.newContext({ storageState: authFile('user') });
	const mine = await account.newPage();
	await mine.goto(`${UI}/account`);
	const agree = mine.getByRole('checkbox', { name: 'Show my picture to visitors of our websites' });
	await expect(mine.getByRole('heading', { name: 'Profile' })).toBeVisible();
	await expect(agree).toHaveCount(0);
	await mine.locator('.picture-edit input[type=file]').setInputFiles(picture);
	await agree.check();
	await mine.getByRole('button', { name: 'Save profile' }).click();
	await expect
		.poll(
			async () =>
				((await (await ben.ctx.get('/api/me')).json()) as { data: { picture_on_websites: boolean } }).data
					.picture_on_websites
		)
		.toBe(true);

	const visitor = await visitorPage(browser, site.origin);
	try {
		const launcher = visitor.getByRole('button', { name: 'Chat with us' });
		await expect.poll(() => drawn(launcher.locator('img'))).toBe(true);
		await launcher.click();
		const panel = visitor.getByRole('dialog');
		await expect(panel).toBeVisible();
		expect(await panel.evaluate((e) => getComputedStyle(e).animationName)).toBe('s');
		await expect
			.poll(() => visitor.evaluate(() => [...document.fonts].some((f) => f.status === 'loaded')))
			.toBe(true);
		await panel.getByLabel('Message', { exact: true }).fill('Do you have this in blue?');
		await panel.getByRole('button', { name: 'Start the chat' }).click();
		const chats = async () =>
			(
				(await (await ben.ctx.get('/api/chat/conversations?show=mine')).json()) as {
					data: { items: { id: string; title: string }[] };
				}
			).data.items;
		await expect
			.poll(async () => (await chats()).some((c) => c.title === 'Look test'), { timeout: 30_000 })
			.toBe(true);
		const chat = (await chats()).find((c) => c.title === 'Look test')!;
		await write(ben, 'POST', `/api/chat/conversations/${chat.id}/messages`, { body: 'Yes, we do.' });
		const answer = visitor.getByRole('log', { name: 'Messages' }).locator('.m.out');
		await expect(answer).toContainText('Yes, we do.', { timeout: 30_000 });
		await expect.poll(() => drawn(answer.locator('img'))).toBe(true);
	} finally {
		await visitor.context().close();
		await account.close();
	}
});
