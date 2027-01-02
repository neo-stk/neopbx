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
	await expect(page.getByRole('heading', { level: 1, name: 'Calls' })).toBeAttached();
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

/** Both sides are connected: only then does a call take tones */
async function expectCallUp(page: Page): Promise<void> {
	await expect
		.poll(() =>
			page.evaluate(
				() =>
					(window as unknown as { neopbxWebCaller?: { snapshot: { calls: { state: string }[] } } })
						.neopbxWebCaller?.snapshot.calls[0]?.state
			)
		)
		.toBe('active');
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
		// Every row under Recorded has a recording: the page of its person opens one
		for (let i = 0; i < recorded; i++) {
			const title = (await rows.nth(i).locator('strong').textContent())?.trim() ?? '';
			await rows.nth(i).click();
			await expect(
				page.getByRole('heading', { level: 2, name: title.replace(/ \(\d+\)$/, '') })
			).toBeVisible();
			// What happened with them has at least one call that opens with its recording
			await expect(page.locator('.np-person button[aria-expanded]').first()).toBeVisible();
		}
		await berlin.click();
		await expect(page.getByRole('heading', { level: 2, name: 'Caller from Berlin' })).toBeVisible();
		await page.locator('.np-person button[aria-expanded]').first().click();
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
		await expect(page.getByRole('heading', { level: 1, name: 'Keypad' })).toBeAttached();
		const tabs = page.getByRole('navigation', { name: 'Sections' });
		await expect(tabs.getByRole('link', { name: 'Keypad' })).toHaveAttribute('aria-current', 'page');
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

	test('the Call button is on the screen without scrolling, above the one bar at the bottom', async ({
		page
	}) => {
		await openCaller(page, '/phone');
		const keys = page.getByRole('group', { name: 'Keys' });
		await expect(keys).toBeVisible();
		for (const k of ['2', '0', '2']) await keys.getByRole('button', { name: k, exact: true }).click();
		const call = await page.locator('.np-call-button').boundingBox();
		const tabs = await page.getByRole('navigation', { name: 'Sections' }).boundingBox();
		expect(call && tabs).toBeTruthy();
		expect(call!.y + call!.height).toBeLessThanOrEqual(tabs!.y);
		// Nothing to scroll: a few pixels too many move the keys only now and then
		expect(await page.locator('main.np-view').evaluate((el) => el.scrollHeight - el.clientHeight)).toBe(0);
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

	test('the calls with their filter; one opens the page of its person in place and Back returns', async ({
		page
	}) => {
		await openCaller(page, '/phone/recent');
		await expect(page.getByRole('heading', { level: 1, name: 'Calls' })).toBeAttached();
		const rows = page.locator('.np-row');
		await expect(rows.first()).toBeVisible();
		await page.getByRole('group', { name: 'Show calls' }).getByRole('button', { name: 'Missed' }).click();
		await expect(page.locator('.np-row.missed').first()).toBeVisible();
		await expect(page.locator('.np-row:not(.missed)')).toHaveCount(0);
		await rows.first().click();
		const person = page.getByRole('article');
		await expect(person.getByRole('heading', { level: 2 })).toBeVisible();
		await expect(person.getByText(/^(Missed|You called|Called you)/).first()).toBeVisible();
		// The list keeps its place behind the page, and there is no second bar
		await expect(rows.first()).toBeHidden();
		await expect(page.getByRole('navigation')).toHaveCount(1);
		await expectNoAxeViolations(page);
		await person.getByRole('button', { name: 'Back to the list' }).click();
		await expect(page.getByRole('group', { name: 'Show calls' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('people: the field finds somebody, their page has the favourite switch', async ({ page }) => {
		await openCaller(page, '/phone/team');
		await expect(page.getByRole('heading', { level: 3, name: 'Favourites' })).toBeVisible();
		const field = page.getByRole('combobox', { name: 'Name or number' });
		await field.fill('schulz');
		await expect(page.getByRole('grid', { name: 'Search results' }).getByRole('row')).toHaveCount(1);
		// On a name Enter opens the person, it calls nobody
		await field.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: 'Ben Schulz' })).toBeVisible();
		const fav = page.getByRole('article').getByRole('button', { name: / favourites$/ });
		const before = await fav.getAttribute('aria-pressed');
		const saved = nextRequest(page, 'PUT', /^\/api\/me\/favourites$/);
		await fav.click();
		expect(bodyOf(await saved).items).toBeDefined();
		await expect(fav).toHaveAttribute('aria-pressed', before === 'true' ? 'false' : 'true');
		await fav.click();
		await expect(fav).toHaveAttribute('aria-pressed', before ?? 'false');
		await expectNoAxeViolations(page);
	});

	test('voicemail: a message opens with its play bar, its transcript and who left it', async ({ page }) => {
		await openCaller(page, '/phone/voicemail');
		const lena = page.locator('.np-row', { hasText: 'Lena Brandt' });
		await expect(lena).toBeVisible();
		await lena.click();
		await expect(page.getByRole('heading', { level: 2, name: 'Lena Brandt' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Play' })).toBeVisible();
		await expect(page.getByRole('slider', { name: 'Position' })).toBeVisible();
		await expect(page.getByText(/The invoice for October has the old address/)).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Back to the list' }).click();
		await page.getByRole('group', { name: 'Show messages' }).getByRole('button', { name: 'Heard' }).click();
		await expect(page.locator('.np-row', { hasText: 'Malte Ostermann' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('settings one topic at a time: sound, notifications and push; the app installs and opens on the keypad', async ({
		page,
		baseURL
	}) => {
		await openCaller(page, '/phone/settings');
		const topics = page.getByRole('navigation', { name: 'Settings' });
		await expect(topics.getByRole('link')).toHaveText([
			/^Sound$/,
			/^Notifications$/,
			/^Status and forwarding$/,
			/^Devices$/,
			'Fax',
			/^Appearance$/
		]);
		await topics.getByRole('link', { name: 'Sound' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Sound' })).toBeVisible();
		await expect(page.getByRole('combobox', { name: 'Ring tone' })).toBeVisible();
		await expect(page.getByRole('meter', { name: 'Input level' })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Back to the list' }).click();
		await topics.getByRole('link', { name: 'Notifications' }).click();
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

	test('More has the rest of the menu; the own sheet rises from the bottom and changes the status', async ({
		page
	}) => {
		await openCaller(page, '/phone');
		await page.getByRole('button', { name: /^More/ }).click();
		const more = dialog(page, 'More');
		await expect(more).toHaveClass(/bottom/);
		for (const name of [/^Voicemail/, /^Supervisor/, /^Admin/, /^Settings/])
			await expect(more.getByRole('button', { name })).toBeVisible();
		await expectNoAxeViolations(page);
		await more.getByRole('button', { name: /^Clara Fernhill/ }).click();
		const sheet = dialog(page, 'Clara Fernhill');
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
		// With the strip above it the Call button still ends above the bar (#972)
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
		// The call covers the screen, the bar at the bottom too
		await expect(page.getByRole('navigation')).toHaveCount(0);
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

	test('a call shrinks to a strip, the pages work under it, and the strip brings it back', async ({
		page
	}) => {
		await openDemo(page, 'active');
		await expect(page.getByRole('button', { name: 'Add person' })).toBeVisible();
		await page.getByRole('button', { name: 'Make the call small' }).click();
		const strip = page.getByRole('region', { name: 'Call with Nordlicht Bäckerei' });
		await expect(strip.getByRole('button', { name: 'Hang up' })).toBeVisible();
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
		await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'People' }).click();
		await expect(page.locator('.np-row').first()).toBeVisible();
		await expectNoAxeViolations(page);
		await strip.getByRole('button', { name: /Show the call large/ }).click();
		await expect(page.getByRole('button', { name: 'Add person' })).toBeVisible();
	});

	test('a second call rings: Hold and answer, then two calls with Swap', async ({ page }) => {
		await openDemo(page, 'waiting');
		const card = page.getByRole('group', { name: 'Second call' });
		await expect(card).toContainText('Praxis Dr. Albrecht');
		// With the waiting call on top, Hang up is still on the screen
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeInViewport({ ratio: 1 });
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
		await sheet.getByRole('button', { name: 'Transfer now' }).click();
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
		await sheet.getByRole('button', { name: 'Transfer now' }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.referred).toBe('202');
	});

	test('Escape hangs up only when pressed twice', async ({ page }) => {
		await openDemo(page, 'active');
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
		// Outside every field and button
		await page.locator('.np-call .time').click();
		await page.keyboard.press('Escape');
		// The second press counts within two seconds: nothing else waits in between
		await expect(page.getByText('Press Escape again to hang up')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(page.getByRole('group', { name: 'Keys' })).toBeVisible();
	});
});

test.describe('on a desktop', () => {
	test.use({ viewport: DESKTOP });

	test('one menu, one field and a list: what is typed anywhere lands in the field and finds people', async ({
		page
	}) => {
		await openCaller(page, '/phone');
		const menu = page.getByRole('navigation', { name: 'Sections' });
		await expect(menu.getByRole('link', { name: /^Calls/ })).toHaveAttribute('aria-current', 'page');
		for (const name of [
			/^Calls/,
			/^People/,
			/^Chat/,
			/^Voicemail/,
			/^Fax/,
			'Supervisor',
			'Admin',
			'Settings'
		])
			await expect(menu.getByRole('link', { name })).toHaveCount(1);
		await expect(menu.getByRole('link')).toHaveCount(8); // Nothing picked: the side stays empty
		await expect(page.getByRole('article')).toHaveCount(0);
		await page.locator('.np-list-tabs').click({ position: { x: 300, y: 20 } });
		await page.keyboard.type('paula');
		const field = page.getByRole('combobox', { name: 'Name or number' });
		await expect(field).toBeFocused();
		await expect(field).toHaveValue('paula');
		const hits = page.getByRole('grid', { name: 'Search results' });
		await expect(hits.getByRole('row').first()).toContainText('Paula Fernhill');
		await expectNoAxeViolations(page);
		await field.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: 'Paula Fernhill' })).toBeVisible();
		await expect(field).toHaveValue('');
		// Enter means the same with the focus elsewhere: a name opens, it does not call
		await field.fill('jonas');
		await page.locator('.np-split .side').click({ position: { x: 500, y: 700 } });
		await expect(field).not.toBeFocused();
		await page.keyboard.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: 'Jonas Weber' })).toBeVisible();
	});

	test('the dial pad opens beside the field with redial and paste; Escape closes it', async ({ page }) => {
		await openCaller(page, '/phone');
		const button = page.getByRole('button', { name: 'Dial pad' });
		await button.click();
		const pad = page.locator('.np-top .pad');
		await expect(pad.locator('.match.redial')).toBeVisible();
		for (const k of ['2', '0', '2']) await pad.getByRole('button', { name: k, exact: true }).click();
		await expect(page.getByRole('combobox', { name: 'Name or number' })).toHaveValue('202');
		await expect(page.locator('.np-call-button')).toHaveAccessibleName('Call Lea Brandt');
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');
		await expect(pad).toHaveCount(0);
		await expect(button).toBeFocused();
	});

	// The stack's lines are off, so no call would leave: the answer is given
	// here, and what the server answers is TestTheDialPadLearnsWhichNumberACallWillShow's
	test('beside Call stands the number an outbound rule sets, in place of the choice (#402)', async ({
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
		await page.getByRole('combobox', { name: 'Name or number' }).fill('04066969123');
		await expect(page.locator('.np-call-from').getByRole('status')).toContainText('Shown: +49 30 23125 002');
		await expect(choice).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('contacts: a new one is filled in in place, found, edited and deleted', async ({ page }) => {
		const tail = String(900 + Math.floor(Math.random() * 100));
		await openCaller(page, '/phone/contacts?tab=personal');
		await expect(page.locator('.np-row', { hasText: 'Paula Fernhill' })).toBeVisible();
		await page.getByRole('button', { name: 'New contact' }).click();
		const form = page.getByRole('form', { name: 'Add contact' });
		await form.getByRole('textbox', { name: 'First name' }).fill('Ella');
		await form.getByRole('textbox', { name: 'Last name' }).fill('Ziegler');
		await form.getByRole('textbox', { name: 'Mobile' }).fill('030 23125' + tail);
		await expectNoAxeViolations(page);
		await form.getByRole('button', { name: 'Add contact' }).click();
		await expect(page.getByText('Ella Ziegler was added.')).toBeVisible();
		const person = page.getByRole('article');
		await expect(person.getByRole('heading', { level: 2, name: 'Ella Ziegler' })).toBeVisible();
		await expect(person.getByText('+49 30 23125 ' + tail).first()).toBeVisible();
		await expect(page.locator('.np-row', { hasText: 'Ella Ziegler' })).toBeVisible();

		await page.getByRole('combobox', { name: 'Name or number' }).fill('23125' + tail);
		await page.getByRole('grid', { name: 'Search results' }).getByText('Ella Ziegler').click();
		await person.getByRole('button', { name: 'Edit' }).click();
		const edit = page.getByRole('form', { name: 'Edit contact' });
		await edit.getByRole('textbox', { name: 'Company' }).fill('Ziegler Bau');
		await edit.getByRole('button', { name: 'Save' }).click();
		await expect(person.getByText(/Ziegler Bau/)).toBeVisible();
		await person.getByRole('button', { name: 'Edit' }).click();
		await edit.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete Ella Ziegler?', 'Delete');
		await expect(page.locator('.np-row', { hasText: 'Ella Ziegler' })).toHaveCount(0);
		await expect(person).toHaveCount(0);
	});

	test('a row offers Call while it has the focus and opens the person beside the list', async ({ page }) => {
		await openCaller(page, '/phone/recent');
		const row = page.locator('.np-row').first();
		await row.focus();
		await expect(
			page
				.locator('.np-row-place')
				.first()
				.getByRole('button', { name: /^Call / })
		).toBeVisible();
		await row.click();
		await expect(row).toHaveAttribute('aria-current', 'true');
		await expect(row).toBeVisible();
		await expect(page.getByRole('article').getByRole('heading', { level: 3, name: 'Recent' })).toBeVisible();
	});

	test('the team has the favourites on top and lists nobody twice', async ({ page }) => {
		await openCaller(page, '/phone/team');
		await expect(page.getByRole('heading', { level: 3, name: 'Favourites' })).toBeVisible();
		const names = (await page.locator('.np-row strong').allTextContents()).map((x) => x.trim());
		expect(names.length).toBeGreaterThan(4);
		expect(new Set(names).size).toBe(names.length);
		await expectNoAxeViolations(page);
	});

	test('an unnamed caller does not repeat its number in the second line', async ({ page }) => {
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

	test('Ctrl+K goes to the field; the arrows reach a hit and its Call, Escape closes', async ({ page }) => {
		await openCaller(page, '/phone');
		await page.keyboard.press('Control+k');
		const box = page.getByRole('combobox', { name: 'Name or number' });
		await expect(box).toBeFocused();
		await box.fill('lea');
		const hits = page.getByRole('grid', { name: 'Search results' });
		const lea = hits.getByRole('gridcell', { name: /Lea Brandt/ }).first();
		await expect(lea).toHaveAttribute('aria-selected', 'true');
		await box.press('ArrowDown');
		await box.press('ArrowRight');
		await expect(hits.getByRole('gridcell', { name: 'Call Lea Brandt' })).toHaveAttribute(
			'aria-selected',
			'true'
		);
		await box.press('Escape');
		await expect(hits).toHaveCount(0);
		await expectNoAxeViolations(page);
	});

	test('Enter calls a typed number, and on a name only the Call that was chosen', async ({ page }) => {
		await openDemo(page, 'idle');
		const box = page.getByRole('combobox', { name: 'Name or number' });
		await box.fill('lea');
		await expect(page.getByRole('grid', { name: 'Search results' })).toContainText('Lea Brandt');
		await box.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: 'Lea Brandt' })).toBeVisible();
		expect(await demoSessions(page)).toHaveLength(0);
		await box.fill('lea');
		await expect(page.getByRole('grid', { name: 'Search results' })).toContainText('Lea Brandt');
		await box.press('ArrowDown');
		await box.press('ArrowRight');
		await box.press('Enter');
		await expect.poll(async () => (await demoSessions(page))?.length).toBe(1);
		await page.getByRole('button', { name: 'Hang up' }).click();
		await box.fill('030 23125 999');
		await box.press('Enter');
		await expect.poll(async () => (await demoSessions(page))?.length).toBe(2);
	});

	test('the own sheet has status, account, help and Sign out beside its button', async ({ page }) => {
		await openCaller(page, '/phone');
		await page.getByRole('button', { name: /^Clara Fernhill/ }).click();
		const sheet = dialog(page, 'Clara Fernhill');
		await expect(sheet).toHaveClass(/popover/);
		await expect(sheet.getByRole('radio', { checked: true })).toBeFocused();
		for (const name of ['Your account', 'Help', 'Sign out'])
			await expect(sheet.getByRole('button', { name })).toBeVisible();
		await expectNoAxeViolations(page);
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
		await page.getByRole('button', { name: 'Show the call large' }).last().click();
		await page.getByRole('button', { name: 'Mini window' }).click();
		const mini = await opened;
		await expect(mini.getByText('Nordlicht Bäckerei')).toBeVisible();
		await mini.getByRole('button', { name: 'Mute' }).click();
		await expect(page.locator('.np-call').getByRole('button', { name: 'Mute' })).toHaveAttribute(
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

	test('the pop-out phone opens from the own sheet, dials through the main window and shows the call (#402)', async ({
		page,
		context
	}) => {
		await openDemo(page, 'idle');
		const opened = context.waitForEvent('page');
		const me = page.getByRole('button', { name: /^Clara Fernhill/ });
		const popOut = page.getByRole('button', { name: 'Pop out the phone' });
		await me.click();
		await popOut.click();
		// Picture-in-Picture in Chromium, a pop-up window in Firefox
		const pop = await opened;
		const keys = pop.getByRole('group', { name: 'Keys' });
		for (const k of ['2', '0', '2']) await keys.getByRole('button', { name: k, exact: true }).click();
		await pop.getByRole('button', { name: 'Call 202' }).click();
		// One softphone: the call is the main window's, and the pop-out shows it
		await expect.poll(async () => (await demoSessions(page))?.length ?? 0).toBe(1);
		await expect(pop.getByRole('button', { name: 'Hang up' })).toBeVisible();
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
		await me.click();
		await expect(popOut).toBeVisible();
	});

	test('a call is a bar: the page stays usable, keys send tones, large it has every action', async ({
		page
	}) => {
		await openDemo(page, 'incoming');
		await expect(page.locator('.np-incoming')).toBeVisible();
		await page.getByRole('button', { name: 'Answer' }).click();
		const bar = page.getByRole('region', { name: 'Call with Nordlicht Bäckerei' });
		await expect(bar).toBeVisible();
		// The bar comes with the answer, a moment before the call is up and takes tones
		await expectCallUp(page);
		await page.locator('.np-list-tabs').click({ position: { x: 300, y: 20 } });
		await page.keyboard.type('42');
		await expect.poll(async () => (await demoSessions(page))?.[0]?.dtmf).toBe('42');
		await bar.getByRole('button', { name: 'Keypad' }).click();
		const pad = dialog(page, 'Keypad');
		await expect(pad).toHaveClass(/popover/);
		await pad.getByRole('button', { name: 'Hash' }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.dtmf).toBe('42#');
		await pad.getByRole('button', { name: 'Done' }).click();
		const mute = bar.getByRole('button', { name: 'Mute' });
		await expect(mute).toHaveAttribute('aria-keyshortcuts', 'M');
		await page.keyboard.press('m');
		await expect(mute).toHaveAttribute('aria-pressed', 'true');

		// The page under the bar works on: the team offers Transfer now
		await page
			.getByRole('navigation', { name: 'Sections' })
			.getByRole('link', { name: /^People/ })
			.click();
		await expect(page).toHaveURL(/\/phone\/team/);
		const jonas = page.locator('.np-row', { hasText: 'Jonas Weber' });
		// The calls went with their list: there he may stand under two days
		await expect(jonas).toHaveCount(1);
		await jonas.click();
		const person = page.getByRole('article');
		// Transfer beside Call, and it asks how
		await expect(person.getByRole('button', { name: 'Call', exact: true })).toBeVisible();
		await person.getByRole('button', { name: 'Transfer Jonas Weber' }).click();
		await expect(page.getByRole('menuitem', { name: 'Ask first' })).toBeVisible();
		await expectNoAxeViolations(page);
		await page.keyboard.press('Escape');

		// The name leads to the caller's page, the arrow to the large call
		await bar.getByRole('button', { name: /^Nordlicht Bäckerei/ }).click();
		await expect(person.getByRole('heading', { level: 2, name: 'Nordlicht Bäckerei' })).toBeVisible();
		await expect(person.getByRole('button', { name: /^Transfer/ })).toHaveCount(0);
		await jonas.click();
		await bar.getByRole('button', { name: 'Show the call large' }).click();
		const large = page.locator('.np-call');
		await large.getByRole('button', { name: 'Audio' }).click();
		const audio = dialog(page, 'Audio');
		await expect(audio).toHaveClass(/popover/);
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
		// Small again, the page is where it was
		await large.getByRole('button', { name: 'Make the call small' }).click();
		await expect(person.getByRole('heading', { level: 2, name: 'Jonas Weber' })).toBeVisible();
		await page.locator('.np-row-place', { hasText: 'Lea Brandt' }).hover();
		await page.getByRole('button', { name: 'Transfer Lea Brandt' }).click();
		expect((await demoSessions(page))?.[0]?.referred).toBeFalsy();
		await page.getByRole('menuitem', { name: 'Transfer now' }).click();
		await expect.poll(async () => (await demoSessions(page))?.[0]?.referred).toBe('202');
	});

	test('a call that rings while somebody types is a row and leaves what they type alone', async ({
		page
	}) => {
		await openDemo(page, 'idle');
		await page
			.getByRole('navigation', { name: 'Sections' })
			.getByRole('link', { name: /^People/ })
			.click();
		await page.getByRole('link', { name: 'Contacts' }).click();
		await page.getByRole('button', { name: 'New contact' }).click();
		const first = page.getByRole('textbox', { name: 'First name' });
		await first.fill('El');
		await page.evaluate(() => {
			const w = window as unknown as {
				neopbxDemo: { play(s: string, p: unknown): Promise<void> };
				neopbxWebCaller: { phone: unknown };
			};
			return w.neopbxDemo.play('incoming', w.neopbxWebCaller.phone);
		});
		const row = page.getByRole('group', { name: 'Incoming call from Nordlicht Bäckerei' });
		await expect(row).toBeVisible();
		await expect(first).toBeFocused();
		await page.keyboard.type('la');
		await expect(first).toHaveValue('Ella');
		await row.getByRole('button', { name: 'Answer' }).click();
		await expect(page.getByRole('button', { name: 'Hang up' })).toBeVisible();
		await expect(first).toHaveValue('Ella');
	});

	test('a wide window is used in full, with a list of fixed width and text of a readable one', async ({
		page
	}) => {
		await page.setViewportSize({ width: 2560, height: 1440 });
		await openCaller(page, '/phone/recent');
		const row = page.locator('.np-row').first();
		await expect(row).toBeVisible();
		await row.click();
		const main = await page.locator('main.np-view').boundingBox();
		expect(Math.round(main!.x + main!.width)).toBe(2560);
		expect((await row.boundingBox())!.width).toBeLessThanOrEqual(520);
		await expect(page.getByRole('article')).toBeVisible();
		expect((await page.getByRole('article').boundingBox())!.width).toBeLessThanOrEqual(900);
		for (const width of [1366, 1000, 800]) {
			await page.setViewportSize({ width, height: 800 });
			expect(
				await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
			).toBeLessThanOrEqual(0);
			await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible();
		}
	});

	test('the page of a colleague opens Chat', async ({ page }) => {
		await openCaller(page, '/phone/recent');
		const person = page.getByRole('article');
		await page.locator('.np-row', { hasText: 'Jonas Weber' }).first().click();
		const chatBtn = person.getByRole('button', { name: 'Chat', exact: true });
		await expect(chatBtn).toBeVisible();
		await chatBtn.click();
		await expect(page).toHaveURL(/\/phone\/chat\?c=/);
		await expectNoAxeViolations(page);
	});

	// The server says who a number belongs to for a day after the call. The seeded calls pass
	// that age at some time of the day, so here every call is two days old: the page must do
	// without asking, and a refused request would fail the test
	test('the unknown number of an old call can be saved with it filled in and has its name at once', async ({
		page
	}) => {
		const older = (at: string | null) => at && new Date(Date.parse(at) - 48 * 3_600_000).toISOString();
		await page.route(
			(url) => url.pathname === '/api/calls',
			async (route) => {
				const res = await route.fetch();
				const body = (await res.json()) as { data: { items: Record<string, string | null>[] } };
				const items = body.data.items.map((c) => ({
					...c,
					started_at: older(c.started_at ?? null),
					ended_at: older(c.ended_at ?? null)
				}));
				await route.fulfill({ response: res, json: { ...body, data: { ...body.data, items } } });
			}
		);
		await openCaller(page, '/phone/recent');
		const person = page.getByRole('article');
		const external = page.locator('.np-row', { hasText: '+49 30 23125 ' }).first();
		await expect(external).toBeVisible();
		const extNumber = (await external.locator('strong').textContent())?.trim().replace(/ \(\d+\)$/, '') ?? '';
		await external.click();
		await person.getByRole('button', { name: 'Save contact' }).click();
		const form = page.getByRole('form', { name: 'Add contact' });
		await expect(form.getByRole('textbox', { name: 'Work' })).toHaveValue(extNumber);
		await expect(form.getByRole('textbox', { name: 'Company' })).toHaveValue('');
		await form.getByRole('textbox', { name: 'Company' }).fill('Nordlicht Backhaus');
		const created = page.waitForResponse(
			(r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/phonebook'
		);
		await form.getByRole('button', { name: 'Add contact' }).click();
		const entry = (await (await created).json()) as { data?: { id?: string } };
		await expect(person.getByRole('heading', { level: 2, name: 'Nordlicht Backhaus' })).toBeVisible();
		await expect(external.locator('strong')).toContainText('Nordlicht Backhaus');
		await expect(person.getByRole('button', { name: 'Save contact' })).toHaveCount(0);
		await expect(person.getByRole('button', { name: 'Edit' })).toBeVisible();
		await expectNoAxeViolations(page);

		// Met again, the phonebook names the number
		await openCaller(page, '/phone/recent');
		await external.click();
		await expect(person.getByRole('heading', { level: 2, name: 'Nordlicht Backhaus' })).toBeVisible();

		// Clean up the created personal phonebook entry so repeated runs start unknown
		if (entry.data?.id) {
			const del = await page.request.delete(`/api/phonebook/${encodeURIComponent(entry.data.id)}`, {
				headers: { 'X-CSRF-Token': await csrfOf(page.request) }
			});
			expect(del.ok()).toBe(true);
		}
	});

	test('another call beside an emergency call asks first, rings on until then, and never puts it on hold', async ({
		page
	}) => {
		await openDemo(page, 'idle');
		type Line = {
			neopbxDemo: { play(s: string, p: unknown): Promise<void> };
			neopbxWebCaller: {
				phone: { call(n: string): Promise<string> };
				snapshot: { calls: { remote: { number: string }; state: string }[] };
			};
		};
		const states = () =>
			page.evaluate(() =>
				(window as unknown as Line).neopbxWebCaller.snapshot.calls
					.filter((c) => c.state !== 'ended')
					.map((c) => (c.remote.number === '112' ? '112 ' : 'other ') + c.state)
			);
		await page.evaluate(() => (window as unknown as Line).neopbxWebCaller.phone.call('112'));
		// The demo line dials, rings and answers first
		await expect.poll(states, { timeout: 20_000 }).toEqual(['112 active']);
		await page.evaluate(() => {
			const w = window as unknown as Line;
			return w.neopbxDemo.play('incoming', w.neopbxWebCaller.phone);
		});
		const answer = page
			.getByRole('group', { name: 'Second call' })
			.getByRole('button', { name: 'Answer', exact: true });
		const question = page.getByRole('alertdialog', { name: 'Emergency call' });
		const stay = question.getByRole('button', { name: 'Stay in the emergency call' });
		const take = question.getByRole('button', { name: 'Take the other call' });
		// Enter and Escape both stay, and Escape does not decline the call
		for (const k of ['Enter', 'Escape']) {
			await answer.click();
			await expect(stay).toBeFocused();
			if (k === 'Enter') {
				await expectNoAxeViolations(page);
				// Nothing lies over the emergency call's Hang up
				await page.getByRole('button', { name: 'Hang up' }).click({ trial: true });
			}
			await page.keyboard.press(k);
			await expect(question).toHaveCount(0);
			expect(await states()).toEqual(['112 active', 'other ringing_in']);
		}
		await answer.click();
		await take.click();
		await expect.poll(states).toEqual(['112 active', 'other active']);
		// The emergency call keeps the bar with its Mute and Hang up; the other one has its own under it
		const bar = page.getByRole('region', { name: 'Call with 112' });
		const row = page.getByRole('group', { name: 'Call with Nordlicht Bäckerei' });
		await row.getByRole('button', { name: 'Mute' }).click();
		await expect(row.getByRole('button', { name: 'Mute' })).toHaveAttribute('aria-pressed', 'true');
		await expect(bar.getByRole('button', { name: 'Mute' })).toHaveAttribute('aria-pressed', 'false');
		await expectNoAxeViolations(page);
		await row.getByRole('button', { name: 'Hold' }).click();
		await expect.poll(states).toEqual(['112 active', 'other held']);
		// They said yes to it already
		await row.getByRole('button', { name: 'Resume' }).click();
		await expect.poll(states).toEqual(['112 active', 'other active']);
		await expect(question).toHaveCount(0);
		await row.getByRole('button', { name: 'Hold' }).click();
		// Its own Hold is one click
		await bar.getByRole('button', { name: 'Hold', exact: true }).click();
		await expect.poll(states).toEqual(['112 held', 'other held']);
		await expect(question).toHaveCount(0);
		await bar.getByRole('button', { name: 'Resume' }).click();
		await expect.poll(states).toEqual(['112 active', 'other held']);
		await row.getByRole('button', { name: 'Hang up' }).click();
		await expect.poll(states).toEqual(['112 active']);
		expect((await demoSessions(page))?.[0]?.did.filter((d) => d === 'hold')).toHaveLength(1);
	});

	test('incoming call offers Send to voicemail and Reply with a message', async ({ page }) => {
		// Reply with a message: preset + custom reply + Send and decline
		await openDemo(page, 'incoming');
		const incoming = page.locator('.np-incoming');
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
		await page.locator('.np-incoming').getByRole('button', { name: 'Send to voicemail' }).click();
		await expect(page.getByText('Sent to voicemail.')).toBeVisible();
		await expect(page.locator('.np-incoming')).toHaveCount(0);
		expect((await demoSessions(page))?.[0]?.did).toContain('voicemail');
	});

	test('chat: the conversations, the open one beside them, and the page of whoever is on the other side', async ({
		page
	}) => {
		await openCaller(page, '/phone/chat');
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
		const thread = page.getByRole('region', { name: 'Ben Schulz', exact: true });
		await expect(thread.getByRole('heading', { level: 2, name: 'Ben Schulz', exact: true })).toBeVisible();
		await expect(thread.getByRole('button', { name: 'Call Ben Schulz' })).toBeVisible();
		await expect(thread.getByRole('list', { name: 'Messages with Ben Schulz' })).toBeVisible();
		const field = thread.getByRole('textbox', { name: 'Message to Ben Schulz' });
		await field.fill('Half a sentence');
		await expectNoAxeViolations(page);
		// A long thread scrolls, and the scrolling part must be reachable by
		// keyboard (#810): make it short so it overflows every time
		const messages = thread.getByRole('region', { name: 'Messages with Ben Schulz' });
		await page.addStyleTag({ content: '.np-chat-thread .scroll { max-height: 96px; }' });
		await expect.poll(() => messages.evaluate((e) => e.scrollHeight > e.clientHeight)).toBe(true);
		await messages.focus();
		await expect(messages).toBeFocused();
		await expectNoAxeViolations(page);

		// The name opens the person over the chat, which keeps what was typed
		await thread.getByRole('button', { name: 'Ben Schulz', exact: true }).click();
		await expect(
			page.getByRole('article').getByRole('heading', { level: 2, name: 'Ben Schulz' })
		).toBeVisible();
		await list
			.getByRole('button', { name: /^(\d+ )?Ben Schulz\b/ })
			.first()
			.click();
		await expect(field).toHaveValue('Half a sentence');

		await page.getByRole('button', { name: 'New conversation' }).click();
		const newSheet = dialog(page, 'New conversation');
		await expect(newSheet).toBeVisible();
		await expectNoAxeViolations(page);
		await newSheet.getByRole('button', { name: 'Cancel' }).click();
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
		// The menu shows the active system's name, which opens the list of them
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
		await page.getByRole('link', { name: 'Devices' }).click();
		await expect(page.getByRole('radio', { name: /Nordlicht/ })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Manage phone systems' })).toBeVisible();
		await expectNoAxeViolations(page);
	});
});

test.describe('in dark, in German and in Arabic', () => {
	test.use({ viewport: DESKTOP });

	test('the calls, a person and a call pass axe in dark', async ({ page }) => {
		await page.emulateMedia({ colorScheme: 'dark' });
		await openCaller(page, '/phone');
		await page.locator('.np-row').first().click();
		await expect(page.getByRole('article')).toBeVisible();
		await expectNoAxeViolations(page);
		await openDemo(page, 'two');
		await expect(page.getByRole('button', { name: 'Swap', exact: true })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('German says du and the numbers are written one way', async ({ page, context, baseURL }) => {
		await context.addCookies([{ name: 'neopbx_lang', value: 'de', url: baseURL! }]);
		await openCaller(page, '/phone');
		await expect(page.getByRole('combobox', { name: 'Name oder Nummer' })).toBeVisible();
		await expect(
			page.getByRole('navigation', { name: 'Bereiche' }).getByRole('link', { name: /^Anrufe/ })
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

interface Row {
	name: string;
	/** What Call dials there, as digits */
	number: string;
	marked: boolean;
}

/** The rows under the field */
async function rowsUnder(page: Page): Promise<Row[]> {
	return page
		.getByRole('grid', { name: 'Search results' })
		.getByRole('row')
		.evaluateAll((rows) =>
			rows.map((r) => ({
				name: r.querySelector('strong')?.textContent?.trim() ?? '',
				number: (
					/[+\d][\d ]+$/.exec(r.querySelector('.copy > span')?.textContent?.trim() ?? '')?.[0] ?? ''
				).replace(/\D/g, ''),
				marked: !!r.querySelector('[aria-selected="true"]')
			}))
		);
}

/** The numbers called so far, as digits */
const called = (page: Page) =>
	page.evaluate(() =>
		(window as unknown as { neopbxDemo: { ua(): { sessions: { remote: { number: string } }[] } } }).neopbxDemo
			.ua()
			.sessions.map((s) => s.remote.number.replace(/\D/g, ''))
	);

/** Finds people for the words, or the favourites for none */
async function findPeople(page: Page, words: string): Promise<Row[]> {
	const box = page.getByRole('combobox', { name: 'Name or number' });
	await box.click();
	if (words) {
		// The phonebooks answer after the colleagues, and sort among them
		const books = page.waitForResponse(/\/api\/phonebook\?/);
		await box.fill(words);
		await books;
	}
	await expect.poll(async () => (await rowsUnder(page)).length).toBeGreaterThan(2);
	return rowsUnder(page);
}

/** Marks the third one with the arrow keys */
async function markThird(page: Page, words: string): Promise<Row> {
	await findPeople(page, words);
	for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowDown');
	const rows = await rowsUnder(page);
	expect(rows.map((r) => r.marked)).toEqual(rows.map((_, i) => i === 2));
	expect(rows[2]!.number).toMatch(/^\d{3,}$/);
	expect(rows[2]!.number).not.toBe(rows[0]!.number);
	return rows[2]!;
}

const callButton = (page: Page) => page.getByRole('search').getByRole('button', { name: /^Call( |$)/ });

test.describe('Call calls the marked person', () => {
	test.use({ role: 'owner', viewport: DESKTOP });

	const ways: [string, (page: Page) => Promise<void>][] = [
		['a click on Call', (page) => callButton(page).click()],
		[
			'the Tab key and Enter on Call',
			async (page) => {
				const focused = () => callButton(page).evaluate((b) => b === document.activeElement);
				for (let i = 0; i < 4 && !(await focused()); i++) await page.keyboard.press('Tab');
				await expect(callButton(page)).toBeFocused();
				await page.keyboard.press('Enter');
			}
		],
		[
			'the arrow to its Call and Enter',
			async (page) => {
				await page.keyboard.press('ArrowRight');
				await page.keyboard.press('Enter');
			}
		],
		['Ctrl+Enter', (page) => page.keyboard.press('Control+Enter')]
	];
	// The favourites stand there without a word, and go the same way
	for (const words of ['an', ''])
		for (const [how, call] of words ? ways : ways.slice(0, 1))
			test(`${words ? 'found by name' : 'a favourite with an empty field'}: ${how}`, async ({ page }) => {
				await openDemo(page, 'idle');
				const { number } = await markThird(page, words);
				await call(page);
				await expect.poll(() => called(page)).toEqual([number]);
			});

	test('Enter opens the marked person, a click opens or calls the one it is on', async ({ page }) => {
		await openDemo(page, 'idle');
		const marked = await markThird(page, 'an');
		await page.keyboard.press('Enter');
		await expect(page.getByRole('heading', { level: 2, name: marked.name })).toBeVisible();
		const row = page.getByRole('grid', { name: 'Search results' }).getByRole('row').nth(1);
		const [, opened] = await findPeople(page, 'an');
		await row.getByRole('gridcell').first().click();
		await expect(page.getByRole('heading', { level: 2, name: opened!.name })).toBeVisible();
		expect(await called(page)).toEqual([]);
		const [, wanted] = await findPeople(page, 'an');
		await row.getByRole('gridcell').last().click();
		await expect.poll(() => called(page)).toEqual([wanted!.number]);
	});

	test('whoever types again while a person still opens keeps the field and its results (#3548)', async ({
		page
	}) => {
		await openDemo(page, 'idle');
		const [, opened] = await findPeople(page, 'an');
		// The page of the person comes only once somebody typed again
		let arrives = () => {};
		const typed = new Promise<void>((r) => (arrives = r));
		await page.route(/\/immutable\/.*\.js$/, async (route) => {
			await typed;
			await route.continue();
		});
		const results = page.getByRole('grid', { name: 'Search results' });
		await results.getByRole('row').nth(1).getByRole('gridcell').first().click();
		const field = page.getByRole('combobox', { name: 'Name or number' });
		await field.click();
		await field.fill('b');
		arrives();
		await expect(page.getByRole('heading', { level: 2, name: opened!.name })).toBeVisible();
		await page.keyboard.type('e');
		await expect(field).toHaveValue('be');
		await expect(field).toBeFocused();
		await expect(results).toBeVisible();

		// Whoever only opens somebody hears the new page's heading
		await field.fill('an');
		await page.keyboard.press('Enter');
		await expect(field).not.toBeFocused();
		await page.getByRole('link', { name: 'Calls', exact: true }).first().click();
		await expect(page.locator('h1')).toBeFocused();
	});

	test('nobody stays marked once the field is cleared or the dial pad opens', async ({ page }) => {
		await openDemo(page, 'idle');
		await markThird(page, 'an');
		await page.getByRole('button', { name: 'Clear search' }).click();
		expect((await rowsUnder(page)).some((r) => r.marked)).toBe(false);
		await expect(callButton(page)).toBeDisabled();
		await markThird(page, '');
		await page.getByRole('button', { name: 'Dial pad' }).click();
		await expect(page.locator('.np-call-button.inline')).toBeDisabled();
	});

	test('a digit typed on Call begins a number and calls nobody marked before', async ({ page }) => {
		await openDemo(page, 'idle');
		await markThird(page, '');
		await callButton(page).focus();
		await page.keyboard.type('203');
		await page.keyboard.press('Enter');
		await expect.poll(() => called(page)).toEqual(['203']);
	});

	test('on a phone the keys call the marked person, and a tap the one it is on', async ({ page }) => {
		await page.setViewportSize(PHONE);
		await openDemo(page, 'idle');
		await page
			.getByRole('navigation', { name: 'Sections' })
			.getByRole('link', { name: /^People/ })
			.click();
		const { number } = await markThird(page, 'an');
		await page.keyboard.press('Control+Enter');
		await expect.poll(() => called(page)).toEqual([number]);
		await page.getByRole('button', { name: 'Hang up' }).click();
		await page
			.getByRole('navigation', { name: 'Sections' })
			.getByRole('link', { name: /^People/ })
			.click();
		const [, wanted] = await findPeople(page, 'an');
		await page
			.getByRole('grid', { name: 'Search results' })
			.getByRole('row')
			.nth(1)
			.getByRole('gridcell')
			.last()
			.click();
		await expect.poll(() => called(page)).toEqual([number, wanted!.number]);
	});
});
