/**
 * The web caller between the console's pages, in Chromium and Firefox
 * against a seeded server (.github/test-stack/up.sh):
 * - as a plain user (Phone only), a floor supervisor (Phone + Supervisor)
 *   and the owner (Phone + Supervisor + Admin),
 * - at desktop width (1440x900) and at phone width (390x844),
 * - opening /phone from a clean first run, passing the audio check with Skip,
 *   waiting until the calls draw, opening the settings and every personal
 *   page under /phone, and going to Supervisor and Admin from the caller's
 *   menu and back to Phone from the console's rail,
 * - wrapping console.error so Error values print their message and stack,
 *   and failing on any page error or console error (#792).
 */
import type { Page } from '@playwright/test';
import { test, expect, SW_INTERCEPT_FAILED } from '../fixtures.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { csrfOf, keptSession, signInApi, uniqueName, write } from '../stack.ts';
import { areaWords, areaRail } from './frame.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// Each test walks 17 full navigations across the caller, 10 personal pages and the rail
test.setTimeout(90_000);
// Without Asterisk the softphone's SIP socket is refused; an account without a
// personal meeting room yet gets 404 from GET /api/meetings/personal
test.use({
	allowProblems:
		/\/ws\/sip|WebSocket connection|http 404: GET .*\/api\/meetings\/personal$|Failed to load resource:.*404/
});

const DESKTOP = { width: 1440, height: 900 };
const PHONE = { width: 390, height: 844 };

const PERSONAL_PAGES: readonly { label: string; path: string; heading: string | RegExp }[] = [
	{ label: 'Chat', path: '/phone/chat/manage', heading: 'Chat' },
	{ label: 'Meetings', path: '/phone/meetings', heading: 'Meetings' },
	{ label: 'My queues', path: '/phone/queues', heading: 'My queues' },
	{ label: 'Status and forwarding', path: '/phone/status', heading: 'Status and forwarding' },
	{ label: 'Voicemail settings', path: '/phone/voicemail/manage', heading: 'Voicemail settings' },
	{ label: 'Recordings', path: '/phone/recordings', heading: 'Recordings' },
	{ label: 'Transcripts', path: '/phone/transcripts', heading: 'Transcripts' },
	{ label: 'Call log', path: '/phone/calls', heading: 'Call log' },
	{ label: 'Click to call', path: '/phone/click-to-call', heading: 'Click to call' }
];

const SIP_NOISE = /\/ws\/sip|WebSocket connection|Failed to load resource:.*404/;
const ABORTED_FONT = /downloadable font: download failed .*status=2152398850\b/;

/**
 * Wraps console.error before any script runs so an Error argument prints its
 * message and stack (such as Svelte's client runtime errors in Firefox),
 * collects console errors and page errors, and records any web-caller device
 * id created during the test so cleanup leaves the shared account tidy;
 * devices the account had before the test stay.
 */
async function trackBrowserState(page: Page) {
	const errors: string[] = [];
	const createdDeviceIds = new Set<string>();
	// Devices the account had before: the first credentials request of a new
	// client may take over the seeded web device, which holds the person's
	// favourites, so cleanup must leave those alone
	const before = await page.request
		.get('/api/me/devices?limit=500')
		.then(async (r) => ((await r.json()) as { data?: { items?: { id: string }[] } }).data?.items ?? [])
		.then((items) => new Set(items.map((d) => d.id)))
		.catch(() => new Set<string>());

	await page.addInitScript(() => {
		const orig = console.error.bind(console);
		console.error = (...args: unknown[]) => {
			orig(
				...args.map((a) =>
					a instanceof Error ? `${a.name}: ${a.message}${a.stack ? `\n${a.stack}` : ''}` : a
				)
			);
		};
	});

	page.on('console', (m) => {
		if (m.type() !== 'error') return;
		const text = m.text();
		// The problems fixture holds a service worker's failure against the aborted requests
		if (SIP_NOISE.test(text) || ABORTED_FONT.test(text) || SW_INTERCEPT_FAILED.test(text)) return;
		errors.push(`console.error: ${text}`);
	});
	page.on('pageerror', (e) => {
		errors.push(`pageerror: ${e.name}: ${e.message}${e.stack ? `\n${e.stack}` : ''}`);
	});
	page.on('response', async (r) => {
		if (r.request().method() !== 'POST' || !r.url().endsWith('/api/webcaller/credentials') || !r.ok()) return;
		const body = (await r.json().catch(() => null)) as { data?: { device_id?: string } } | null;
		if (body?.data?.device_id) createdDeviceIds.add(body.data.device_id);
	});

	return {
		errors,
		async cleanupDevices() {
			if (page.isClosed()) return;
			await page.goto('about:blank').catch(() => undefined);
			if (createdDeviceIds.size === 0) return;
			const csrf = await csrfOf(page.request);
			for (const id of createdDeviceIds) {
				if (before.has(id)) continue;
				await page.request
					.delete(`/api/me/devices/${id}`, {
						headers: csrf ? { 'X-CSRF-Token': csrf } : undefined
					})
					.catch(() => undefined);
			}
		}
	};
}

async function expectNoErrorScreen(page: Page) {
	await expect(page.getByText(/Something went wrong on the server|The console could not start/)).toHaveCount(
		0
	);
}

const NAV_TIMEOUT = { timeout: 15_000 };
let pendingCleanup: (() => Promise<void>) | null = null;

test.afterEach(async () => {
	const fn = pendingCleanup;
	pendingCleanup = null;
	if (fn) await fn();
});

async function runCallerShellFlow(
	page: Page,
	opts: { mobile: boolean; areas: readonly ('Phone' | 'Supervisor' | 'Admin')[] }
) {
	const tracked = await trackBrowserState(page);
	pendingCleanup = tracked.cleanupDevices;
	await page.goto(`${UI}/phone`);
	await expectNoErrorScreen(page);

	// First run: audio setup mounts speaker/microphone DeviceSelect lists, then Start exits it
	await expect(page.getByRole('heading', { level: 1, name: 'Test your audio' })).toBeVisible(NAV_TIMEOUT);
	await page.getByRole('button', { name: 'Start' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Test your audio' })).toHaveCount(0);
	await expectNoErrorScreen(page);

	// Wait until the calls draw
	const menu = page.getByRole('navigation', { name: 'Sections' });
	if (opts.mobile) {
		await expect(page.getByRole('heading', { level: 1, name: 'Keypad' })).toBeAttached();
		await menu.getByRole('link', { name: /^Calls/ }).click();
		await expect(page).toHaveURL(/\/phone\/recent$/, NAV_TIMEOUT);
	} else {
		await expect(menu.getByRole('link', { name: /^Calls/ })).toHaveAttribute('aria-current', 'page');
	}
	await expect(page.getByRole('heading', { level: 1, name: 'Calls' })).toBeAttached();
	await expect(page.locator('.np-row').first().or(page.getByText('No calls yet'))).toBeVisible(NAV_TIMEOUT);

	// One menu: no rail and no second bar, and Supervisor and Admin only with the right to them
	await expect(areaRail(page)).toHaveCount(0);
	await expect(page.locator('nav.phone-bottom-rail')).toHaveCount(0);
	const more = page.locator('[data-sheet="more"]');
	const others = ['Supervisor', 'Admin'] as const;
	if (opts.mobile) await page.locator('.np-tabbar').getByRole('button', { name: /^More/ }).click();
	for (const area of others) {
		const entry = opts.mobile
			? more.getByRole('button', { name: area, exact: true })
			: menu.getByRole('link', { name: area });
		await expect(entry).toHaveCount(opts.areas.includes(area) ? 1 : 0);
	}

	// The settings, and back to the calls
	if (opts.mobile) await more.getByRole('button', { name: 'Settings' }).click();
	else await menu.getByRole('link', { name: 'Settings' }).click();
	await expect(page).toHaveURL(/\/phone\/settings$/, NAV_TIMEOUT);
	await expectNoErrorScreen(page);
	await menu.getByRole('link', { name: /^Calls/ }).click();
	await expect(page).toHaveURL(/\/phone\/recent$/, NAV_TIMEOUT);

	// The personal pages stand with the lists they belong to
	const morePages = page
		.getByRole('button', { name: 'More', exact: true })
		.and(page.locator('[aria-haspopup="menu"]'));
	await morePages.click();
	const pages = page.getByRole('menu', { name: 'More' });
	for (const label of ['Call log', 'Recordings', 'Transcripts', 'My queues'])
		await expect(pages.getByRole('menuitem', { name: label, exact: true })).toBeVisible();
	await page.keyboard.press('Escape');
	await menu.getByRole('link', { name: /^Chat/ }).click();
	// The page before has a More of its own
	await expect(page.getByRole('heading', { level: 1, name: 'Chat' })).toBeAttached();
	await morePages.click();
	await expect(pages.getByRole('menuitem', { name: 'Meetings', exact: true })).toBeVisible();

	// Enter the first personal page from there, then visit every remaining one
	const [first, ...rest] = PERSONAL_PAGES;
	await pages.getByRole('menuitem', { name: first!.label, exact: true }).click();
	await expect(page).toHaveURL(new RegExp(`${first!.path}$`), NAV_TIMEOUT);
	await expect(page.getByRole('heading', { level: 1, name: first!.heading })).toBeVisible(NAV_TIMEOUT);
	await expectNoErrorScreen(page);

	for (const item of rest) {
		if (opts.mobile) {
			await page.getByRole('button', { name: /Open menu/ }).click();
			const sheet = page.getByRole('dialog', { name: 'Phone' });
			await expect(sheet).toBeVisible();
			await sheet.getByRole('link', { name: item.label, exact: true }).click();
		} else {
			await page
				.getByRole('navigation', { name: 'Phone', exact: true })
				.getByRole('link', { name: item.label, exact: true })
				.click();
		}
		await expect(page).toHaveURL(new RegExp(`${item.path}$`), NAV_TIMEOUT);
		await expect(page.getByRole('heading', { level: 1, name: item.heading })).toBeVisible(NAV_TIMEOUT);
		await expectNoErrorScreen(page);
	}

	// Return from personal pages to /phone
	if (opts.mobile) {
		await page.getByRole('button', { name: /Open menu/ }).click();
		await page
			.getByRole('dialog', { name: 'Phone' })
			.getByRole('link', { name: 'Phone', exact: true })
			.click();
	} else {
		await page
			.getByRole('navigation', { name: 'Phone', exact: true })
			.getByRole('link', { name: 'Phone', exact: true })
			.click();
	}
	await expect(page).toHaveURL(/\/phone$/, NAV_TIMEOUT);
	await expect(page.locator('.np-app')).toBeVisible(NAV_TIMEOUT);

	// To Supervisor and Admin from the caller's menu, and back to Phone from the console's rail
	const railOf = () => (opts.mobile ? page.locator('nav.phone-bottom-rail') : areaRail(page));
	for (const [area, url, heading] of [
		['Supervisor', /\/supervisor\/live$/, 'Live'],
		['Admin', /\/admin$/, 'Home']
	] as const) {
		if (!opts.areas.includes(area)) continue;
		if (opts.mobile) {
			await page.locator('.np-tabbar').getByRole('button', { name: /^More/ }).click();
			await more.getByRole('button', { name: area, exact: true }).click();
		} else await menu.getByRole('link', { name: area }).click();
		await expect(page).toHaveURL(url, NAV_TIMEOUT);
		await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible(NAV_TIMEOUT);
		await expectNoErrorScreen(page);
		await expect(areaWords(railOf())).toHaveText([...opts.areas]);
		await railOf().getByRole('link', { name: 'Phone', exact: true }).click();
		await expect(page).toHaveURL(/\/phone$/, NAV_TIMEOUT);
		await expect(page.locator('.np-app')).toBeVisible(NAV_TIMEOUT);
		await expectNoErrorScreen(page);
	}

	expect(tracked.errors).toEqual([]);
}

test.describe('plain user caller and personal pages', () => {
	test.use({ role: 'user' });

	test('desktop (1440x900)', async ({ page }) => {
		await page.setViewportSize(DESKTOP);
		await runCallerShellFlow(page, { mobile: false, areas: ['Phone'] });
	});

	test('phone width (390x844)', async ({ page }) => {
		await page.setViewportSize(PHONE);
		await runCallerShellFlow(page, { mobile: true, areas: ['Phone'] });
	});
});

test.describe('supervisor caller, personal pages and rail switch', () => {
	test.describe.configure({ mode: 'serial' });
	test.use({ role: 'anonymous' });

	let ownerSession: Awaited<ReturnType<typeof keptSession>> | null = null;
	let supCookies: Awaited<
		ReturnType<Awaited<ReturnType<typeof signInApi>>['ctx']['storageState']>
	>['cookies'] = [];
	let roleKey = '';
	let userId = '';
	let extId = '';

	test.beforeAll(async ({ baseURL }, workerInfo) => {
		const owner = await keptSession(baseURL!, authFile('owner'));
		ownerSession = owner;
		const depts = (
			(await (await owner.ctx.get('/api/departments?limit=100')).json()) as {
				data: { items: { id: string; name: string }[] };
			}
		).data.items;
		const support = depts.find((d) => d.name === 'Support');
		expect(support).toBeTruthy();

		const extNum = workerInfo.project.name === 'firefox' ? '386' : '385';
		const existing = (
			(await (await owner.ctx.get(`/api/extensions?q=${extNum}&limit=50`)).json()) as {
				data: { items: { id: string; number: string }[] };
			}
		).data.items;
		for (const x of existing) {
			if (x.number === extNum) await write(owner, 'DELETE', `/api/extensions/${x.id}`).catch(() => undefined);
		}

		roleKey = uniqueName('caller_sup').replace(/-/g, '_');
		const username = uniqueName('caller_sup_u');
		await write(owner, 'POST', '/api/roles', {
			key: roleKey,
			name: 'Caller floor supervisor',
			base_role: 'user',
			permissions: [
				'call.view',
				'queue.view',
				'presence.view',
				'recording.view',
				'report.view',
				'fax.view',
				'parking.view'
			]
		});
		const created = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
			username,
			first_name: 'Nora',
			last_name: 'Supervisor',
			email: `${username}@fernhill.example`,
			password: e2ePassword(),
			department_id: support!.id,
			role: roleKey
		});
		userId = created.user.id;
		const ext = await write<{ id: string }>(owner, 'POST', '/api/extensions', {
			number: extNum,
			name: 'Nora Supervisor',
			department_id: support!.id,
			account_id: userId
		});
		extId = ext.id;

		const sup = await signInApi(baseURL!, username, e2ePassword());
		supCookies = (await sup.ctx.storageState()).cookies;
		await sup.ctx.dispose();
	});

	test.afterAll(async () => {
		if (!ownerSession) return;
		if (extId) await write(ownerSession, 'DELETE', `/api/extensions/${extId}`).catch(() => undefined);
		if (userId) await write(ownerSession, 'DELETE', `/api/users/${userId}`).catch(() => undefined);
		if (roleKey) await write(ownerSession, 'DELETE', `/api/roles/${roleKey}`).catch(() => undefined);
		await ownerSession.ctx.dispose();
		ownerSession = null;
	});

	test('desktop (1440x900)', async ({ page, context }) => {
		await page.setViewportSize(DESKTOP);
		await context.addCookies(supCookies);
		await runCallerShellFlow(page, { mobile: false, areas: ['Phone', 'Supervisor'] });
	});

	test('phone width (390x844)', async ({ page, context }) => {
		await page.setViewportSize(PHONE);
		await context.addCookies(supCookies);
		await runCallerShellFlow(page, { mobile: true, areas: ['Phone', 'Supervisor'] });
	});
});

test.describe('owner caller, personal pages and rail switch', () => {
	test.use({ role: 'owner' });

	test('desktop (1440x900)', async ({ page }) => {
		await page.setViewportSize(DESKTOP);
		await runCallerShellFlow(page, { mobile: false, areas: ['Phone', 'Supervisor', 'Admin'] });
	});

	test('phone width (390x844)', async ({ page }) => {
		await page.setViewportSize(PHONE);
		await runCallerShellFlow(page, { mobile: true, areas: ['Phone', 'Supervisor', 'Admin'] });
	});
});
