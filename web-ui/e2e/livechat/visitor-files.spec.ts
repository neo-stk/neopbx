/**
 * A website visitor's files in the live chat widget through the real
 * server (#616, docs/live-chat.md "Files"): the visitor attaches files,
 * sees each as a line with its state, removes one, sends, and sees the
 * sent message with the files by name and size. Files the chat does not
 * take are refused in the browser, and the server's refusal shows too.
 * The visitor never gets a file back: the log has no link and no picture.
 * The test serves a page with the embed tag on its own origin and makes a
 * widget for it whose chats go to Ben Schulz's extension; Ben's session
 * makes the widget online.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test livechat/visitor-files
 */
import http from 'node:http';
import type net from 'node:net';
import type { Browser, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
test.setTimeout(90_000);

const server = (process.env.NEOPBX_URL ?? '').replace(/\/$/, '');

// A picture of one pixel.
const png = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
	'base64'
);
const file = (name: string, mimeType: string, buffer: Buffer | string) => ({
	name,
	mimeType,
	buffer: typeof buffer === 'string' ? Buffer.from(buffer) : buffer
});

let owner: ApiSession;
let ben: ApiSession;
let site: { origin: string; close: () => Promise<void> };
let widgetId = '';
let publicKey = '';

test.beforeAll(async () => {
	owner = await keptSession(server, authFile('owner'));
	// Ben's session, used now, makes the widget online (#1030).
	ben = await keptSession(server, authFile('user'));
	const s = http.createServer((_req, res) => {
		res.setHeader('Content-Type', 'text/html; charset=utf-8');
		res.end(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Router help</title></head>
<body><main><h1>Fernhill IT router help</h1></main>
<script src="${server}/widget/v1/widget.js" data-neopbx-widget="${publicKey}" async></script></body></html>`);
	});
	await new Promise<void>((done) => s.listen(0, '127.0.0.1', done));
	const { port } = s.address() as net.AddressInfo;
	site = { origin: `http://localhost:${port}`, close: () => new Promise((done) => s.close(() => done())) };
	const get = async <T>(url: string): Promise<T> =>
		((await (await owner.ctx.get(url)).json()) as { data: T }).data;
	const users = await get<{ items: { id: string; username: string }[] }>('/api/users?q=e2e_user');
	const benUser = users.items.find((u) => u.username === 'e2e_user');
	const exts = await get<{ items: { id: string; account_id: string | null }[] }>('/api/extensions?limit=200');
	const ext = exts.items.find((e) => e.account_id === benUser?.id);
	expect(ext, "Ben's extension").toBeTruthy();
	const w = await write<{ id: string; public_key: string }>(owner, 'POST', '/api/live-chat/widgets', {
		name: 'Router help',
		allowed_origins: [site.origin],
		challenge: 'off',
		destination: { kind: 'extension', id: ext!.id },
		prechat: { name: 'optional', email: 'off', phone: 'off' }
	});
	widgetId = w.id;
	publicKey = w.public_key;
});

test.afterAll(async () => {
	if (widgetId) await write(owner, 'DELETE', `/api/live-chat/widgets/${widgetId}`);
	await site?.close();
	await owner?.ctx.dispose();
	await ben?.ctx.dispose();
});

/** A visitor in a running chat, with the widget's shadow root open for the test */
async function visitorInChat(browser: Browser, name: string): Promise<Page> {
	await ben.ctx.get('/api/console/bootstrap');
	const ctx = await browser.newContext({ locale: 'en-GB' });
	await ctx.addInitScript(() => {
		const attach = Element.prototype.attachShadow;
		Element.prototype.attachShadow = function (init: ShadowRootInit) {
			return attach.call(this, { ...init, mode: 'open' });
		};
	});
	const page = await ctx.newPage();
	await page.goto(site.origin);
	await page.getByRole('button', { name: 'Chat with us' }).click();
	await page.getByLabel('Name').fill(name);
	await page.getByLabel('Message', { exact: true }).fill('My router blinks red.');
	await page.getByRole('button', { name: 'Start the chat' }).click();
	await expect(page.getByRole('log', { name: 'Messages' }).getByText('My router blinks red.')).toBeVisible({
		timeout: 30_000
	});
	return page;
}

async function choose(page: Page, files: ReturnType<typeof file>[]) {
	const chooser = page.waitForEvent('filechooser');
	await page.getByRole('button', { name: 'Attach files' }).click();
	await (await chooser).setFiles(files);
}

test('a visitor attaches files, removes one, sends the rest and sees them by name, also after a reload', async ({
	browser
}) => {
	const stamp = Date.now();
	const page = await visitorInChat(browser, `Pia ${stamp}`);
	try {
		await choose(page, [
			file('router.png', 'image/png', png),
			file('notes.txt', 'text/plain', 'The router in room 4 blinks red.'),
			file('extra.txt', 'text/plain', 'Not this one.')
		]);
		const list = page.getByRole('list', { name: 'Files to send' });
		await expect(list.getByRole('listitem')).toHaveCount(3);
		await expect(list.getByRole('listitem').filter({ hasText: 'router.png' })).toContainText('70 B');
		await expect(list.getByRole('listitem').filter({ hasText: 'notes.txt' })).toContainText('32 B');
		await expect(list.getByRole('listitem').filter({ hasText: 'extra.txt' })).toContainText('13 B');
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Remove extra.txt' }).click();
		await expect(list.getByRole('listitem')).toHaveCount(2);
		await expect(page.getByRole('textbox', { name: 'Message' })).toBeFocused();
		// Files alone, without text.
		await page.getByRole('button', { name: 'Send', exact: true }).click();
		const log = page.getByRole('log', { name: 'Messages' });
		const sent = log.locator('.m.in').last();
		await expect(sent).toContainText('router.png 70 B');
		await expect(sent).toContainText('notes.txt 32 B');
		await expect(sent).not.toContainText('extra.txt');
		await expect(list).toBeHidden();
		await expect(log.locator('a, img')).toHaveCount(0);

		// Ben's conversation has the two files.
		const convs = (
			(await (await ben.ctx.get('/api/chat/conversations?show=mine&limit=50')).json()) as {
				data: { items: { id: string; title: string }[] };
			}
		).data.items;
		const conv = convs.find((c) => c.title === `Pia ${stamp}`);
		expect(conv, "Pia's conversation").toBeTruthy();
		const msgs = (
			(await (await ben.ctx.get(`/api/chat/conversations/${conv!.id}/messages`)).json()) as {
				data: { items: { attachments?: { name: string }[] }[] };
			}
		).data.items;
		expect(msgs.at(-1)?.attachments?.map((a) => a.name)).toEqual(['router.png', 'notes.txt']);

		// After a reload the poll brings the files back, by name.
		await page.reload();
		await expect(page.getByRole('log', { name: 'Messages' }).locator('.m.in').last()).toContainText(
			'router.png 70 B'
		);
	} finally {
		await page.context().close();
	}
});

test('the browser refuses an SVG and a file over the limit, and the server’s refusal shows', async ({
	browser
}) => {
	// 1 MB a day: no file over 1 MB.
	await write(owner, 'PATCH', `/api/live-chat/widgets/${widgetId}`, { visitor_files_mb_per_day: 1 });
	const page = await visitorInChat(browser, `Jonas ${Date.now()}`);
	try {
		const uploads: string[] = [];
		page.on('request', (r) => {
			if (r.url().endsWith('/files')) uploads.push(r.url());
		});
		await choose(page, [
			file('logo.svg', 'image/svg+xml', '<svg xmlns="http://www.w3.org/2000/svg"></svg>'),
			file('scan.png', 'image/png', Buffer.alloc(1_500_000))
		]);
		const list = page.getByRole('list', { name: 'Files to send' });
		await expect(list.getByRole('listitem').filter({ hasText: 'logo.svg' })).toContainText(
			'This kind of file cannot be sent.'
		);
		await expect(list.getByRole('listitem').filter({ hasText: 'scan.png' })).toContainText(
			'Files can be up to 1 MB.'
		);
		await expect(list.getByRole('alert')).toHaveCount(2);
		expect(uploads).toHaveLength(0);

		// The widget stops taking files while the visitor is on the page.
		await write(owner, 'PATCH', `/api/live-chat/widgets/${widgetId}`, { visitor_files_mb_per_day: 0 });
		await choose(page, [file('notes.txt', 'text/plain', 'Serial 4711')]);
		await expect(list.getByRole('listitem')).toHaveCount(1);
		await expect(list.getByRole('listitem')).toContainText('This chat takes no files.');
		expect(uploads).toHaveLength(1);
		// Text still goes.
		await page.getByRole('textbox', { name: 'Message' }).fill('Then by text: serial 4711.');
		await page.getByRole('button', { name: 'Send', exact: true }).click();
		await expect(
			page.getByRole('log', { name: 'Messages' }).getByText('Then by text: serial 4711.')
		).toBeVisible();

		// After a reload the widget offers no files.
		await page.reload();
		await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Attach files' })).toHaveCount(0);
	} finally {
		await page.context().close();
		await write(owner, 'PATCH', `/api/live-chat/widgets/${widgetId}`, { visitor_files_mb_per_day: 200 });
	}
});
