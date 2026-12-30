/**
 * The web caller's Fax tab (/phone/fax) against a seeded server
 * (.github/test-stack/up.sh): the list of the boxes one reads with the
 * unread count, the search and the box filter of someone who reads two
 * boxes, a fax opened with its reader and each action of it, the sender
 * with several files, its preview and refusals, a fax on its way that is
 * cancelled and sent again, and a fax that arrives while the tab is open.
 * The owner's tests make two boxes of their own (internal numbers 881 and
 * 882; a fax to an internal number arrives at once, without Asterisk) and
 * delete them with their faxes, so they run beside the console's fax
 * tests, which count the seeded boxes' faxes.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test fax/caller-fax
 */
import type { APIRequestContext, Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, stepUpIfAsked } from '../people/actions.ts';
import { openMore } from '../settings/actions.ts';
import { ALONE_WAIT, holdAlone } from '../alone.ts';
import { LIVE, LIVE_PASSWORD } from '../call-pages/actions.ts';
import { ROLES, UI, e2ePassword } from '../roles.ts';
import { csrfOf, signInApi } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
// Without Asterisk the SIP socket is refused; the preview's refusals answer 422 on purpose
test.use({
	allowProblems:
		/\/ws\/sip|WebSocket connection|http 4(15|22): POST .*\/api\/faxes\/preview|status of 4(15|22)/
});

/** A 64 x 64 black and white PNG of stripes */
const PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAEAAAABAAQAAAACCEkxzAAAAGElEQVR4nGP4AAUMFDL4oYBSxqh7hpR7AJji/wFu7biAAAAAAElFTkSuQmCC',
	'base64'
);

interface Box {
	id: string;
	name: string;
	unread: number;
}

async function boxes(api: APIRequestContext, query = 'mine=true'): Promise<Box[]> {
	const res = await api.get(`/api/fax/boxes?${query}&limit=100`);
	return ((await res.json()) as { data: { items: Box[] } }).data.items;
}

/** Sends a fax from one of the person's boxes by the API; to 888 it lands in the office box at once */
async function sendByAPI(
	api: APIRequestContext,
	box: string,
	number: string,
	subject: string
): Promise<string> {
	const res = await api.post('/api/faxes', {
		headers: { 'X-CSRF-Token': await csrfOf(api) },
		multipart: {
			box_id: box,
			number,
			subject,
			file: { name: 'page.png', mimeType: 'image/png', buffer: PNG }
		}
	});
	expect(res.status(), await res.text()).toBe(201);
	return ((await res.json()) as { data: { id: string } }).data.id;
}

async function removeByAPI(api: APIRequestContext, ids: string[]): Promise<void> {
	if (!ids.length) return;
	await api.post('/api/faxes/delete', { headers: { 'X-CSRF-Token': await csrfOf(api) }, data: { ids } });
}

/** The received fax of a subject in the office box */
async function receivedWith(api: APIRequestContext, subject: string): Promise<string> {
	const res = await api.get('/api/faxes?mine=true&direction=in&limit=200');
	const items = ((await res.json()) as { data: { items: { id: string; subject: string }[] } }).data.items;
	const f = items.find((x) => x.subject === subject);
	expect(f, `a received fax "${subject}"`).toBeTruthy();
	return f!.id;
}

// The caller's first run (the audio check) is done; about:blank, where a test ends, has no storage
test.beforeEach(async ({ page }) => {
	await page.addInitScript(() => {
		try {
			localStorage.setItem('neopbx_caller_first_run', 'done');
		} catch {
			// about:blank
		}
	});
});

// Each page is a new browser of the person's, and a person may have only so many web callers:
// the ones these tests made go again, so the specs after them still get theirs
let devicesBefore = new Set<string>();
const devicesMade = new Set<string>();
test.beforeEach(async ({ page }) => {
	const res = await page.request.get('/api/me/devices?limit=500');
	const items = ((await res.json()) as { data?: { items?: { id: string }[] } }).data?.items ?? [];
	devicesBefore = new Set(items.map((d) => d.id));
	page.on('response', async (r) => {
		if (r.request().method() !== 'POST' || !r.url().endsWith('/api/webcaller/credentials') || !r.ok()) return;
		const body = (await r.json().catch(() => null)) as { data?: { device_id?: string } } | null;
		if (body?.data?.device_id) devicesMade.add(body.data.device_id);
	});
});
test.afterEach(async ({ page }) => {
	await page.goto('about:blank').catch(() => undefined);
	const headers = { 'X-CSRF-Token': await csrfOf(page.request) };
	for (const id of devicesMade) {
		if (!devicesBefore.has(id))
			await page.request.delete(`/api/me/devices/${id}`, { headers }).catch(() => undefined);
	}
	devicesMade.clear();
});

const tabLink = (page: Page) =>
	page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: /^Fax/ });
const row = (page: Page, text: string | RegExp) => page.locator('.np-fax-row').filter({ hasText: text });
/** The row of the received copy of a fax, by its subject */
const receivedRow = (page: Page, subject: string) =>
	page.getByRole('button', { name: new RegExp(`^(unread|received) Caller test A.*${subject}`) });

/** Two boxes of the owner's for these tests: A sends to B's internal number */
async function makeBoxes(api: APIRequestContext): Promise<{ a: string; b: string }> {
	const me = ((await (await api.get('/api/me')).json()) as { data: { id: string } }).data.id;
	const headers = { 'X-CSRF-Token': await csrfOf(api) };
	// What a run that stopped half way left
	for (const b of await boxes(api, 'kind=shared')) {
		if (b.name === 'Caller test A' || b.name === 'Caller test B')
			await api.delete(`/api/fax/boxes/${b.id}`, { headers });
	}
	const make = async (name: string, number: string) => {
		const res = await api.post('/api/fax/boxes', {
			headers,
			data: { name, kind: 'shared', number, member_ids: [me] }
		});
		expect(res.status(), await res.text()).toBe(201);
		return ((await res.json()) as { data: { id: string } }).data.id;
	};
	return { a: await make('Caller test A', '881'), b: await make('Caller test B', '882') };
}

/** The tab's name with a count */
const tabName = (n: number) => (n ? new RegExp(`^Fax\\s*${n} unread$`) : /^Fax$/);

/**
 * The tab shows the unread faxes of every box the person reads, without a
 * reload: `inB` of them in the box B, the others as the server counts them
 * now, as other files send and delete faxes in the seeded boxes meanwhile.
 */
async function expectUnread(page: Page, inB: number): Promise<void> {
	await expect(async () => {
		const mine = await boxes(page.request);
		expect(mine.find((b) => b.name === 'Caller test B')?.unread).toBe(inB);
		const all = mine.reduce((n, b) => n + b.unread, 0);
		await expect(tabLink(page)).toHaveAccessibleName(tabName(all), { timeout: 1_000 });
	}).toPass({ timeout: 10_000 });
}

/** The unread faxes in the box B, once the page shows its list */
async function unreadInB(page: Page): Promise<number> {
	await expect(page.locator('.np-fax-row').first()).toBeVisible();
	return (await boxes(page.request)).find((b) => b.name === 'Caller test B')?.unread ?? 0;
}

test.describe('the fax tab of someone who reads two boxes', () => {
	test.use({ role: 'owner', viewport: { width: 1440, height: 900 } });
	let own = { a: '', b: '' };
	test.beforeAll(async ({ browser }) => {
		const ctx = await browser.newContext({ storageState: 'e2e/.auth/owner.json' });
		own = await makeBoxes(ctx.request);
		await ctx.close();
	});
	test.afterAll(async ({ browser }) => {
		const ctx = await browser.newContext({ storageState: 'e2e/.auth/owner.json' });
		const headers = { 'X-CSRF-Token': await csrfOf(ctx.request) };
		for (const id of [own.a, own.b]) if (id) await ctx.request.delete(`/api/fax/boxes/${id}`, { headers });
		await ctx.close();
	});

	test('lists both boxes with the unread count, finds and filters, and axe finds nothing', async ({
		page
	}) => {
		const mine = (await boxes(page.request)).map((b) => b.name);
		expect(mine).toEqual(
			expect.arrayContaining(['Invoices', 'Office fax', 'Caller test A', 'Caller test B'])
		);
		const subject = `Caller list ${Date.now()}`;
		await sendByAPI(page.request, own.a, '882', subject);

		await open(page, '/phone/fax', 'Fax');
		await expectUnread(page, await unreadInB(page));
		await expect(row(page, subject)).toHaveCount(2);
		// The box filter, only for someone who reads more than one box
		const filter = page.getByRole('group', { name: 'Fax boxes' });
		await filter.getByRole('button', { name: 'Caller test B' }).click();
		await expect(row(page, subject)).toHaveCount(1);
		await expect(row(page, subject)).toContainText('Caller test A');
		await filter.getByRole('button', { name: 'All', exact: true }).click();
		// The search opens on demand: by subject, and none
		await page.getByRole('button', { name: 'Search faxes' }).click();
		await page.getByRole('searchbox', { name: 'Search faxes' }).fill(subject);
		await expect(page.locator('.np-fax-row')).toHaveCount(2);
		await page.getByRole('searchbox', { name: 'Search faxes' }).fill('no fax has this subject');
		await expect(page.getByText('No fax matches.')).toBeVisible();
		await page.getByRole('searchbox', { name: 'Search faxes' }).fill('');
		await expectNoAxeViolations(page);
	});

	test('opens a fax with its pages and reads it; marks it unread, forwards it, answers it and deletes it', async ({
		page
	}) => {
		const subject = `Caller open ${Date.now()}`;
		await sendByAPI(page.request, own.a, '882', subject);
		const id = await receivedWith(page.request, subject);
		const limits = (await (await page.request.get('/api/fax/limits')).json()) as { data: { pdf: boolean } };

		await open(page, '/phone/fax', 'Fax');
		const before = await unreadInB(page);
		await expectUnread(page, before);
		await receivedRow(page, subject).click();
		const detail = page.locator('.np-fax-detail');
		await expect(detail.getByRole('heading', { level: 2 })).toHaveText('Caller test A');
		// Opening reads it: the count goes down
		await expectUnread(page, before - 1);
		if (limits.data.pdf) {
			const picture = detail.getByRole('img', { name: 'Page 1 of 1' });
			await expect(picture).toBeVisible();
			// A single page takes the column, not the strip's place
			expect((await picture.boundingBox())!.width).toBeGreaterThan(400);
		} else {
			await expect(detail.getByText('This server cannot show the pages.', { exact: false })).toBeVisible();
		}
		await expect(detail.getByRole('link', { name: 'PDF' })).toHaveAttribute(
			'href',
			`/api/faxes/${id}/document?download=1`
		);
		await expectNoAxeViolations(page);

		// Mark unread: the count is back
		await detail.getByRole('button', { name: /^More for the fax/ }).click();
		await page.getByRole('menuitem', { name: 'Mark unread' }).click();
		await expectUnread(page, before);

		// Forward by mail
		await receivedRow(page, subject).click();
		await detail.getByRole('button', { name: /^More for the fax/ }).click();
		await page.getByRole('menuitem', { name: 'Forward by mail…' }).click();
		const forward = dialog(page, 'Forward by mail');
		await forward.getByLabel('To').fill('accounting@fernhill.example');
		const forwarded = page.waitForResponse(
			(r) => r.request().method() === 'POST' && r.url().endsWith(`/api/faxes/${id}/forward`)
		);
		await forward.getByRole('button', { name: 'Forward' }).click();
		expect((await forwarded).status()).toBe(200);
		await expect(forward).toBeHidden();

		// Answer by fax: the sender opens with the number
		await detail.getByRole('button', { name: 'Answer by fax' }).click();
		const sender = dialog(page, 'New fax');
		await expect(sender).toBeVisible();
		await expect(sender.locator('.picked strong')).toHaveText('Caller test A');
		await sender.getByRole('button', { name: 'Close' }).click();

		// Delete
		await detail.getByRole('button', { name: /^More for the fax/ }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await confirm(page, /^Delete the fax with/, 'Delete');
		await expect(row(page, subject)).toHaveCount(1);
	});

	test('offers forwarding as the server allows it, and says why not while signed in as someone else', async ({
		page,
		baseURL
	}) => {
		// Two browsers, a sign-in as someone else and back: more than the usual half minute on a busy runner
		test.setTimeout(60_000);
		const subject = `Caller forward ${Date.now()}`;
		await sendByAPI(page.request, own.a, '882', subject);
		await receivedWith(page.request, subject);
		// The forwarding setting (P109) as the limits answer will carry it
		let forward: Record<string, unknown> = { forward: 'domains', forward_domains: ['fernhill-it.de'] };
		await page.route('**/api/fax/limits', async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { data: Record<string, unknown> };
			await route.fulfill({ response: res, json: { ...body, data: { ...body.data, ...forward } } });
		});
		const more = async () => {
			await receivedRow(page, subject).click();
			await page
				.locator('.np-fax-detail')
				.getByRole('button', { name: /^More for the fax/ })
				.click();
		};

		await open(page, '/phone/fax', 'Fax');
		await more();
		await page.getByRole('menuitem', { name: 'Forward by mail…' }).click();
		const sheet = dialog(page, 'Forward by mail');
		await expect(sheet.getByLabel('To')).toHaveAccessibleDescription('Only addresses at fernhill-it.de.');
		await sheet.getByRole('button', { name: 'Close' }).click();

		// Off: no Forward item
		forward = { forward: 'off' };
		await open(page, '/phone/fax', 'Fax');
		await more();
		await expect(page.getByRole('menuitem', { name: 'Mark unread' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Forward by mail…' })).toHaveCount(0);
		await page.keyboard.press('Escape');

		// Signed in as someone else the server refuses forwarding: the item stays, disabled, and says why.
		// The owner signs in as Ben in a session of its own, so the other tests keep theirs.
		await page.unroute('**/api/fax/limits');
		const owner = await signInApi(baseURL!, 'e2e_owner', e2ePassword());
		const users = (await (await owner.ctx.get('/api/users?q=e2e_user')).json()) as {
			data: { items: { id: string; username: string }[] };
		};
		const ben = users.data.items.find((u) => u.username === 'e2e_user')!;
		const ctx = await page
			.context()
			.browser()!
			.newContext({ viewport: { width: 1440, height: 900 } });
		try {
			await ctx.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
			await ctx.addCookies((await owner.ctx.storageState()).cookies);
			const as = await ctx.newPage();
			await as.goto(`${UI}/admin/people/users/${ben.id}`);
			await as.getByRole('button', { name: 'More' }).click();
			await as.getByRole('menuitem', { name: 'Sign in as…' }).click();
			const start = as.getByRole('dialog', { name: /Sign in as/ });
			await start.getByLabel('Your password').fill(e2ePassword());
			await start.getByLabel(/^Reason/).fill('Check the fax tab');
			await start.getByRole('button', { name: 'Start' }).click();
			await expect(as).toHaveURL(/\/phone$/);
			await as.goto(`${UI}/phone/fax`);
			await row(as, 'Nordlicht Logistik').click();
			await as
				.locator('.np-fax-detail')
				.getByRole('button', { name: /^More for the fax/ })
				.click();
			await as.getByRole('menuitem', { name: 'Forward by mail…' }).click();
			const sheet = as.getByRole('dialog', { name: 'Forward by mail' });
			await expect(sheet).toContainText('Not possible while you view the console as another account.');
			await expect(sheet.getByLabel('To')).toHaveCount(0);
			await expect(sheet.getByRole('button', { name: 'Forward' })).toHaveCount(0);
			await expectNoAxeViolations(as);
			await sheet.getByRole('button', { name: 'Close' }).click();
			await as.getByRole('button', { name: 'Stop' }).click();
			await expect(as).toHaveURL(/\/admin$/);
		} finally {
			await ctx.close();
			await owner.ctx.dispose();
		}
	});

	test.describe('on a busy server', () => {
		// One pattern: an array here would be read as a value and its options
		test.use({
			allowProblems: /\/ws\/sip|WebSocket connection|http 429: GET .*\/api\/faxes\/\d+\/pages\/|status of 429/
		});

		test('a long fax paged through fast ends with every page in view drawn (#1540)', async ({ page }) => {
			test.setTimeout(120_000);
			const subject = `Caller long ${Date.now()}`;
			const form = new FormData();
			form.append('box_id', own.a);
			form.append('number', '882');
			form.append('subject', subject);
			for (let i = 1; i <= 20; i++) form.append('file', new Blob([PNG], { type: 'image/png' }), `p${i}.png`);
			const sent = await page.request.post('/api/faxes', {
				headers: { 'X-CSRF-Token': await csrfOf(page.request) },
				multipart: form
			});
			expect(sent.status(), await sent.text()).toBe(201);
			await receivedWith(page.request, subject);
			const limits = (await (await page.request.get('/api/fax/limits')).json()) as { data: { pdf: boolean } };
			test.skip(!limits.data.pdf, 'this server draws no pages');

			// A busy spell: for three seconds from the first picture asked, the person's turn is taken (429, Retry-After)
			let busyUntil = 0;
			await page.route('**/api/faxes/*/pages/*', async (route) => {
				busyUntil ||= Date.now() + 3000;
				if (Date.now() >= busyUntil) return route.continue();
				await route.fulfill({
					status: 429,
					headers: { 'Retry-After': '1' },
					json: {
						success: false,
						error: 'Your earlier pages are still being drawn.',
						code: 'fax_pages_yours'
					}
				});
			});

			await open(page, '/phone/fax', 'Fax');
			await receivedRow(page, subject).click();
			const reader = page.getByRole('region', { name: 'Page 1 of 20' });
			await expect(reader).toBeVisible();
			await reader.focus();
			// Faster than the server draws: each page in view asks, then leaves the line
			for (let i = 0; i < 19; i++) await page.keyboard.press('PageDown');
			const last = page.getByRole('region', { name: 'Page 20 of 20' });
			await expect(last.getByRole('img', { name: 'Page 20 of 20' })).toBeVisible({ timeout: 60_000 });
			// Every page of the strip that is in view ends drawn, none failed
			await expect
				.poll(
					() =>
						page.evaluate(() => {
							const strip = document.querySelector('.np-fax-reader .strip');
							if (!strip) return 'no strip';
							const box = strip.getBoundingClientRect();
							const shown = [...strip.querySelectorAll<HTMLElement>('.np-page')].filter((p) => {
								const r = p.getBoundingClientRect();
								return r.bottom > box.top && r.top < box.bottom && r.right > box.left && r.left < box.right;
							});
							if (!shown.length) return 'nothing in view';
							const blank = shown.filter((p) => !p.querySelector('img')).length;
							const failed = document.querySelectorAll('.np-page.failed').length;
							return `${blank} blank, ${failed} failed`;
						}),
					{ timeout: 60_000 }
				)
				.toBe('0 blank, 0 failed');
		});
	});

	test('picks several faxes and deletes them at once', async ({ page }) => {
		const stamp = Date.now();
		for (const n of [1, 2]) await sendByAPI(page.request, own.a, '882', `Caller pick ${stamp} ${n}`);
		await open(page, '/phone/fax', 'Fax');
		await expect(receivedRow(page, `Caller pick ${stamp} 2`)).toBeVisible();
		await page.getByRole('button', { name: 'Select', exact: true }).click();
		// The received copies (the sent ones are in the list too); picking, a row's name is its sender and line
		const picks = [1, 2].map((n) =>
			page.getByRole('button', { name: new RegExp(`^Caller test A Caller pick ${stamp} ${n}`) })
		);
		for (const r of picks) await r.click();
		await expect(picks[0]!).toHaveAttribute('aria-pressed', 'true');
		await expect(page.getByText('2 selected')).toBeVisible();
		await expectNoAxeViolations(page);
		const deleted = page.waitForResponse(
			(r) => r.request().method() === 'POST' && r.url().endsWith('/api/faxes/delete')
		);
		await page.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete 2 faxes?', 'Delete');
		expect((await deleted).status()).toBe(200);
		await expect(page.getByText('2 faxes deleted.')).toBeVisible();
		for (const n of [1, 2]) await expect(receivedRow(page, `Caller pick ${stamp} ${n}`)).toHaveCount(0);
	});

	test('a link names the box to show and the fax to open', async ({ page }) => {
		const subject = `Caller link ${Date.now()}`;
		await sendByAPI(page.request, own.a, '882', subject);
		const id = await receivedWith(page.request, subject);
		await open(page, `/phone/fax?box=${own.b}&fax=${id}`, 'Fax');
		await expect(
			page.getByRole('group', { name: 'Fax boxes' }).getByRole('button', { name: 'Caller test B' })
		).toHaveAttribute('aria-pressed', 'true');
		await expect(page.locator('.np-fax-detail').getByRole('heading', { level: 2 })).toHaveText(
			'Caller test A'
		);
	});

	test('shows a fax that arrives while the tab is open, without a reload', async ({ page }) => {
		await open(page, '/phone/fax', 'Fax');
		const before = await unreadInB(page);
		await expectUnread(page, before);
		const subject = `Caller live ${Date.now()}`;
		await sendByAPI(page.request, own.a, '882', subject);
		// The line in the page goes after a few seconds: it is checked first
		await expect(page.getByText(/^Fax from Caller test A, 1 page$/)).toBeVisible({ timeout: 15_000 });
		await expect(row(page, subject)).toHaveCount(2);
		await expectUnread(page, before + 1);
	});

	test('says that a fax to another box arrived at once, without a call', async ({ page }) => {
		// The line is short-lived and the fax's arrival in B follows at once: every line is kept
		await page.addInitScript(() => {
			const seen: string[] = [];
			(window as unknown as { faxLines: string[] }).faxLines = seen;
			new MutationObserver(() => {
				const text = document.querySelector('.np-notice')?.textContent ?? '';
				if (text && seen.at(-1) !== text) seen.push(text);
			}).observe(document, { subtree: true, childList: true, characterData: true });
		});
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		const sender = dialog(page, 'New fax');
		await sender.getByLabel('From').selectOption({ label: 'Caller test A' });
		await sender.getByLabel('To').fill('882');
		await sender
			.locator('input[type=file]')
			.setInputFiles([{ name: 'one.png', mimeType: 'image/png', buffer: PNG }]);
		await sender.getByRole('button', { name: 'Send 1 page' }).click();
		await expect(sender).toBeHidden();
		await expect
			.poll(() => page.evaluate(() => (window as unknown as { faxLines: string[] }).faxLines))
			.toContain('The fax arrived in the fax box 882.');
	});

	test('a long fax asks for the pictures of the pages in view, not all of its pages at once', async ({
		page
	}) => {
		const limits = (await (await page.request.get('/api/fax/limits')).json()) as { data: { pdf: boolean } };
		test.skip(!limits.data.pdf, 'this server draws no pages');
		const subject = `Caller long ${Date.now()}`;
		const form = new FormData();
		form.append('box_id', own.a);
		form.append('number', '882');
		form.append('subject', subject);
		for (let n = 1; n <= 20; n++) form.append('file', new Blob([PNG], { type: 'image/png' }), `p${n}.png`);
		const res = await page.request.post('/api/faxes', {
			headers: { 'X-CSRF-Token': await csrfOf(page.request) },
			multipart: form
		});
		expect(res.status(), await res.text()).toBe(201);
		const id = await receivedWith(page.request, subject);
		const asked = new Set<number>();
		page.on('request', (r) => {
			const m = new RegExp(`/api/faxes/${id}/pages/(\\d+)`).exec(r.url());
			if (m) asked.add(Number(m[1]));
		});
		await open(page, '/phone/fax', 'Fax');
		await receivedRow(page, subject).click();
		const strip = page.getByRole('list', { name: 'Pages' });
		await expect(strip.getByRole('button', { name: 'Page 20' })).toBeAttached();
		await expect.poll(() => asked.has(1)).toBe(true);
		await page.waitForTimeout(1000);
		expect(asked.size).toBeLessThan(20);
		expect(asked.has(20)).toBe(false);
		// Scrolled into view, the last page is asked for
		await strip.getByRole('button', { name: 'Page 20' }).scrollIntoViewIfNeeded();
		await expect.poll(() => asked.has(20)).toBe(true);
	});
});

test.describe('the sender', () => {
	test.use({ role: 'user', viewport: { width: 1440, height: 900 } });
	const made: string[] = [];
	test.afterAll(async ({ browser }) => {
		const ctx = await browser.newContext({ storageState: 'e2e/.auth/user.json' });
		await removeByAPI(ctx.request, made);
		await ctx.close();
	});

	test('takes several files and a contact, shows the pages, refuses before dialling and sends', async ({
		page
	}) => {
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		const sender = dialog(page, 'New fax');
		// Before any pages the dialog is the fields' width, with no empty preview, and the file picker is
		// one control, not the button and its input (#1565)
		await expect(sender.getByRole('region', { name: 'Pages as the recipient gets them' })).toHaveCount(0);
		expect((await sender.boundingBox())!.width).toBeLessThan(480);
		await expect(sender.getByRole('button', { name: 'Add a PDF or pictures' })).toHaveCount(1);
		// From only when the person may send from more than one box; their own box comes first
		const sendable = (
			(await (await page.request.get('/api/fax/boxes?sendable=true&limit=100')).json()) as {
				data: { items: unknown[] };
			}
		).data.items.length;
		if (sendable > 1) await expect(sender.getByLabel('From')).toHaveValue(/.+/);
		else await expect(sender.getByLabel('From')).toHaveCount(0);
		await sender.getByLabel('To').fill('Fern');
		await sender.getByRole('button', { name: /Fernhill Supplies.*Fax/ }).click();
		await sender.locator('input[type=file]').setInputFiles([
			{ name: 'first.png', mimeType: 'image/png', buffer: PNG },
			{ name: 'second.png', mimeType: 'image/png', buffer: PNG }
		]);
		await expect(sender.getByRole('img', { name: /^Page \d of 2$/ })).toHaveCount(2);
		await expect(sender.getByRole('button', { name: 'Send 2 pages' })).toBeEnabled();
		// With pages the preview takes its column
		await expect(sender.getByRole('region', { name: 'Pages as the recipient gets them' })).toBeVisible();
		await expect.poll(async () => (await sender.boundingBox())!.width).toBeGreaterThan(800);
		// It widens in the window's middle, with Send in view, not from where the narrow dialog began
		await expect
			.poll(async () => {
				const box = (await sender.boundingBox())!;
				return Math.round(box.x + box.width / 2);
			})
			.toBe(720);
		await expect(sender.getByRole('button', { name: 'Send 2 pages' })).toBeInViewport({ ratio: 1 });
		await sender.getByRole('button', { name: 'Move second.png up' }).click();
		await expect(sender.getByRole('listitem').filter({ hasText: '.png' }).first()).toContainText(
			'second.png'
		);
		await sender.getByRole('button', { name: 'Remove first.png' }).click();
		await expect(sender.getByRole('button', { name: 'Send 1 page' })).toBeEnabled();
		// The cover and then the note each ask for a preview (the note after a
		// pause in typing), and Send is disabled while one runs. When it comes
		// back, its text turns white at once and its dark background fades in,
		// so axe running meanwhile read white text on a half-faded background (#1594):
		// wait for the note's own preview first.
		const preview = () => page.waitForResponse((r) => r.ok() && r.url().endsWith('/api/faxes/preview'));
		const coverPreview = preview();
		await sender.getByRole('switch', { name: 'Cover page' }).click();
		await coverPreview;
		const notePreview = preview();
		await sender.getByLabel('Note on the cover page').fill('Signed order attached.');
		await notePreview;
		await expect(sender.getByRole('button', { name: 'Send 2 pages' })).toBeEnabled();
		await expectNoAxeViolations(page);

		// Refusals before anything is dialled, with what to do
		await sender.getByRole('button', { name: 'Choose another recipient' }).click();
		await sender.getByLabel('To').fill('112');
		await expect(sender.getByRole('alert')).toHaveText(
			/Faxes never go to emergency numbers\. Call the number instead\./
		);
		await expect(sender.getByRole('button', { name: /^Send/ }).last()).toBeDisabled();
		await sender.getByLabel('To').fill('030 23125950');
		await expect(sender.getByRole('alert')).toHaveCount(0);
		await sender
			.locator('input[type=file]')
			.setInputFiles([{ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('no fax') }]);
		await expect(sender.getByRole('alert')).toHaveText(/not a PDF or a picture/);
		await sender.getByRole('button', { name: 'Remove notes.txt' }).click();
		await expect(sender.getByRole('alert')).toHaveCount(0);

		const sentReq = page.waitForResponse(
			(r) => r.request().method() === 'POST' && r.url().endsWith('/api/faxes')
		);
		await sender.getByRole('button', { name: 'Send 2 pages' }).click();
		expect((await sentReq).status()).toBe(201);
		await expect(sender).toBeHidden();
		const sent = row(page, '030 23125 950').first();
		await expect(sent).toContainText('Waiting to be sent');
		const res = await page.request.get('/api/faxes?mine=true&direction=out&status=queued&limit=50');
		const items = ((await res.json()) as { data: { items: { id: string; remote_number: string }[] } }).data
			.items;
		made.push(...items.filter((f) => f.remote_number === '03023125950').map((f) => f.id));

		// Cancel on its way, then send it again
		await sent.getByRole('button').first().click();
		const detail = page.locator('.np-fax-detail');
		await detail.getByRole('button', { name: 'Cancel' }).click();
		await confirm(page, 'Stop this fax?', 'Stop fax');
		await expect(sent).toContainText('Cancelled');
		await detail.getByRole('button', { name: 'Send again' }).click();
		await expect(sent).toContainText('Waiting to be sent');
	});

	test('opens a page of the preview large enough to read, moves with the arrow keys, and goes back with Escape (#1214)', async ({
		page
	}) => {
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		const sender = dialog(page, 'New fax');
		await sender.getByLabel('To').fill('030 23125951');
		await sender
			.locator('input[type=file]')
			.setInputFiles(
				['one', 'two', 'three'].map((n) => ({ name: `${n}.png`, mimeType: 'image/png', buffer: PNG }))
			);
		await expect(sender.getByRole('img', { name: /^Page \d of 3$/ })).toHaveCount(3);
		// The large pages are asked once, at the width the viewer shows
		const large = page.waitForResponse(
			async (r) =>
				r.url().endsWith('/api/faxes/preview') &&
				r.ok() &&
				((await r.json()) as { data: { width: number } }).data.width > 640
		);
		await sender.getByRole('img', { name: 'Page 2 of 3' }).click();
		await large;
		const reader = sender.getByRole('region', { name: 'Page 2 of 3' });
		await expect(reader).toBeFocused();
		await expect(reader.getByRole('img', { name: 'Page 2 of 3' })).toBeVisible();
		await page.keyboard.press('ArrowRight');
		await expect(sender.getByRole('region', { name: 'Page 3 of 3' })).toBeVisible();
		await expectNoAxeViolations(page);
		// Escape: back to the sender, nothing lost
		await page.keyboard.press('Escape');
		await expect(sender).toBeVisible();
		await expect(sender.getByText('three.png')).toBeVisible();
		await expect(sender.getByLabel('To')).toHaveValue('030 23125951');
		const sentReq = page.waitForResponse(
			(r) => r.request().method() === 'POST' && r.url().endsWith('/api/faxes')
		);
		await sender.getByRole('button', { name: 'Send 3 pages' }).click();
		expect((await sentReq).status()).toBe(201);
		const res = await page.request.get('/api/faxes?mine=true&direction=out&status=queued&limit=50');
		const items = ((await res.json()) as { data: { items: { id: string; remote_number: string }[] } }).data
			.items;
		made.push(...items.filter((f) => f.remote_number === '03023125951').map((f) => f.id));
	});

	test('opens from a contact with a fax number', async ({ page }) => {
		await open(page, '/phone/contacts', 'People');
		await page.getByRole('button', { name: 'More actions', exact: true }).click();
		await page.getByRole('menuitemradio', { name: 'Company' }).click();
		await page.locator('.np-row', { hasText: 'Fernhill Supplies' }).first().click();
		await page.getByRole('article').getByRole('button', { name: 'Fax', exact: true }).click();
		await expect(page).toHaveURL(/\/phone\/fax$/);
		const sender = dialog(page, 'New fax');
		await expect(sender.getByText('Fernhill Supplies')).toBeVisible();
		await expect(sender.getByText('+49 30 23125 209')).toBeVisible();
	});
});

test.describe('the fax tab of a person', () => {
	test.use({ role: 'user', viewport: { width: 1440, height: 900 } });

	test('sees the faxes of the boxes they read and cannot change boxes', async ({ page }) => {
		const res = await page.request.get('/api/fax/boxes?mine=true&limit=100');
		const mine = ((await res.json()) as { data: { items: { name: string; kind: string }[] } }).data.items;
		await open(page, '/phone/fax', 'Fax');
		await expect(row(page, 'Nordlicht Logistik').first()).toBeVisible();
		// The box filter names exactly the boxes the person reads; their own is Personal
		const names = mine.map((b) => (b.kind === 'user' ? 'Personal' : b.name));
		if (names.length > 1) {
			await expect(page.getByRole('group', { name: 'Fax boxes' }).getByRole('button')).toHaveText([
				'All',
				...names
			]);
		} else {
			await expect(page.getByRole('group', { name: 'Fax boxes' })).toHaveCount(0);
		}
		// The boxes are an admin's: a person cannot add one
		const add = await page.request.post('/api/fax/boxes', {
			headers: { 'X-CSRF-Token': await csrfOf(page.request) },
			data: { name: 'Not mine', kind: 'shared', number: '889', member_ids: [] }
		});
		expect(add.status()).toBe(403);
		await expectNoAxeViolations(page);
	});
});

test.describe('the stages a fax keeps', () => {
	test.use({ role: 'user', viewport: { width: 1440, height: 900 } });

	// Seeded faxes no other test changes (the console's fax test sends Hotel am See again)
	test('names each reason in a sentence, and offers Send again only where a new try can work', async ({
		page
	}) => {
		await open(page, '/phone/fax', 'Fax');
		const detail = page.locator('.np-fax-detail');
		await expect(row(page, 'Stadtwerke')).toContainText('Waiting to be sent');
		await expect(row(page, 'Caller from Berlin')).toContainText(/No answer, trying again at .+ \(2 of 3\)/);
		// A number that is no fax machine: a new try changes nothing
		await row(page, 'Reception').getByRole('button').click();
		await expect(detail.getByRole('status')).toHaveText(
			'Not sent. The number did not answer as a fax machine.'
		);
		await expect(detail.getByRole('button', { name: 'Send again' })).toHaveCount(0);
		// Stopped by hand: it can go again
		await row(page, 'Druckerei Weber').getByRole('button').click();
		await expect(detail.getByRole('status')).toHaveText('Cancelled');
		await expect(detail.getByRole('button', { name: 'Send again' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('the stages a fax keeps in a shared box', () => {
	test.use({ role: 'owner', viewport: { width: 1440, height: 900 } });

	test('names the page the line dropped at, and offers Send again', async ({ page }) => {
		await open(page, '/phone/fax', 'Fax');
		const detail = page.locator('.np-fax-detail');
		await row(page, 'Archive service').getByRole('button').click();
		await expect(detail.getByRole('status')).toHaveText('Not sent. The line dropped at page 2.');
		await expect(detail.getByRole('button', { name: 'Send again' })).toBeVisible();
	});
});

/**
 * The console's settings of mail to fax stand here and not in fax.spec.ts: the
 * server has one such mailbox, and the test below switches it on. In two files
 * they ran beside each other, and this one found its values saved already.
 */
test.describe('mail to fax as the owner', () => {
	// The first save may ask for the password again (step-up)
	test.use({ role: 'owner', allowProblems: /http 403: PATCH .*\/api\/fax\/mail-to-fax$|status of 403/ });

	test('mail to fax saves its own settings and never shows the password', async ({ page }) => {
		await open(page, '/settings?tab=fax', 'Settings');
		await openMore(page, 'Mail to fax');
		await expect(page.locator('#fax-mail-group').getByRole('heading', { name: 'Mailbox' })).toBeVisible();
		await page.getByLabel('Address of the fax mailbox').fill('fax@fernhill.example.com');
		await page.getByLabel('IMAP server').fill('imap.fernhill.example.com');
		// The mail server on the same page has a user name and a password too
		const mailToFax = page.locator('#fax-mail-group');
		await mailToFax.getByLabel('User name', { exact: true }).fill('fax@fernhill.example.com');
		await mailToFax.getByLabel('Password', { exact: true }).fill('e2e-imap-password');
		await page.getByLabel('Trusted mail server').fill('mx.fernhill.example.com');
		const sent = nextRequest(page, 'PATCH', /^\/api\/fax\/mail-to-fax$/);
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/fax/mail-to-fax') && r.ok()
		);
		await page.getByRole('button', { name: /^Save/ }).click();
		await stepUpIfAsked(page, saved);
		const answer = await saved;
		expect(bodyOf(await sent)).toEqual({
			address: 'fax@fernhill.example.com',
			host: 'imap.fernhill.example.com',
			username: 'fax@fernhill.example.com',
			password: 'e2e-imap-password',
			authserv_id: 'mx.fernhill.example.com'
		});
		expect(await answer.text()).not.toContain('e2e-imap-password');
		await page.reload();
		await openMore(page, 'Mail to fax');
		await expect(page.getByLabel('IMAP server')).toHaveValue('imap.fernhill.example.com');
		await expect(mailToFax.getByLabel('Password', { exact: true })).toHaveValue('');
		await expect(page.getByText('A password is stored. Type a new one to replace it.')).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('the fax part of Settings', () => {
	test.describe.configure({ mode: 'serial' });
	test.use({
		role: 'user',
		viewport: { width: 1440, height: 900 },
		permissions: ['clipboard-read', 'clipboard-write']
	});

	/** Mail to fax on or off, as the owner after confirming the password; the mailbox is the test's above */
	async function mailToFax(baseURL: string, on: boolean) {
		const owner = await signInApi(baseURL, 'e2e_owner', e2ePassword());
		const headers = { 'X-CSRF-Token': await csrfOf(owner.ctx) };
		await owner.ctx.post('/api/auth/step-up', { headers, data: { password: e2ePassword() } });
		const res = await owner.ctx.patch('/api/fax/mail-to-fax', {
			headers: { 'X-CSRF-Token': await csrfOf(owner.ctx) },
			data: on
				? {
						enabled: true,
						address: 'fax@fernhill.example.com',
						host: 'imap.fernhill.example.com',
						username: 'fax@fernhill.example.com',
						password: 'e2e-imap-password'
					}
				: { enabled: false }
		});
		expect(res.status(), await res.text()).toBe(200);
		await owner.ctx.dispose();
	}

	test('shows the own fax number, and no address while mail to fax is off', async ({ page }) => {
		// The address of before leads to the topic
		await open(page, '/phone/settings#fax', 'Fax');
		const part = page.locator('.topic');
		await expect(part.getByText('Your fax number')).toBeVisible();
		await expect(part.getByText('+49 30 23125 004')).toBeVisible();
		await expect(part.getByText('Send faxes by mail')).toHaveCount(0);
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		await expect(
			dialog(page, 'New fax').getByRole('link', { name: 'You can also send by mail' })
		).toHaveCount(0);
	});

	test('with mail to fax on: the address, Copy, and a new address that ends the old one', async ({
		page,
		baseURL
	}) => {
		await mailToFax(baseURL!, true);
		try {
			await open(page, '/phone/fax', 'Fax');
			await page.getByRole('button', { name: 'Send fax' }).click();
			await dialog(page, 'New fax').getByRole('link', { name: 'You can also send by mail' }).click();
			await expect(page).toHaveURL(/\/phone\/settings\/fax$/);
			const part = page.locator('.topic');
			const address = part.locator('.address');
			await expect(address).toHaveText(/^fax\+<number>\+\w+@fernhill\.example\.com$/);
			const before = await address.textContent();
			await part.getByRole('button', { name: 'Copy' }).click();
			await expect(page.getByText('Copied to clipboard')).toBeVisible();
			expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(before);
			await expectNoAxeViolations(page);
			await part.getByRole('button', { name: 'Make a new address' }).click();
			await expect(page.getByText('The old address stops working at once.', { exact: false })).toBeVisible();
			await confirm(page, 'Make a new address?', 'Make a new address');
			await expect(page.getByText('Your new address works now. The old one no longer does.')).toBeVisible();
			await expect(address).not.toHaveText(before!);
		} finally {
			await mailToFax(baseURL!, false);
		}
	});
});

test.describe('the cover page', () => {
	test.use({ role: 'user', viewport: { width: 1440, height: 900 } });

	test('has a subject with the note, only while it is on', async ({ page }) => {
		await open(page, '/phone/fax', 'Fax');
		await page.getByRole('button', { name: 'Send fax' }).click();
		const sender = dialog(page, 'New fax');
		await expect(sender.getByLabel('Subject')).toHaveCount(0);
		await sender.getByRole('switch', { name: 'Cover page' }).click();
		await sender.getByLabel('Subject').fill('Delivery address');
		await expect(sender.getByLabel('Note for the recipient').or(sender.locator('textarea'))).toBeVisible();
		await sender.getByRole('switch', { name: 'Cover page' }).click();
		await expect(sender.getByLabel('Subject')).toHaveCount(0);
	});
});

test.describe('a cancel in the moment the queue starts the fax', () => {
	test.use({
		role: 'user',
		viewport: { width: 1440, height: 900 },
		allowProblems: /\/ws\/sip|WebSocket connection|http 409: POST .*\/cancel|status of 409/
	});

	test('says the fax has just started and keeps Cancel (#1518)', async ({ page }) => {
		await page.route('**/api/faxes/*/cancel', (route) =>
			route.fulfill({
				status: 409,
				json: {
					success: false,
					error: 'Only a fax that waits in the queue can be cancelled.',
					code: 'fax_not_cancellable'
				}
			})
		);
		await open(page, '/phone/fax', 'Fax');
		await row(page, 'Stadtwerke').getByRole('button').click();
		const detail = page.locator('.np-fax-detail');
		await detail.getByRole('button', { name: 'Cancel' }).click();
		await confirm(page, 'Stop this fax?', 'Stop fax');
		await expect(page.getByText('The fax has just started. Cancel it again to stop it.')).toBeVisible();
		await expect(detail.getByRole('button', { name: 'Cancel' })).toBeVisible();
	});
});

test.describe('a fax on its way, against the simulated phone system', () => {
	test.skip(
		!LIVE || !LIVE_PASSWORD,
		'E2E_LIVE_URL and E2E_LIVE_SECRETS_DIR name no server with a simulated Asterisk'
	);
	test.describe.configure({ mode: 'serial', timeout: 90_000 });
	test.use({
		role: 'anonymous',
		baseURL: LIVE,
		viewport: { width: 1440, height: 900 },
		// Each sign-in is a browser of its own; on a shared server the owner may have as many web callers as allowed,
		// which the fax tab does not need
		allowProblems:
			/\/ws\/sip|WebSocket connection|http 409: POST .*\/api\/webcaller\/credentials|status of 409/
	});

	// The seeded server's main trunk is off: a rule of its own takes the test's one number out on the line
	// that is on, and goes again afterwards
	let rule = '';
	// A fax on its way is a call: the specs that count and end those must not run meanwhile
	let giveBack = () => {};
	test.beforeAll(async () => {
		test.setTimeout(ALONE_WAIT + 30_000);
		giveBack = await holdAlone('calls of the simulated Asterisk');
		const owner = await signInApi(LIVE, ROLES.owner, LIVE_PASSWORD);
		const trunks = (await (await owner.ctx.get('/api/trunks?limit=100')).json()) as {
			data: { items: { id: string; enabled: boolean }[] };
		};
		const on = trunks.data.items.find((x) => x.enabled);
		expect(on, 'a trunk that is on').toBeTruthy();
		const res = await owner.ctx.post('/api/outbound-rules', {
			headers: { 'X-CSRF-Token': await csrfOf(owner.ctx) },
			data: {
				name: 'Fax test line',
				position: 0,
				prefix: '03023125950',
				min_length: 11,
				max_length: 11,
				trunk_ids: [on!.id]
			}
		});
		expect(res.status(), await res.text()).toBe(201);
		rule = ((await res.json()) as { data: { id: string } }).data.id;
		await owner.ctx.dispose();
	});
	test.afterAll(async () => {
		if (rule) {
			const owner = await signInApi(LIVE, ROLES.owner, LIVE_PASSWORD);
			await owner.ctx.delete(`/api/outbound-rules/${rule}`, {
				headers: { 'X-CSRF-Token': await csrfOf(owner.ctx) }
			});
			await owner.ctx.dispose();
		}
		giveBack();
	});

	/** Sends a fax of three pages from the owner's own box to an outside number; it plays 2 s, then 4 s a page */
	async function sendThree(api: APIRequestContext, name: string): Promise<void> {
		const form = new FormData();
		form.append('number', '03023125950');
		form.append('recipient_name', name);
		form.append('subject', name);
		for (const n of ['a', 'b', 'c']) form.append('file', new Blob([PNG], { type: 'image/png' }), `${n}.png`);
		const res = await api.post('/api/faxes', {
			headers: { 'X-CSRF-Token': await csrfOf(api) },
			multipart: form
		});
		expect(res.status(), await res.text()).toBe(201);
	}

	async function signedIn(page: Page) {
		const owner = await signInApi(LIVE, ROLES.owner, LIVE_PASSWORD);
		await page.context().addCookies((await owner.ctx.storageState()).cookies);
		// The file's first-run script covers it; about:blank, where a test ends, has no storage
		return owner;
	}

	test('shows each page as it goes, then the fax as sent, without a reload', async ({ page }) => {
		const owner = await signedIn(page);
		await page.goto(`${LIVE}/phone/fax`);
		const name = `Live ${Date.now()}`;
		await sendThree(owner.ctx, name);
		const r = row(page, name);
		await expect(r).toContainText(/Sending page 1 of 3, .+ left/, { timeout: 20_000 });
		await expect(r).toContainText(/Sending page 2 of 3/, { timeout: 15_000 });
		await expect(r).toContainText(/Sending page 3 of 3/, { timeout: 15_000 });
		// Sent whole: the line names what it is again
		await expect(r).not.toContainText('Sending', { timeout: 15_000 });
		await expect(r).not.toContainText(/Not sent|Waiting|Cancelled/);
		await owner.ctx.dispose();
	});

	test('stops a fax mid-page with Cancel, and deletes one on its way after stopping it', async ({ page }) => {
		const owner = await signedIn(page);
		await page.goto(`${LIVE}/phone/fax`);
		const detail = page.locator('.np-fax-detail');
		const stop = `Stop ${Date.now()}`;
		await sendThree(owner.ctx, stop);
		await expect(row(page, stop)).toContainText(/Sending page 1 of 3/, { timeout: 20_000 });
		await row(page, stop).getByRole('button').click();
		await detail.getByRole('button', { name: 'Cancel' }).click();
		await confirm(page, 'Stop this fax?', 'Stop fax');
		await expect(detail.getByRole('status')).toHaveText('Cancelled', { timeout: 15_000 });
		await expect(detail.getByRole('button', { name: 'Send again' })).toBeVisible();

		const gone = `Gone ${Date.now()}`;
		await sendThree(owner.ctx, gone);
		await expect(row(page, gone)).toContainText(/Sending page 1 of 3/, { timeout: 20_000 });
		await row(page, gone).getByRole('button').click();
		await detail.getByRole('button', { name: /^More for the fax/ }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await expect(page.getByRole('alertdialog').or(page.getByRole('dialog'))).toContainText(
			'The fax is stopped first.'
		);
		await confirm(page, /^Delete the fax with/, 'Delete');
		await expect(row(page, gone)).toHaveCount(0, { timeout: 15_000 });
		await owner.ctx.dispose();
	});
});

test.describe('on a phone', () => {
	test.use({ role: 'owner', viewport: { width: 390, height: 844 } });

	test('shows the list, then the fax with Back, and axe finds nothing', async ({ page }) => {
		await open(page, '/phone/fax', 'Fax');
		await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible();
		await page.locator('.np-fax-row').first().getByRole('button').click();
		await expect(page.getByRole('button', { name: 'Back to faxes' })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Back to faxes' }).click();
		await expect(page.locator('.np-fax-row').first()).toBeVisible();
	});
});
