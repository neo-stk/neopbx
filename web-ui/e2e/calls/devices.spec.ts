import { expect, test, type Browser, type Page, type Route } from '@playwright/test';
import { expectNoAxeViolations } from '../fixtures.ts';
import {
	BROWSER_TONE,
	browserHearsOnly,
	deviceState,
	expectCallState,
	logConsole,
	newestCallId,
	phone,
	serveAdasProfile,
	signIn,
	waitIdle,
	CONTROL
} from './harness.ts';

/**
 * A person's devices (docs/own-devices.md) with the web caller in Chromium
 * against NeoPBX's Asterisk and call engine: Ada (201) in two browsers,
 * each its own device, both ring; the one that answers takes the call and
 * the other stops as answered elsewhere, so it shows no missed call; a
 * decline in one declines in both; and Move this call on the call screen
 * moves the browser's call to Ada's desk phone (a2) with audio both ways.
 *
 * The move goes through the engine of the Go harness: the console there
 * has no link to Asterisk and no store of Ada's devices, so the page's
 * own calls and devices are answered here and the move request is passed
 * to the harness's control API, which calls the engine as the server's
 * route does.
 */

const SECOND_CLIENT = process.env.CALLS_SECOND_CLIENT ?? 'second-browser-000001';

test.beforeEach(async ({ page }) => {
	logConsole(page);
	await waitIdle();
	await signIn(page);
});

test.afterEach(async () => {
	await fetch(`${CONTROL}/phones/a2/unregister`, { method: 'POST' }).catch(() => undefined);
	await waitIdle();
});

/** A second browser of Ada's: its own context and client id. */
async function secondBrowser(browser: Browser): Promise<Page> {
	const ctx = await browser.newContext({
		baseURL: process.env.CALLS_URL ?? 'https://localhost:3376',
		ignoreHTTPSErrors: true,
		permissions: ['microphone'],
		viewport: { width: 1280, height: 900 }
	});
	await ctx.addInitScript((id) => {
		window.localStorage.setItem('neopbx_client_id', id);
		window.localStorage.setItem('neopbx_caller_first_run', 'done');
	}, SECOND_CLIENT);
	const page = await ctx.newPage();
	logConsole(page, 'second');
	await signIn(page);
	return page;
}

/** Opens the app in a page and waits until its device is online in Asterisk. */
async function openApp(page: Page, device: string): Promise<void> {
	await serveAdasProfile(page);
	await page.addInitScript(() => window.localStorage.setItem('neopbx_caller_first_run', 'done'));
	await page.goto('/phone');
	await expect
		.poll(
			() =>
				page.evaluate(() => {
					const w = window as unknown as {
						neopbxWebCaller?: { snapshot: { registration: string; device_id: string | null } };
					};
					const s = w.neopbxWebCaller?.snapshot;
					return s ? `${s.registration} ${s.device_id}` : 'none';
				}),
			{ timeout: 30_000, message: 'the app registers' }
		)
		.toBe(`registered ${device}`);
	await expect
		.poll(() => deviceState(device), { timeout: 20_000, message: `${device} is online` })
		.toBe('online');
}

/** How a call of a page ended. */
function endOf(page: Page, id: string): Promise<string | null> {
	return page.evaluate((cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { snapshot: { calls: { id: string; end: string | null }[] } };
		};
		return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === cid)?.end ?? null;
	}, id);
}

test('two browsers of one person ring together; the other stops as answered elsewhere', async ({
	page,
	browser
}) => {
	const second = await secondBrowser(browser);
	await openApp(page, '7001');
	await openApp(second, 'web2');
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	const id1 = await newestCallId(page);
	const id2 = await newestCallId(second);
	await expectCallState(page, id1, 'ringing_in');
	await expectCallState(second, id2, 'ringing_in');
	await out.do('wait-ringing');
	await page.getByRole('button', { name: 'Answer' }).click();
	await out.do('wait-answered');
	await expectCallState(page, id1, 'active');
	await expectCallState(second, id2, 'ended');
	await expect.poll(() => endOf(second, id2)).toBe('answered_elsewhere');
	await browserHearsOnly(page, id1, benTone);
	await out.do('hears-only', { hz: BROWSER_TONE });
	await out.do('hangup');
	await expectCallState(page, id1, 'ended');
	await second.context().close();
});

test('declining in one browser declines in both', async ({ page, browser }) => {
	const second = await secondBrowser(browser);
	await openApp(page, '7001');
	await openApp(second, 'web2');
	const out = await phone('b1').dial('201');
	const id1 = await newestCallId(page);
	const id2 = await newestCallId(second);
	await expectCallState(page, id1, 'ringing_in');
	await expectCallState(second, id2, 'ringing_in');
	await out.do('wait-ringing');
	await second.getByRole('button', { name: 'Decline' }).click();
	await out.do('wait-failed');
	await expectCallState(page, id1, 'ended');
	await expect.poll(() => endOf(page, id1)).toBe('answered_elsewhere');
	await second.context().close();
});

/** Answers the own devices and own calls routes the way the server would for Ada. */
async function serveOwnRoutes(page: Page): Promise<{ moves: unknown[] }> {
	const sent = { moves: [] as unknown[] };
	await serveAdasProfile(page, { move: true, webDeviceId: '7001' });
	await page.route('**/api/me/devices**', (route: Route) =>
		route.fulfill({
			json: {
				success: true,
				data: {
					items: [
						{
							id: '7001',
							name: 'Chrome on Linux',
							kind: 'web',
							client_kind: 'web',
							own: true,
							enabled: true,
							registered: true,
							last_seen_at: new Date().toISOString(),
							created_at: '2026-12-07T09:00:00.000Z'
						},
						{
							id: 'a2',
							name: 'Desk phone',
							kind: 'desk_phone',
							client_kind: '',
							own: false,
							enabled: true,
							registered: true,
							last_seen_at: null,
							created_at: '2026-12-07T09:00:00.000Z'
						}
					],
					total: 2,
					limit: 500,
					offset: 0
				}
			}
		})
	);
	await page.route('**/api/me/calls?**', async (route: Route) => {
		const engine = (await (await fetch(`${CONTROL}/own-calls/ada`)).json()) as {
			calls: { id: string; state: string; device_id: string }[];
		};
		const items = engine.calls.map((c) => ({
			id: c.id,
			state: c.state,
			direction: 'internal',
			device_id: c.device_id,
			device_name: c.device_id === 'a2' ? 'Desk phone' : 'Chrome on Linux',
			ringing_device_ids: [],
			remote: {
				extension_id: 'ben',
				extension: '202',
				name: 'Ben Kohl',
				device_id: 'b1',
				number: '202',
				trunk_id: ''
			},
			called: null,
			on_hold: false,
			emergency: false,
			help_line: false,
			movable: c.state === 'talking',
			move: null,
			started_at: new Date().toISOString(),
			answered_at: new Date().toISOString()
		}));
		await route.fulfill({
			json: { success: true, data: { items, total: items.length, limit: 500, offset: 0 } }
		});
	});
	await page.route(/\/api\/me\/calls\/[^/]+\/(move|take)$/, async (route: Route) => {
		const target = route.request().postDataJSON() as { device_id: string };
		const take = route.request().url().endsWith('/take');
		sent.moves.push(take ? { take: target.device_id } : target);
		const res = await fetch(`${CONTROL}/own-calls/ada/move`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ target: target.device_id, take })
		});
		const st = (await res.json()) as {
			call_id: string;
			from_device_id: string;
			to_device_id: string;
			state: string;
			take: boolean;
		};
		await route.fulfill({
			json: {
				success: true,
				data: {
					call_id: st.call_id,
					extension_id: 'ada',
					from_device_id: st.from_device_id,
					to_device_id: st.to_device_id,
					to_mobile: false,
					take: st.take,
					state: st.state,
					reason: '',
					started_at: new Date().toISOString(),
					ended_at: null
				}
			}
		});
	});
	return sent;
}

test("Move this call moves the browser's call to the desk phone with audio both ways", async ({ page }) => {
	const sent = await serveOwnRoutes(page);
	await openApp(page, '7001');
	const register = await fetch(`${CONTROL}/phones/a2/register`, { method: 'POST' });
	expect(register.ok, 'the desk phone registers').toBe(true);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	const desk = phone('a2');
	const ringingDesk = await desk.waitCall();
	await out.do('wait-ringing');
	await page.getByRole('button', { name: 'Answer' }).click();
	await out.do('wait-answered');
	await ringingDesk.do('wait-ended');
	const id = await newestCallId(page);
	await expectCallState(page, id, 'active');
	await browserHearsOnly(page, id, benTone);

	await page.getByRole('button', { name: 'Move this call' }).click();
	const sheet = page.getByRole('dialog', { name: 'Move this call' });
	await expect(sheet.getByRole('radio', { name: /Chrome on Linux/ })).toHaveAttribute(
		'aria-disabled',
		'true'
	);
	await expectNoAxeViolations(page);
	await sheet.getByRole('radio', { name: /Desk phone/ }).click();
	await sheet.getByRole('button', { name: 'Move this call' }).click();
	await expect(page.getByText('Ringing on Desk phone…')).toBeVisible();
	expect(sent.moves).toEqual([{ device_id: 'a2' }]);

	const moved = await desk.waitCall();
	expect(moved.from).toBe('202');
	await moved.do('answer');
	await expectCallState(page, id, 'ended');
	await expect.poll(() => endOf(page, id)).toBe('moved');
	await moved.do('hears-only', { hz: benTone });
	await out.do('hears-only', { hz: await desk.tone() });
	await out.do('hangup');
});

test('Take it here takes the call from the desk phone; the browser answers by itself', async ({ page }) => {
	const sent = await serveOwnRoutes(page);
	await openApp(page, '7001');
	const register = await fetch(`${CONTROL}/phones/a2/register`, { method: 'POST' });
	expect(register.ok, 'the desk phone registers').toBe(true);
	const ben = phone('b1');
	const benTone = await ben.tone();
	const out = await ben.dial('201');
	const desk = phone('a2');
	const onDesk = await desk.waitCall();
	// The browser rings too; the desk phone answers
	const ringing = await newestCallId(page);
	await expectCallState(page, ringing, 'ringing_in');
	await onDesk.do('answer');
	await out.do('wait-answered');
	await expectCallState(page, ringing, 'ended');
	await expect.poll(() => endOf(page, ringing)).toBe('answered_elsewhere');
	await onDesk.do('hears-only', { hz: benTone });

	// The page learns of the call on the desk phone and offers to take it
	await openApp(page, '7001');
	const banner = page.getByRole('group', { name: 'In a call on your Desk phone' });
	await expect(banner).toContainText('Ben Kohl', { timeout: 40_000 });
	await expectNoAxeViolations(page);
	await banner.getByRole('button', { name: 'Take it here' }).click();
	await expect(banner.getByRole('status')).toHaveText('Taking the call…');
	const taken = await newestCallId(page);
	await expectCallState(page, taken, 'active');
	expect(sent.moves).toEqual([{ take: '7001' }]);
	await onDesk.do('wait-ended');
	await browserHearsOnly(page, taken, benTone);
	await out.do('hears-only', { hz: BROWSER_TONE });
	await out.do('hangup');
	await expectCallState(page, taken, 'ended');
});
