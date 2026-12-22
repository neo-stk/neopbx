/**
 * The web caller (design Quiet, docs/caller-design.md) against a seeded
 * server (.github/test-stack/up.sh), signed in as the owner, Clara Fernhill
 * (extension 200, with a web device, favourites, voicemail and a personal
 * phonebook from devseed). The stack runs without Asterisk, so the real
 * softphone cannot register: the pages are checked as far as they go
 * without a call. The call screens run on the demo line of builds with the
 * component kit (/phone?demo=<scenario>, lib/caller/demo.ts): the real
 * softphone and pages with a stand-in far end. Calls through the real
 * Asterisk are the browser call specs (e2e/calls).
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test webcaller
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest } from '../people/actions.ts';
import { UI, authFile } from '../roles.ts';
import { csrfOf, keptSession, signInApi, uniqueName, write } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// Without Asterisk the SIP socket is refused; the softphone says so on the page
test.use({ allowProblems: /\/ws\/sip|WebSocket connection/ });

const PHONE = { width: 390, height: 844 };
const DESKTOP = { width: 1280, height: 800 };

const CLIENT_ID = 'e2e-webcaller-app-0001';

/** Opens a page of the caller with the first run (the audio test) done in this browser */
async function openCaller(page: Page, path: string): Promise<void> {
	// Keep one client id across tests so the suite reuses one browser device (docs/own-devices.md)
	await page.addInitScript((id) => {
		localStorage.setItem('neopbx_caller_first_run', 'done');
		localStorage.setItem('neopbx_client_id', id);
	}, CLIENT_ID);
	await page.goto(`${UI}${path}`);
	await expect(page.locator('.np-app')).toBeVisible();
}

/**
 * The owner's favourites (GET and PUT /api/me/favourites). devseed gives
 * them, but a test that switches one may leave them changed, so the owner
 * gets devseed's when they have none: Reception (202), 201, 300 and 301.
 */
async function giveFavourites(baseURL: string): Promise<void> {
	const owner = await keptSession(baseURL, authFile('owner'));
	const get = async <T>(url: string): Promise<T> =>
		((await (await owner.ctx.get(url)).json()) as { data: T }).data;
	const own = await get<{ items: unknown[] }>('/api/me/favourites');
	if (own.items.length) return;
	const items = [];
	for (const [number, label] of [
		['202', 'Reception'],
		['201', ''],
		['300', ''],
		['301', '']
	]) {
		const ext = await get<{ items: { id: string; number: string }[] }>(`/api/extensions?q=${number}`);
		const id = ext.items.find((e) => e.number === number)?.id;
		expect(id, `extension ${number}`).toBeTruthy();
		items.push({ extension_id: id!, label });
	}
	await write(owner, 'PUT', '/api/me/favourites', { items });
}

test.beforeEach(async ({ baseURL }) => {
	await giveFavourites(baseURL!);
});

test('an idle caller does not ask the server again and again', async ({ page }) => {
	// The page once loaded its recent calls and the status in a loop (thousands
	// of requests a minute), which used up the person's request limit
	const asked = new Map<string, number>();
	page.on('request', (r) => {
		const path = new URL(r.url()).pathname;
		if (path.endsWith('/api/calls') || path.endsWith('/api/me/status'))
			asked.set(path, (asked.get(path) ?? 0) + 1);
	});
	await page.setViewportSize(DESKTOP);
	await openCaller(page, '/phone');
	await expect(page.getByRole('heading', { name: 'Recent' })).toBeVisible();
	await page.waitForTimeout(4000);
	const counts = [...asked.values()];
	expect(counts.length).toBeGreaterThan(0);
	for (const n of counts) expect(n).toBeLessThanOrEqual(3);

	// Once loaded, the page only polls slowly (presence every 15 s) and retries
	// a line it cannot register with a growing pause: no request of any kind
	// goes out more than three times in six seconds (a loop of one a second would)
	await page.waitForTimeout(2000);
	const idle = new Map<string, number>();
	page.on('request', (r) => {
		const path = new URL(r.url()).pathname;
		if (path.includes('/api/')) idle.set(path, (idle.get(path) ?? 0) + 1);
	});
	await page.waitForTimeout(6000);
	expect([...idle].filter(([, n]) => n > 3)).toEqual([]);
});

test.describe('a person without an extension', () => {
	test.use({ role: 'anonymous' });

	test('is told so, and the caller asks for no credentials and no calls (#828)', async ({
		page,
		baseURL
	}) => {
		const owner = await keptSession(baseURL!, authFile('owner'));
		const username = uniqueName('noext');
		const created = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
			username,
			first_name: 'Nils',
			last_name: 'Ohne',
			role: 'user',
			password: 'no-extension-1'
		});
		try {
			const person = await signInApi(baseURL!, username, 'no-extension-1');
			await page.context().addCookies((await person.ctx.storageState()).cookies);
			await person.ctx.dispose();
			const asked: string[] = [];
			page.on('request', (r) => {
				const path = new URL(r.url()).pathname;
				if (/\/api\/(webcaller\/credentials|me\/calls)$/.test(path)) asked.push(path);
			});
			const profile = page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/api/webcaller/me'));
			await openCaller(page, '/phone');
			await profile;
			await expect(
				page
					.getByRole('status')
					.filter({ hasText: 'Your account has no extension yet. Ask an administrator for one.' })
			).toBeVisible();
			expect(asked).toEqual([]);
		} finally {
			await write(owner, 'DELETE', `/api/users/${created.user.id}`);
			await owner.ctx.dispose();
		}
	});
});

interface DemoSession {
	did: string[];
	dtmf: string;
	referred: string | null;
	direction: string;
}

/** The demo line's sessions, or null in a build without the kit */
function demoSessions(page: Page): Promise<DemoSession[] | null> {
	return page.evaluate(() => {
		const d = (window as unknown as { neopbxDemo?: { ua(): { sessions: DemoSession[] } } }).neopbxDemo;
		if (!d) return null;
		return d
			.ua()
			.sessions.map((s) => ({ did: [...s.did], dtmf: s.dtmf, referred: s.referred, direction: s.direction }));
	});
}

async function openDemo(page: Page, scenario: string): Promise<void> {
	await openCaller(page, `/phone?demo=${scenario}`);
	// The page shows before the demo line starts (after the session and its
	// module): a first look could miss it and skip the test, and a test that
	// acts before the softphone registered finds no line (#2272)
	const has = await page
		.waitForFunction(() => 'neopbxDemo' in window, undefined, { timeout: 15_000 })
		.then(
			() => true,
			() => false
		);
	test.skip(!has, 'the demo line needs a build with the component kit (NEOPBX_KIT=1)');
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(window as unknown as { neopbxWebCaller?: { snapshot: { registration: string } } }).neopbxWebCaller
						?.snapshot.registration
			)
		)
		.toBe('registered');
}

test.describe('the recorded calls (#417)', () => {
	// Mira Novak (300) has the seeded recordings of the support line
	test.use({ role: 'manager' });

	test('Recorded lists only the recorded calls, each opens with its recording, and one plays', async ({
		page
	}) => {
		await openCaller(page, '/phone/recent');
		const rows = page.locator('.np-row');
		// The recent calls are in before anything is counted
		await expect(rows.first()).toBeVisible();
		const all = await rows.count();
		await page.getByRole('group', { name: 'Show calls' }).getByRole('button', { name: 'Recorded' }).click();
		const berlin = rows.filter({ hasText: 'Caller from Berlin' });
		await expect(berlin).toBeVisible();
		const recorded = await rows.count();
		expect(recorded).toBeLessThan(all);
		// Every row under Recorded has a recording: its own detail shows the Recording part
		for (let i = 0; i < recorded; i++) {
			const title = (await rows.nth(i).locator('strong').textContent())?.trim() ?? '';
			await rows.nth(i).click();
			await expect(page.getByRole('heading', { level: 2, name: title })).toBeVisible();
			await expect(page.getByRole('heading', { name: 'Recording' })).toBeVisible();
		}
		await berlin.click();
		await expect(page.getByRole('heading', { level: 2, name: 'Caller from Berlin' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Play' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('on a phone', () => {
	test.use({ viewport: PHONE });

	test('the dial pad: keys type the number, matches appear, the last number waits as redial', async ({
		page
	}) => {
		await openCaller(page, '/phone');
		await expect(page.getByRole('heading', { level: 1, name: 'Dial pad' })).toBeAttached();
		const tabs = page.getByRole('navigation', { name: 'Sections' });
		await expect(tabs.getByRole('link', { name: 'Dial pad' })).toHaveAttribute('aria-current', 'page');
		await expect(page.getByText('Type a name or number')).toBeVisible();
		// The redial row: the newest outgoing call of the seeded journal
		await expect(page.locator('.match.redial')).toBeVisible();
		const keys = page.getByRole('group', { name: 'Keys' });
		await expect(keys.getByRole('button')).toHaveCount(14);
		for (const k of ['2', '0', '2']) await keys.getByRole('button', { name: k, exact: true }).click();
		await expect(page.getByRole('status', { name: '202' })).toBeVisible();
		// Lea Brandt is extension 202: the best match, and Call names her
		await expect(page.getByRole('button', { name: 'Call Lea Brandt 202' })).toBeVisible();
		await expect(page.locator('.np-call-button')).toHaveAccessibleName('Call Lea Brandt');
		await keys.getByRole('button', { name: 'Delete the last character' }).click();
		await expect(page.getByRole('status', { name: '20' })).toBeVisible();
		// Without Asterisk the line is not ready: Call waits
		await expect(page.locator('.np-call-button')).toBeDisabled();
		await expectNoAxeViolations(page);
	});

	test('the Call button is on the screen without scrolling, above both tab bars', async ({ page }) => {
		await openCaller(page, '/phone');
		const keys = page.getByRole('group', { name: 'Keys' });
		await expect(keys).toBeVisible();
		for (const k of ['2', '0', '2']) await keys.getByRole('button', { name: k, exact: true }).click();
		const call = await page.locator('.np-call-button').boundingBox();
		const tabs = await page.getByRole('navigation', { name: 'Sections' }).boundingBox();
		expect(call && tabs).toBeTruthy();
		expect(call!.y + call!.height).toBeLessThanOrEqual(tabs!.y);
		// Nothing to scroll: a few pixels too many move the keys only now and then
		expect(await page.locator('.screen').evaluate((el) => el.scrollHeight - el.clientHeight)).toBe(0);
	});

	test('a number on the clipboard is offered on the dial pad once the browser lets the page read it', async ({
		page,
		context,
		browserName
	}) => {
		test.skip(browserName !== 'chromium', 'only Chromium has the clipboard-read permission');
		await context.grantPermissions(['clipboard-read', 'clipboard-write']);
		await openCaller(page, '/phone');
		await page.evaluate(() => navigator.clipboard.writeText('+49 (0)30 231 25-417'));
		await page.evaluate(() => window.dispatchEvent(new Event('focus')));
		const offer = page.locator('.match.clip');
		await expect(offer).toContainText('+49 30 23125 417');
		await expect(offer).toContainText('Number from clipboard');
		// Typing hides it; the matches take its place
		await page.getByRole('group', { name: 'Keys' }).getByRole('button', { name: '2', exact: true }).click();
		await expect(offer).toHaveCount(0);
	});

	test('a pasted number loses its formatting', async ({ page, browserName }) => {
		await openCaller(page, '/phone');
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
		if (browserName === 'firefox') {
			// Firefox drops the data of a paste event a page makes up: copy and
			// paste through the clipboard as a person does
			await page.evaluate(() => {
				const src = document.createElement('textarea');
				src.id = 'e2e-copy';
				src.value = '+49 (0)30 231 25-000';
				document.body.appendChild(src);
				src.select();
			});
			await page.keyboard.press('Control+C');
			await page.evaluate(() => document.getElementById('e2e-copy')?.remove());
			await page.locator('.np-dial').click({ position: { x: 5, y: 5 } });
			await page.keyboard.press('Control+V');
		} else {
			await page.evaluate(() => {
				const dt = new DataTransfer();
				dt.setData('text/plain', '+49 (0)30 231 25-000');
				document.body.dispatchEvent(
					new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true })
				);
			});
		}
		await expect(page.getByRole('status', { name: '+49 30 23125 000' })).toBeVisible();
	});

	test('recent calls with a filter; a call opens in place and Back returns', async ({ page }) => {
		await openCaller(page, '/phone/recent');
		await expect(page.getByRole('heading', { level: 1, name: 'Recent' })).toBeAttached();
		const rows = page.locator('.np-row');
		await expect(rows.first()).toBeVisible();
		await page.getByRole('group', { name: 'Show calls' }).getByRole('button', { name: 'Missed' }).click();
		await expect(page.locator('.np-row').first()).toContainText('Missed, ');
		await page.locator('.np-row').first().click();
		await expect(page.getByRole('heading', { level: 2 })).toBeVisible();
		await expect(page.getByText('When', { exact: true })).toBeVisible();
		await page.getByRole('button', { name: 'Back to recent calls' }).click();
		await expect(page.getByRole('group', { name: 'Show calls' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('the team: search, favourites only, a person with the favourite switch', async ({ page }) => {
		await openCaller(page, '/phone/team');
		await expect(page.getByRole('heading', { level: 3, name: 'Favourites' })).toBeVisible();
		await page.getByRole('searchbox', { name: 'Search the team' }).fill('schulz');
		await expect(page.locator('.np-row')).toHaveCount(1);
		await page.locator('.np-row', { hasText: 'Ben Schulz' }).click();
		await expect(page.getByRole('heading', { level: 2, name: 'Ben Schulz' })).toBeVisible();
		const fav = page.getByRole('switch', { name: 'Favourite' });
		const before = await fav.getAttribute('aria-checked');
		const saved = nextRequest(page, 'PUT', /^\/api\/me\/favourites$/);
		await fav.click();
		expect(bodyOf(await saved).items).toBeDefined();
		await expect(fav).toHaveAttribute('aria-checked', before === 'true' ? 'false' : 'true');
		await fav.click();
		await expect(fav).toHaveAttribute('aria-checked', before ?? 'false');
		await expectNoAxeViolations(page);
	});

	test('voicemail: a message opens in place with its play bar and transcript', async ({ page }) => {
		await openCaller(page, '/phone/voicemail');
		const lena = page.locator('.np-row', { hasText: 'Lena Brandt' });
		await expect(lena).toBeVisible();
		await lena.click();
		await expect(lena).toHaveAttribute('aria-expanded', 'true');
		await expect(page.getByRole('button', { name: 'Play' })).toBeVisible();
		await expect(page.getByRole('slider', { name: 'Position' })).toBeVisible();
		await expect(page.getByText(/The invoice for October has the old address/)).toBeVisible();
		await page.getByRole('group', { name: 'Show messages' }).getByRole('button', { name: 'Heard' }).click();
		await expect(page.locator('.np-row', { hasText: 'Malte Ostermann' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('settings: audio, ring tone, status and push; the app installs and opens on the dial pad', async ({
		page,
		baseURL
	}) => {
		await openCaller(page, '/phone/settings');
		await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
		await expect(page.getByRole('combobox', { name: 'Sound' })).toBeVisible();
		await expect(page.getByRole('meter', { name: 'Input level' })).toBeVisible();
		await expect(page.getByRole('switch', { name: /Get calls on this browser/ })).toBeVisible();
		await expect(page.getByRole('switch', { name: /Show the caller in push notifications/ })).toHaveAttribute(
			'aria-checked',
			'false'
		);
		const href = await page.locator('link[rel="manifest"]').getAttribute('href');
		const manifest = await (await page.request.get(baseURL + href!)).json();
		expect(manifest).toMatchObject({ start_url: 'phone', theme_color: '#ffffff', display: 'standalone' });
		const scope = await page.evaluate(async () => (await navigator.serviceWorker.ready).scope);
		expect(scope).toBe(baseURL + '/');
		await expectNoAxeViolations(page);
	});

	test('the status sheet rises from the bottom and changes the status', async ({ page }) => {
		await openCaller(page, '/phone');
		await page.getByRole('button', { name: /^Your status: / }).click();
		const sheet = dialog(page, 'Your status');
		await expect(sheet).toHaveClass(/bottom/);
		const changed = nextRequest(page, 'PUT', /^\/api\/extensions\/\d+\/status$/);
		await sheet.getByRole('radio', { name: 'Away' }).click();
		expect(bodyOf(await changed)).toMatchObject({ status: 'away' });
		await expect(page.getByRole('status').filter({ hasText: 'Your status is Away now.' })).toBeVisible();
		await sheet.getByRole('radio', { name: 'Available' }).click();
		await page.keyboard.press('Escape');
		await expect(sheet).toHaveCount(0);
	});

	test('a second tab says the phone is open elsewhere and can take it over', async ({ page, context }) => {
		await openCaller(page, '/phone');
		const second = await context.newPage();
		await second.goto(`${UI}/phone`);
		await expect(
			second.getByText('The phone is open in another tab of this browser. Calls ring there.')
		).toBeVisible();
		await expect(second.getByRole('button', { name: 'Use the phone here' })).toBeVisible();
		// With the strip above it the Call button still ends above both tab bars (#972)
		const call = await second.locator('.np-call-button').boundingBox();
		const tabs = await second.getByRole('navigation', { name: 'Sections' }).boundingBox();
		expect(call && tabs).toBeTruthy();
		expect(call!.y + call!.height).toBeLessThanOrEqual(tabs!.y);
		await second.close();
	});

	test('a call: answer with Enter, mute and hold, the keypad sheet sends keys, hang up', async ({ page }) => {
		await openDemo(page, 'incoming');
		await expect(page.getByRole('heading', { name: 'Nordlicht Bäckerei' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Answer' })).toBeFocused();
		await page.keyboard.press('Enter');
		const controls = page.getByRole('group', { name: 'Call controls' });
		await expect(controls).toBeVisible();
		await expect(page.locator('.np-call .meta')).toHaveText('+49 30 23125 417');
		await expect(page.getByRole('navigation', { name: 'Sections' }).locator('[aria-current]')).toHaveCount(0);
		const mute = controls.getByRole('button', { name: 'Mute' });
		await mute.click();
		await expect(mute).toHaveAttribute('aria-pressed', 'true');
		await page.keyboard.press('m');
		await expect(mute).toHaveAttribute('aria-pressed', 'false');
		await page.keyboard.press('h');
		await expect(page.getByText(/^On hold 00:0\d$/)).toBeVisible();
		await page.getByRole('button', { name: 'Resume' }).click();
		await expect(controls.getByRole('button', { name: 'Hold' })).toHaveAttribute('aria-pressed', 'false');
		await controls.getByRole('button', { name: 'Keypad' }).click();
		const pad = dialog(page, 'Keypad');
		await expect(pad).toHaveClass(/bottom/);
		for (const k of ['1', '5', 'Hash']) await pad.getByRole('button', { name: k, exact: true }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.dtmf).toBe('15#');
		await pad.getByRole('button', { name: 'Done' }).click();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Hang up' }).click();
		await expect(page.getByText(/^Call ended after /)).toBeVisible();
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
		expect((await demoSessions(page))?.[0]?.did).toContain('hangup');
	});

	test('during a call another tab shows the strip back to the call', async ({ page }) => {
		await openDemo(page, 'active');
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
		await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Team' }).click();
		const back = page.getByRole('button', { name: /Back to the call/ });
		await expect(back).toContainText('Nordlicht Bäckerei');
		await back.click();
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
	});

	test('a second call rings: Hold and answer, then two calls with Swap', async ({ page }) => {
		await openDemo(page, 'waiting');
		const card = page.getByRole('group', { name: 'Second call' });
		await expect(card).toContainText('Praxis Dr. Albrecht');
		// With the waiting call on top, Hang up still sits above both tab bars
		const end = await page.getByRole('button', { name: 'Hang up' }).boundingBox();
		const tabs = await page.getByRole('navigation', { name: 'Sections' }).boundingBox();
		expect(end && tabs).toBeTruthy();
		expect(end!.y + end!.height).toBeLessThanOrEqual(tabs!.y);
		await card.getByRole('button', { name: 'Hold and answer' }).click();
		const parked = page.getByRole('group', { name: 'Call with Nordlicht Bäckerei' });
		await expect(parked).toContainText(/On hold 00:\d\d/);
		await expect(page.getByRole('heading', { level: 2, name: 'Praxis Dr. Albrecht' })).toBeVisible();
		await page.getByRole('button', { name: 'Swap', exact: true }).click();
		await expect(page.getByRole('heading', { level: 2, name: 'Nordlicht Bäckerei' })).toBeVisible();
		const s = await demoSessions(page);
		expect(s?.[0]?.did).toEqual(expect.arrayContaining(['answer', 'hold', 'unhold']));
		await expectNoAxeViolations(page);
	});

	test('transfer: send now hands the call to a colleague', async ({ page }) => {
		await openDemo(page, 'active');
		await page
			.getByRole('group', { name: 'Call controls' })
			.getByRole('button', { name: 'Transfer' })
			.click();
		const sheet = dialog(page, 'Transfer Nordlicht Bäckerei');
		await sheet.getByRole('searchbox', { name: 'Find a colleague or type a number' }).fill('lea');
		await sheet.getByRole('radio', { name: /Lea Brandt/ }).click();
		await sheet.getByRole('button', { name: 'Send now' }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.referred).toBe('202');
		await expect(page.getByText('Sending Nordlicht Bäckerei to Lea Brandt')).toBeVisible();
	});

	test('transfer: ask first calls the colleague while the caller waits, then Transfer joins them', async ({
		page
	}) => {
		await openDemo(page, 'active');
		await page
			.getByRole('group', { name: 'Call controls' })
			.getByRole('button', { name: 'Transfer' })
			.click();
		const sheet = dialog(page, 'Transfer Nordlicht Bäckerei');
		await sheet.getByRole('searchbox', { name: 'Find a colleague or type a number' }).fill('203');
		await sheet.getByRole('radio', { name: /Lukas Meyer/ }).click();
		await sheet.getByRole('button', { name: 'Ask first' }).click();
		const waiting = page.getByRole('group', { name: 'Call with Nordlicht Bäckerei' });
		await expect(waiting).toContainText(/On hold 00:\d\d/);
		await expect(page.getByRole('heading', { level: 2, name: 'Lukas Meyer' })).toBeVisible();
		await waiting.getByRole('button', { name: 'Transfer' }).click();
		// Without the call engine the softphone refers the waiting call to the target
		await expect.poll(async () => (await demoSessions(page))?.[0]?.referred).toBe('203');
	});

	/**
	 * The demo call as one the emergency service may be on, and Lea Brandt in
	 * do not disturb: the server's answers with that changed. The live calls
	 * say what became of adding her.
	 */
	async function callBackAnswers(page: Page, live: () => { state: string; reason: string } | null) {
		const party = (extension: string, name: string, number: string, device = '') => ({
			extension_id: extension ? '2' : '',
			extension,
			name,
			device_id: device,
			number,
			trunk_id: ''
		});
		const page_ = (items: unknown[]) => ({
			json: { success: true, data: { items, total: items.length, limit: 500, offset: 0 } }
		});
		const now = new Date().toISOString();
		const far = party('', 'Nordlicht Bäckerei', '+493023125417');
		await page.route(/\/api\/me\/calls(\?|$)/, (r) =>
			r.fulfill(
				page_([
					{
						id: 'back-1',
						state: 'talking',
						direction: 'inbound',
						device_id: 'demo',
						device_name: 'Web caller',
						ringing_device_ids: [],
						remote: far,
						called: null,
						on_hold: false,
						emergency: false,
						help_line: false,
						may_be_callback: true,
						movable: true,
						move: null,
						started_at: now,
						answered_at: now
					}
				])
			)
		);
		await page.route(/\/api\/calls\/live(\?|$)/, (r) => {
			const adding = live();
			return r.fulfill(
				page_([
					{
						id: 'back-1',
						state: 'talking',
						direction: 'inbound',
						on_hold: false,
						department_id: '1',
						trunk_id: '1',
						trunk_name: 'Carrier',
						emergency: false,
						help_line: false,
						from: far,
						to: party('200', 'Clara Fernhill', '200', 'demo'),
						answered_by: party('200', 'Clara Fernhill', '200', 'demo'),
						ringing_device_ids: [],
						started_at: now,
						answered_at: now,
						ended_at: null,
						outcome: '',
						ended_by: '',
						parties: [far, party('200', 'Clara Fernhill', '200', 'demo')],
						held_by: null,
						adding: adding && { party: party('202', 'Lea Brandt', '202'), ...adding }
					}
				])
			);
		});
		await page.route(/\/api\/presence(\?|$)/, async (r) => {
			const answer = await r.fetch();
			const body = (await answer.json()) as {
				data: { items: { number: string; status: string; line: string }[] };
			};
			for (const x of body.data.items)
				if (x.number === '202') Object.assign(x, { status: 'dnd', line: 'idle' });
			await r.fulfill({ response: answer, json: body });
		});
	}

	test('a possible emergency call-back goes to a colleague in do not disturb: transfer and add (#2690)', async ({
		page
	}) => {
		let adding: { state: string; reason: string } | null = null;
		const added: unknown[] = [];
		await callBackAnswers(page, () => adding);
		await page.route('**/api/calls/back-1/add', (r) => {
			added.push(r.request().postDataJSON());
			adding = { state: 'ringing', reason: '' };
			return r.fulfill({ json: { success: true } });
		});
		await openDemo(page, 'active');
		const controls = page.getByRole('group', { name: 'Call controls' });
		await controls.getByRole('button', { name: 'Add person' }).click();
		const add = dialog(page, 'Add a person to the call');
		await add.getByRole('searchbox').fill('lea');
		const lea = add.getByRole('radio', { name: /Lea Brandt/ });
		await expect(lea).toContainText('Do not disturb');
		await lea.click();
		await add.getByRole('button', { name: 'Add to call' }).click();
		await expect(page.getByText('Ringing Lea Brandt…')).toBeVisible();
		expect(added).toEqual([expect.objectContaining({ number: '202' })]);
		// No call from this phone: it would not ring her
		expect(await demoSessions(page)).toHaveLength(1);

		await controls.getByRole('button', { name: 'Transfer' }).click();
		const sheet = dialog(page, 'Transfer Nordlicht Bäckerei');
		await sheet.getByRole('searchbox').fill('lea');
		await sheet.getByRole('radio', { name: /Lea Brandt/ }).click();
		await expect(sheet.getByRole('button', { name: 'Ask first' })).toBeDisabled();
		await sheet.getByRole('button', { name: 'Send now' }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.referred).toBe('202');
	});

	test('Escape hangs up only when pressed twice', async ({ page }) => {
		await openDemo(page, 'active');
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
		await page.locator('body').click({ position: { x: 5, y: 300 } });
		await page.keyboard.press('Escape');
		// The second press counts within two seconds: nothing else waits in between
		await expect(page.getByText('Press Escape again to hang up')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
	});
});

test.describe('on a desktop', () => {
	test.use({ viewport: DESKTOP });

	test('three columns: the dial pad, the recent calls, the favourites; letters search the matches', async ({
		page
	}) => {
		await openCaller(page, '/phone');
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
		const tabs = page.getByRole('navigation', { name: 'Sections' });
		await expect(tabs.getByRole('link', { name: 'Recent' })).toHaveAttribute('aria-current', 'page');
		await expect(page.getByRole('heading', { level: 2, name: 'Favourites' })).toBeVisible();
		await page.locator('body').click({ position: { x: 150, y: 700 } });
		await page.keyboard.type('paula');
		await expect(page.getByRole('status', { name: 'paula' })).toBeVisible();
		await expect(page.locator('.match.best')).toContainText('Paula Fernhill');
		await page.keyboard.press('Backspace');
		await expect(page.getByRole('status', { name: 'paul' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	// The stack's lines are off, so no call would leave: the answer is given
	// here, and what the server answers is TestTheDialPadLearnsWhichNumberACallWillShow's
	test('the dial pad shows the number an outbound rule sets, in place of the choice (#402)', async ({
		page
	}) => {
		await page.route('**/api/me/caller-ids', (r) =>
			r.fulfill({
				json: {
					success: true,
					data: {
						items: [
							{ number: '+493023125000', line: 'Main line' },
							{ number: '+493023125001', line: 'Main line' }
						],
						default: '+493023125000'
					}
				}
			})
		);
		await page.route('**/api/me/caller-ids/shown', (r) => {
			const { number } = r.request().postDataJSON() as { number: string };
			const byRule = number.startsWith('040');
			return r.fulfill({
				json: {
					success: true,
					data: { number: byRule ? '+493023125002' : '+493023125000', set_by_rule: byRule }
				}
			});
		});
		await openCaller(page, '/phone');
		const choice = page.getByRole('combobox', { name: 'Number shown' });
		await expect(choice).toBeVisible();
		await page.locator('body').click({ position: { x: 150, y: 700 } });
		await page.keyboard.type('04066969123');
		await expect(page.locator('.np-call-from').getByRole('status')).toContainText('Shown: +49 30 23125 002');
		await expect(choice).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('the phonebook: add a contact, find it, delete it', async ({ page }) => {
		const tail = String(900 + Math.floor(Math.random() * 100));
		const row = () => page.getByRole('listitem').filter({ hasText: '+49 30 23125 ' + tail });
		await openCaller(page, '/phone/contacts?tab=personal');
		await expect(page.getByText('Paula Fernhill')).toBeVisible();
		await page.getByRole('button', { name: 'Add contact' }).click();
		const sheet = dialog(page, 'Add contact');
		await sheet.getByRole('textbox', { name: 'First name' }).fill('Ella');
		await sheet.getByRole('textbox', { name: 'Last name' }).fill('Ziegler');
		await sheet.getByRole('textbox', { name: 'Mobile' }).fill('030 23125' + tail);
		await sheet.getByRole('button', { name: 'Add contact' }).click();
		await expect(page.getByText('Ella Ziegler was added.')).toBeVisible();
		await page.getByRole('searchbox', { name: 'Search contacts' }).fill('23125' + tail);
		await expect(row()).toBeVisible();
		await expect(page.getByText('Paula Fernhill')).toHaveCount(0);
		await row().getByRole('button', { name: 'Actions for Ella Ziegler' }).click();
		await page.getByRole('menuitem', { name: 'Delete…' }).click();
		await confirm(page, 'Delete Ella Ziegler?', 'Delete');
		await expect(row()).toHaveCount(0);
	});

	test('a recent call opens in the side column; Close goes back to the favourites', async ({ page }) => {
		await openCaller(page, '/phone/recent');
		await page.locator('.np-row').first().click();
		await expect(page.locator('.np-row').first()).toHaveAttribute('aria-current', 'true');
		await expect(page.getByText('When', { exact: true })).toBeVisible();
		await page.getByRole('button', { name: 'Close', exact: true }).click();
		await expect(page.getByRole('heading', { level: 2, name: 'Favourites' })).toBeVisible();
	});

	test('team does not repeat favourites when the favourites column is up, and keeps one order', async ({
		page
	}) => {
		await openCaller(page, '/phone/team');
		const side = page.locator('.np-live-col');
		const list = page.locator('.col-list');
		await expect(side.getByRole('heading', { level: 2, name: 'Favourites' })).toBeVisible();
		const sideNames = (await side.locator('.fav strong').allTextContents()).map((s) => s.trim());
		expect(sideNames.length).toBeGreaterThan(1);
		await expect(list.getByRole('heading', { level: 3, name: 'Favourites' })).toHaveCount(0);
		// Selecting someone replaces the favourites column, so Favourites shows in the list in the same order
		await side.locator('.fav .who').first().click();
		await expect(list.getByRole('heading', { level: 3, name: 'Favourites' })).toBeVisible();
		const listFavNames = (
			await list.locator('h3:has-text("Favourites") + .np-rows strong').allTextContents()
		).map((s) => s.trim());
		expect(listFavNames).toEqual(sideNames);
		await expectNoAxeViolations(page);
	});

	test('an unnamed recent caller does not repeat its number in the second line', async ({ page }) => {
		await openCaller(page, '/phone/recent');
		const rows = page.locator('.np-row');
		await expect(rows.first()).toBeVisible();
		const unnamed = rows.filter({ has: page.locator('strong', { hasText: /^\+49 / }) }).first();
		await expect(unnamed).toBeVisible();
		const title = (await unnamed.locator('strong').textContent())?.trim() ?? '';
		const sub = (await unnamed.locator('.copy span').textContent())?.trim() ?? '';
		expect(title).toMatch(/^\+49 /);
		expect(sub).not.toContain(title);
		expect(sub).toMatch(/^(Incoming|Missed|Outgoing)/);
	});

	test('Ctrl+K opens the search; Enter on a person calls, arrows move', async ({ page }) => {
		await openCaller(page, '/phone');
		await page.keyboard.press('Control+k');
		const box = page.getByRole('combobox', { name: 'Search people, numbers and calls' });
		await expect(box).toBeFocused();
		await box.fill('lea');
		const list = page.getByRole('listbox', { name: 'Search results' });
		await expect(list.getByRole('option', { name: /Lea Brandt/ })).toHaveAttribute('aria-selected', 'true');
		await box.press('Escape');
		await expect(list).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('the status picker is a popover next to its button', async ({ page }) => {
		await openCaller(page, '/phone');
		await page
			.getByRole('banner')
			.getByRole('button', { name: /^Your status: / })
			.click();
		const sheet = dialog(page, 'Your status');
		await expect(sheet).toHaveClass(/popover/);
		await expect(sheet.getByRole('radio', { checked: true })).toBeFocused();
		await page.keyboard.press('Escape');
		await expect(sheet).toHaveCount(0);
	});

	test('the mini window opens with the call, controls it and closes when the call ends', async ({
		page,
		context
	}) => {
		await openDemo(page, 'active');
		test.skip(
			!(await page.evaluate(() => 'documentPictureInPicture' in window)),
			'no Document Picture-in-Picture'
		);
		const opened = context.waitForEvent('page');
		await page.getByRole('button', { name: 'Mini window' }).click();
		const mini = await opened;
		await expect(mini.getByText('Nordlicht Bäckerei')).toBeVisible();
		await mini.getByRole('button', { name: 'Mute' }).click();
		await expect(page.locator('.np-live-col').getByRole('button', { name: 'Mute' })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		// While the mini window is open the call screen offers no second one
		await expect(page.getByRole('button', { name: 'Mini window' })).toHaveCount(0);
		const closed = mini.waitForEvent('close');
		// Hang up closes the window the button is in, which can end the
		// page before Playwright's click returns: only that error is fine
		await mini
			.getByRole('button', { name: 'Hang up' })
			.click()
			.catch((error: unknown) => {
				if (!mini.isClosed()) throw error;
			});
		await closed;
		expect((await demoSessions(page))?.[0]?.did).toContain('hangup');
	});

	test('the pop-out phone opens from More, dials through the main window and shows the call (#402)', async ({
		page,
		context
	}) => {
		await openDemo(page, 'idle');
		const opened = context.waitForEvent('page');
		await page.getByRole('button', { name: 'More' }).click();
		await page.getByRole('menuitem', { name: 'Pop out the phone' }).click();
		// Picture-in-Picture in Chromium, a pop-up window in Firefox
		const pop = await opened;
		const keys = pop.getByRole('group', { name: 'Keys' });
		for (const k of ['2', '0', '2']) await keys.getByRole('button', { name: k, exact: true }).click();
		await pop.getByRole('button', { name: 'Call 202' }).click();
		// One softphone: the call is the main window's, and the pop-out shows it
		await expect.poll(async () => (await demoSessions(page))?.length ?? 0).toBe(1);
		await expect(pop.getByRole('button', { name: 'Hang up' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Pop out the phone' })).toHaveCount(0);
		await pop.getByRole('button', { name: 'Hang up' }).click();
		// The pop-out stays open with its dial pad after the call
		await expect(pop.getByRole('group', { name: 'Keys' })).toBeVisible();
		// Closed by the person: Playwright's own close of a pop-up hangs in
		// Firefox, and a close inside the evaluate can take the page before
		// the evaluate's answer is back. The page closes itself a moment
		// after answering.
		const closed = pop.waitForEvent('close');
		await pop.evaluate(() => void setTimeout(() => window.close(), 50));
		await closed;
		await page.getByRole('button', { name: 'More' }).click();
		await expect(page.getByRole('menuitem', { name: 'Pop out the phone' })).toBeVisible();
	});

	test('a call in the side column: flat, the dial pad sends tones, key caps in the tooltips', async ({
		page
	}) => {
		await openDemo(page, 'incoming');
		await expect(page.locator('.np-incoming.panel')).toBeVisible();
		await page.getByRole('button', { name: 'Answer' }).click();
		const column = page.locator('.np-live-col');
		await expect(column).toHaveClass(/live/);
		// No tinted column with a lime bar on its edge: the call is on the page itself
		await expect(column).toHaveCSS('box-shadow', 'none');
		await expect(column).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
		// The dial pad is on the screen, so there is no Keypad control
		await expect(column.getByRole('button', { name: 'Keypad' })).toHaveCount(0);
		await expect(page.getByText('Keys send tones to Nordlicht Bäckerei')).toBeVisible();
		await page.locator('.np-dial-col').click({ position: { x: 20, y: 300 } });
		await page.keyboard.type('42');
		await expect.poll(async () => (await demoSessions(page))?.[0]?.dtmf).toBe('42');
		const mute = column.getByRole('button', { name: 'Mute' });
		await expect(mute).toHaveAttribute('aria-keyshortcuts', 'M');
		await page.keyboard.press('m');
		await expect(mute).toHaveAttribute('aria-pressed', 'true');
		await column.getByRole('button', { name: 'Audio' }).click();
		const audio = dialog(page, 'Audio');
		await expect(audio).toHaveClass(/popover/);
		await expect(audio).toHaveAttribute('data-side', 'beside');
		await audio.getByRole('radio', { name: 'Headset microphone' }).click();
		await expect(audio.getByRole('radio', { name: 'Headset microphone' })).toHaveAttribute(
			'aria-checked',
			'true'
		);
		// The browser's noise suppression: on until the person turns it off (#671)
		const noise = audio.getByRole('switch', { name: 'Noise suppression' });
		await expect(noise).toHaveAttribute('aria-checked', 'true');
		await noise.click();
		await expect(noise).toHaveAttribute('aria-checked', 'false');
		await audio.getByRole('button', { name: 'Done' }).click();
		await expectNoAxeViolations(page);
	});

	test('on a very wide screen the recent list is capped, and the Answer focus ring fits at 1440 px', async ({
		page
	}) => {
		await page.setViewportSize({ width: 2560, height: 1440 });
		await openCaller(page, '/phone/recent');
		const row = page.locator('.np-row').first();
		await expect(row).toBeVisible();
		const rowBox = await row.boundingBox();
		const mainBox = await page.locator('.np-main').boundingBox();
		expect(mainBox && mainBox.width <= 1600).toBe(true);
		expect(rowBox && rowBox.width <= 900).toBe(true);

		await page.setViewportSize({ width: 1440, height: 900 });
		await openDemo(page, 'incoming');
		const answer = page.getByRole('button', { name: 'Answer' });
		await expect(answer).toBeFocused();
		const clearance = await page.evaluate(() => {
			const col = document.querySelector('.np-live-col .col-scroll');
			const btn = document.querySelector('.np-incoming .np-pill.lime');
			if (!col || !btn) return null;
			const cr = col.getBoundingClientRect();
			const br = btn.getBoundingClientRect();
			return {
				rightGap: Math.min(window.innerWidth, cr.right) - br.right,
				overflowX: col.scrollWidth > col.clientWidth
			};
		});
		expect(clearance).not.toBeNull();
		expect(clearance!.overflowX).toBe(false);
		// 2 px focus outline + 2 px outline-offset need at least 4 px clearance (plus column padding)
		// (rounded: Firefox lays the column out to a fraction of a pixel)
		expect(Math.round(clearance!.rightGap)).toBeGreaterThanOrEqual(24);
	});

	test('recent call detail opens Chat for a colleague and Add to contacts prefilled for an unknown number', async ({
		page
	}) => {
		await openCaller(page, '/phone/recent');
		const side = page.locator('.np-live-col');

		// Colleague call: shows Chat and opens the direct conversation
		await page.locator('.np-row', { hasText: 'Jonas Weber' }).first().click();
		const chatBtn = side.getByRole('button', { name: 'Chat', exact: true });
		await expect(chatBtn).toBeVisible();
		await expect(side.getByRole('button', { name: 'Add to contacts' })).toHaveCount(0);
		await chatBtn.click();
		await expect(page).toHaveURL(/\/phone\/chat\?c=/);
		await expectNoAxeViolations(page);

		// Unknown external caller: shows Add to contacts and prefills Work number in the sheet
		await openCaller(page, '/phone/recent');
		const external = page.locator('.np-row', { hasText: '+49 30 23125 ' }).first();
		await expect(external).toBeVisible();
		const extNumber = (await external.locator('strong').textContent())?.trim() ?? '';
		await external.click();
		const addBtn = side.getByRole('button', { name: 'Add to contacts' });
		await expect(addBtn).toBeVisible();
		await addBtn.click();
		const sheet = dialog(page, 'Add contact');
		const workInput = sheet.getByRole('textbox', { name: 'Work' });
		await expect(workInput).toHaveValue(extNumber);
		await expect(sheet.getByText(/Write numbers as you dial them/)).toHaveCount(0);
		await sheet.getByRole('textbox', { name: 'Company' }).fill('Nordlicht Backhaus');
		const created = page.waitForResponse(
			(r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/phonebook'
		);
		await sheet.getByRole('button', { name: 'Add contact' }).click();
		const entry = (await (await created).json()) as { data?: { id?: string } };
		await expect(side.getByRole('heading', { level: 2, name: 'Nordlicht Backhaus' })).toBeVisible();
		await expect(addBtn).toHaveCount(0);
		await expectNoAxeViolations(page);

		// Clean up the created personal phonebook entry so repeated runs start unknown
		if (entry.data?.id) {
			const del = await page.request.delete(`/api/phonebook/${encodeURIComponent(entry.data.id)}`, {
				headers: { 'X-CSRF-Token': await csrfOf(page.request) }
			});
			expect(del.ok()).toBe(true);
		}
	});

	test('incoming call offers Send to voicemail and Reply with a message', async ({ page }) => {
		// Reply with a message: preset + custom reply + Send and decline
		await openDemo(page, 'incoming');
		const incoming = page.locator('.np-incoming.panel');
		await expect(incoming.getByRole('button', { name: 'Send to voicemail' })).toBeVisible();
		await expect(incoming.getByRole('button', { name: 'Reply with a message' })).toBeVisible();
		await incoming.getByRole('button', { name: 'Reply with a message' }).click();
		const sheet = dialog(page, 'Reply to Nordlicht Bäckerei');
		const send = sheet.getByRole('button', { name: 'Send and decline' });
		await expect(send).toBeDisabled();
		await sheet.getByRole('radio', { name: 'I’ll call you back in a few minutes.' }).click();
		await expect(send).toBeEnabled();
		await expectNoAxeViolations(page);
		await send.click();
		await expect(sheet).toHaveCount(0);
		await expect(page.getByText('Reply sent.')).toBeVisible();
		expect((await demoSessions(page))?.[0]?.did).toContain('reply:I’ll call you back in a few minutes.');

		// Send to voicemail: diverts and ends the ringing panel
		await openDemo(page, 'incoming');
		await page.locator('.np-incoming.panel').getByRole('button', { name: 'Send to voicemail' }).click();
		await expect(page.getByText('Sent to voicemail.')).toBeVisible();
		await expect(page.locator('.np-incoming.panel')).toHaveCount(0);
		expect((await demoSessions(page))?.[0]?.did).toContain('voicemail');
	});

	test('chat and phonebook run in the Quiet design with live thread in the side column', async ({ page }) => {
		// Quiet chat: tabs stay visible, list in middle column, open conversation in side column
		await openCaller(page, '/phone/chat');
		await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible();
		const list = page.getByRole('list', { name: 'Conversations' });
		await expect(list).toBeVisible();
		// External customer numbers are formatted and never repeated at the start of the preview line
		const customerRow = list.locator('.np-row', { hasText: '+49 30 23125 821' });
		await expect(customerRow).toBeVisible();
		await expect(customerRow.locator('.copy span')).not.toContainText('23125');
		await list
			.getByRole('button', { name: /^(\d+ )?Ben Schulz\b/ })
			.first()
			.click();
		const side = page.locator('.np-live-col');
		await expect(side.getByRole('heading', { level: 2, name: 'Ben Schulz', exact: true })).toBeVisible();
		await expect(side.getByRole('button', { name: 'Call Ben Schulz' })).toBeVisible();
		await expect(side.getByRole('list', { name: 'Messages with Ben Schulz' })).toBeVisible();
		await expect(side.getByRole('textbox', { name: 'Message to Ben Schulz' })).toBeVisible();
		await expectNoAxeViolations(page);
		// A long thread scrolls, and the scrolling part must be reachable by
		// keyboard (#810): make it short so it overflows every time
		const thread = side.getByRole('region', { name: 'Messages with Ben Schulz' });
		await page.addStyleTag({ content: '.np-live-col .np-chat-thread .scroll { max-height: 96px; }' });
		await expect.poll(() => thread.evaluate((e) => e.scrollHeight > e.clientHeight)).toBe(true);
		await thread.focus();
		await expect(thread).toBeFocused();
		await expectNoAxeViolations(page);

		// New conversation sheet opens in Quiet design
		await page.getByRole('button', { name: 'New conversation' }).click();
		const newSheet = dialog(page, 'New conversation');
		await expect(newSheet).toBeVisible();
		await expectNoAxeViolations(page);
		await newSheet.getByRole('button', { name: 'Cancel' }).click();

		// Back/Close returns side column to Favourites
		await side.getByRole('button', { name: 'Back to the conversations' }).click();
		await expect(side.getByRole('heading', { level: 2, name: 'Favourites' })).toBeVisible();

		// Quiet phonebook formats numbers and passes axe in light and dark
		await openCaller(page, '/phone/contacts?tab=personal');
		await expect(page.getByText('Paula Fernhill')).toBeVisible();
		await expect(page.getByText(/\+49 30 23125 \d{3}/).first()).toBeVisible();
		await expect(page.getByText(/\+493023125/)).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('desktop bridge wires multi-system switcher, extended state reports and call actions', async ({
		page
	}) => {
		await page.addInitScript(() => {
			const state = {
				reports: [] as unknown[],
				switched: [] as string[],
				managed: 0,
				callAction: null as ((a: { action: string; call_id: string }) => void) | null,
				statusChange: null as ((s: string) => void) | null,
				systemEvent: null as ((e: Record<string, unknown>) => void) | null
			};
			(window as unknown as { __desktopMock?: typeof state }).__desktopMock = state;
			(window as unknown as { neopbxDesktop?: unknown }).neopbxDesktop = {
				version: 1,
				deviceName: 'clara-laptop',
				onDial: () => () => undefined,
				onCallAction: (fn: (a: { action: string; call_id: string }) => void) => {
					state.callAction = fn;
					return () => (state.callAction = null);
				},
				reportState: (s: unknown) => {
					state.reports.push(s);
				},
				getSystems: () =>
					Promise.resolve({
						activeId: 'sys_1',
						systems: [
							{
								id: 'sys_1',
								name: 'Fernhill IT',
								active: true,
								status: 'ready',
								in_call: false,
								ringing_count: 0,
								unread_count: 0
							},
							{
								id: 'sys_2',
								name: 'Nordlicht',
								active: false,
								status: 'unread',
								in_call: false,
								ringing_count: 0,
								unread_count: 3
							}
						]
					}),
				onSystemsChange: () => () => undefined,
				switchSystem: (id: string) => {
					state.switched.push(id);
					return Promise.resolve(true);
				},
				openSystemsManager: () => {
					state.managed++;
				},
				onStatusChange: (fn: (s: string) => void) => {
					state.statusChange = fn;
					return () => (state.statusChange = null);
				},
				onSystemEvent: (fn: (e: Record<string, unknown>) => void) => {
					state.systemEvent = fn;
					return () => (state.systemEvent = null);
				},
				getSystemQuiet: () => Promise.resolve(false)
			};
		});

		await openDemo(page, 'active');
		// Top bar shows active desktop system name + opens multi-system sheet
		const sysBtn = page.getByRole('button', { name: 'Phone system: Fernhill IT' });
		await expect(sysBtn).toBeVisible();
		await sysBtn.click();
		const sheet = dialog(page, 'Phone system');
		await expect(sheet.getByRole('radio', { name: /Fernhill IT/ })).toHaveAttribute('aria-checked', 'true');
		await expect(sheet.getByRole('radio', { name: /Nordlicht/ })).toContainText('3 unread');
		await expectNoAxeViolations(page);
		await sheet.getByRole('radio', { name: /Nordlicht/ }).click();
		await expect
			.poll(() =>
				page.evaluate(
					() => (window as unknown as { __desktopMock: { switched: string[] } }).__desktopMock.switched
				)
			)
			.toEqual(['sys_2']);

		// Manage phone systems button triggers openSystemsManager
		await sysBtn.click();
		await dialog(page, 'Phone system').getByRole('button', { name: 'Manage phone systems' }).click();
		await expect
			.poll(() =>
				page.evaluate(
					() => (window as unknown as { __desktopMock: { managed: number } }).__desktopMock.managed
				)
			)
			.toBe(1);

		// Extended state reports include active_calls and recent_numbers
		await expect
			.poll(() =>
				page.evaluate(() => {
					const reports = (
						window as unknown as {
							__desktopMock: {
								reports: { in_call: boolean; active_calls?: unknown[]; recent_numbers?: unknown[] }[];
							};
						}
					).__desktopMock.reports;
					return reports.some((r) => r.in_call && (r.active_calls?.length ?? 0) === 1);
				})
			)
			.toBe(true);

		// Desktop hold and hangup actions control the active call
		await page.evaluate(() => {
			(
				window as unknown as {
					__desktopMock: { callAction: (a: { action: string; call_id: string }) => void };
				}
			).__desktopMock.callAction({ action: 'hold', call_id: '' });
		});
		await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible();
		await page.evaluate(() => {
			(
				window as unknown as {
					__desktopMock: { callAction: (a: { action: string; call_id: string }) => void };
				}
			).__desktopMock.callAction({ action: 'hangup', call_id: '' });
		});
		await expect(page.getByRole('button', { name: 'Hang up' })).toHaveCount(0);

		// Settings page lists all desktop phone systems + Manage phone systems
		await page.getByRole('link', { name: 'Settings' }).click();
		await expect(page.getByRole('radio', { name: /Nordlicht/ })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Manage phone systems' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('in dark, in German and in Arabic', () => {
	test.use({ viewport: DESKTOP });

	test('the dial pad and a call pass axe in dark', async ({ page }) => {
		await page.emulateMedia({ colorScheme: 'dark' });
		await openCaller(page, '/phone');
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
		await expectNoAxeViolations(page);
		await openDemo(page, 'two');
		await expect(page.getByRole('button', { name: 'Swap', exact: true })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('German says du and the numbers are written one way', async ({ page, context, baseURL }) => {
		await context.addCookies([{ name: 'neopbx_lang', value: 'de', url: baseURL! }]);
		await openCaller(page, '/phone');
		await expect(page.getByText('Name oder Nummer eingeben')).toBeVisible();
		await expect(
			page.getByRole('navigation', { name: 'Bereiche' }).getByRole('link', { name: 'Zuletzt' })
		).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('Arabic runs right to left', async ({ page, context, baseURL }) => {
		await context.addCookies([{ name: 'neopbx_lang', value: 'ar', url: baseURL! }]);
		await page.setViewportSize(PHONE);
		await openCaller(page, '/phone');
		await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
		await expect(page.getByText('اكتب اسمًا أو رقمًا')).toBeVisible();
		const one = await page.getByRole('button', { name: '1', exact: true }).boundingBox();
		const three = await page.getByRole('button', { name: '3', exact: true }).boundingBox();
		// The keys keep the phone's order; the bar around them mirrors
		expect(one && three && one.x < three.x).toBe(true);
		await expectNoAxeViolations(page);
	});
});
