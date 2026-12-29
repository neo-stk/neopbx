/**
 * A website visitor and an agent in the web caller chat through the real
 * server (#614, docs/live-chat.md "Chats in the agents' chat"): the
 * visitor's chat arrives in Ben Schulz's chat as the channel "web", Ben
 * sees who the visitor is and answers, the visitor sees the answer live,
 * and Ben's close ends the visitor's chat. The test serves a page with
 * the embed tag on its own origin and makes a widget for it whose chats
 * go to Ben's extension. Runs in Chromium and Firefox.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test livechat/caller-chat
 */
import http from 'node:http';
import type net from 'node:net';
import type { Browser, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession, write, type ApiSession } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
// Two browsers, a poll and the outbox: more than the default 30 seconds in Firefox
test.setTimeout(120_000);
test.use({ allowProblems: /\/ws\/sip|WebSocket connection/ });

const server = (process.env.NEOPBX_URL ?? '').replace(/\/$/, '');

let owner: ApiSession;
let site: { origin: string; close: () => Promise<void> };
let widgetId = '';
let publicKey = '';

test.beforeAll(async () => {
	owner = await keptSession(server, authFile('owner'));
	const s = http.createServer((_req, res) => {
		res.setHeader('Content-Type', 'text/html; charset=utf-8');
		res.end(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Backup plans</title></head>
<body><main><h1>Fernhill IT backup plans</h1></main>
<script src="${server}/widget/v1/widget.js" data-neopbx-widget="${publicKey}" async></script></body></html>`);
	});
	await new Promise<void>((done) => s.listen(0, '127.0.0.1', done));
	const { port } = s.address() as net.AddressInfo;
	site = { origin: `http://localhost:${port}`, close: () => new Promise((done) => s.close(() => done())) };
	// Ben Schulz (e2e_user) takes the widget's chats at his extension.
	const get = async <T>(url: string): Promise<T> =>
		((await (await owner.ctx.get(url)).json()) as { data: T }).data;
	const users = await get<{ items: { id: string; username: string }[] }>('/api/users?q=e2e_user');
	const ben = users.items.find((u) => u.username === 'e2e_user');
	expect(ben, 'Ben Schulz').toBeTruthy();
	const exts = await get<{ items: { id: string; account_id: string | null }[] }>('/api/extensions?limit=200');
	const ext = exts.items.find((e) => e.account_id === ben!.id);
	expect(ext, "Ben's extension").toBeTruthy();
	const w = await write<{ id: string; public_key: string }>(owner, 'POST', '/api/live-chat/widgets', {
		name: 'Backup site',
		allowed_origins: [site.origin],
		challenge: 'off',
		destination: { kind: 'extension', id: ext!.id },
		prechat: { name: 'optional', email: 'optional', phone: 'off' }
	});
	widgetId = w.id;
	publicKey = w.public_key;
});

test.afterAll(async () => {
	if (widgetId) await write(owner, 'DELETE', `/api/live-chat/widgets/${widgetId}`);
	await site?.close();
	await owner?.ctx.dispose();
});

/** A visitor's browser on the website, with the widget's shadow root open for the test */
async function visitorPage(browser: Browser): Promise<Page> {
	const ctx = await browser.newContext({ locale: 'en-GB' });
	await ctx.addInitScript(() => {
		const attach = Element.prototype.attachShadow;
		Element.prototype.attachShadow = function (init: ShadowRootInit) {
			return attach.call(this, { ...init, mode: 'open' });
		};
	});
	const page = await ctx.newPage();
	await page.goto(site.origin);
	return page;
}

/** Ben in the web caller's chat */
async function agentPage(browser: Browser): Promise<Page> {
	const ctx = await browser.newContext({
		storageState: authFile('user'),
		viewport: { width: 1280, height: 800 }
	});
	const page = await ctx.newPage();
	// One client id for every run, so Ben's browser reuses one device (docs/own-devices.md)
	await page.addInitScript(() => {
		localStorage.setItem('neopbx_caller_first_run', 'done');
		localStorage.setItem('neopbx_client_id', 'e2e-livechat-agent-0001');
	});
	await page.goto(`${UI}/phone/chat`);
	// The caller's first load takes longer than the default on a busy runner
	await expect(page.locator('.np-app')).toBeVisible({ timeout: 30_000 });
	return page;
}

test('a visitor and an agent in the web caller chat both ways, and the agent’s close ends the visitor’s chat', async ({
	browser
}) => {
	const stamp = Date.now();
	// Ben is signed in first: the widget takes chats only while an agent is there (#1030).
	const ben = await agentPage(browser);
	const visitor = await visitorPage(browser);
	try {
		// The visitor starts a chat: someone is there.
		await visitor.getByRole('button', { name: 'Chat with us' }).click();
		await expect(visitor.getByRole('button', { name: 'Start the chat' })).toBeVisible();
		await visitor.getByLabel('Name').fill(`Pia ${stamp}`);
		await visitor.getByLabel('Message', { exact: true }).fill('Is my backup running?');
		await visitor.getByRole('button', { name: 'Start the chat' }).click();
		const log = visitor.getByRole('log', { name: 'Messages' });
		await expect(log.getByText('Is my backup running?')).toBeVisible({ timeout: 30_000 });

		// It arrives in Ben's chat, live, as his conversation.
		const list = ben.getByRole('list', { name: 'Conversations' });
		const row = list.getByRole('button', { name: new RegExp(`^(\\d+ )?Pia ${stamp}\\b`) });
		await expect(row).toBeVisible({ timeout: 30_000 });
		await row.click();
		const side = ben.locator('.np-chat-thread');
		await expect(side.getByRole('heading', { level: 2, name: `Pia ${stamp}`, exact: true })).toBeVisible();
		const thread = side.getByRole('list', { name: `Messages with Pia ${stamp}` });
		await expect(thread.getByText('Is my backup running?')).toBeVisible();

		// Ben sees who the visitor is and where they are.
		await side.getByRole('button', { name: 'Conversation actions' }).click();
		await ben.getByRole('button', { name: 'About the visitor' }).click();
		const facts = ben.locator('[data-sheet="chat-visitor"]');
		await expect(facts.getByText('Backup site')).toBeVisible();
		await expect(facts.getByRole('link', { name: 'Backup plans' })).toHaveAttribute(
			'href',
			`${site.origin}/`
		);
		await expectNoAxeViolations(ben);
		await ben.keyboard.press('Escape');
		await expect(facts).toHaveCount(0);

		// Ben answers; the visitor sees it without reloading, and writes back.
		const field = side.getByRole('textbox', { name: `Message to Pia ${stamp}` });
		await field.fill('Yes, it ran at two this morning.');
		await field.press('Enter');
		await expect(log.getByText('Yes, it ran at two this morning.')).toBeVisible({ timeout: 30_000 });
		await visitor.getByRole('textbox', { name: 'Message' }).fill('Great, thank you!');
		await visitor.getByRole('textbox', { name: 'Message' }).press('Enter');
		await expect(thread.getByText('Great, thank you!')).toBeVisible({ timeout: 30_000 });

		// Ben marks it dealt with: the visitor's chat ends.
		await side.getByRole('button', { name: 'Conversation actions' }).click();
		await ben.getByRole('button', { name: 'Mark dealt with…' }).click();
		await ben.locator('[data-sheet="chat-confirm"]').getByRole('button', { name: 'Mark dealt with' }).click();
		await expect(log.getByText('The agent ended the chat.')).toBeVisible({ timeout: 30_000 });
	} finally {
		await visitor.context().close();
		await ben.context().close();
	}
});

test('the visitor ending the chat closes the agent’s conversation', async ({ browser }) => {
	const stamp = Date.now();
	// Ben is signed in first: the widget takes chats only while an agent is there (#1030).
	const ben = await agentPage(browser);
	const visitor = await visitorPage(browser);
	try {
		await visitor.getByRole('button', { name: 'Chat with us' }).click();
		await visitor.getByLabel('Name').fill(`Max ${stamp}`);
		await visitor.getByLabel('Message', { exact: true }).fill('Just looking.');
		await visitor.getByRole('button', { name: 'Start the chat' }).click();
		const row = ben
			.getByRole('list', { name: 'Conversations' })
			.getByRole('button', { name: new RegExp(`^(\\d+ )?Max ${stamp}\\b`) });
		await expect(row).toBeVisible({ timeout: 30_000 });
		await row.click();
		const side = ben.locator('.np-chat-thread');
		await visitor.getByRole('button', { name: 'End chat' }).click();
		await expect(side.getByText('The visitor left the chat.')).toBeVisible({ timeout: 30_000 });
		await expect(side.getByRole('textbox', { name: `Message to Max ${stamp}` })).toHaveCount(0);
	} finally {
		await visitor.context().close();
		await ben.context().close();
	}
});
