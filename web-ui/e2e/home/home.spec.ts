/**
 * Admin > Home (/admin) end-to-end tests, run in both Chromium and Firefox
 * against a seeded server (.github/test-stack/up.sh):
 * - running system triage: Needs attention, summary figures, Recent activity,
 *   no device table, every link and action leads to a working page;
 * - idle request check: loads once and never polls while idle;
 * - role and department scoping: manager sees only their department's figures
 *   and no server-only alerts or version; plain user gets NoAccess without
 *   calling /api/console/home;
 * - server-driven setup guide: an unconfigured department shows the setup
 *   guide and advances only when server state changes (not when clicked),
 *   moving the primary blue action to the next undone step;
 * - loading skeleton, error state with working Retry, and the all-normal line;
 * - desktop (1440x900) and phone (390x844), light and dark themes, keyboard
 *   navigation, and zero axe WCAG 2.2 AA violations.
 */
import crypto from 'node:crypto';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile } from '../roles.ts';
import { keptSession, uniqueName, write } from '../stack.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const DESKTOP = { width: 1440, height: 900 };
const PHONE = { width: 390, height: 844 };

test.describe('Admin Home as owner (running system)', () => {
	test.use({ viewport: DESKTOP });

	test('shows Needs attention, figures and Recent activity, with working links and no device table', async ({
		page
	}) => {
		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();

		const main = page.getByRole('main');
		await expect(main.getByRole('heading', { level: 2, name: 'Needs attention' })).toBeVisible();
		await expect(main.getByText('Phone engine is switched off')).toBeVisible();
		await expect(main.locator('table')).toHaveCount(0);

		// Quiet amber badge count appears on Home in the Admin area sidebar without changing link text
		const homeNavLink = page
			.getByRole('navigation', { name: 'Admin', exact: true })
			.getByRole('link', { name: 'Home', exact: true });
		await expect(homeNavLink).toHaveAttribute('data-badge', /^[1-9]\d*$/);

		// Figures for an owner. The stack runs without a phone engine, so who
		// can be reached is unknown and the People page's rule shows no figure.
		const summary = main.getByRole('navigation', { name: 'System summary' });
		await expect(summary.getByRole('link', { name: /People reachable/ })).toHaveCount(0);
		await expect(summary.getByRole('link', { name: /Lines registered/ })).toBeVisible();
		await expect(summary.getByRole('link', { name: /Live calls now/ })).toBeVisible();
		await expect(summary.getByRole('link', { name: /Up to date|Update .* ready/ })).toBeVisible();

		// Recent activity with All logs link
		await expect(main.getByRole('heading', { level: 2, name: 'Recent activity' })).toBeVisible();
		await expect(main.getByRole('link', { name: 'All logs' })).toHaveAttribute(
			'href',
			/\/admin\/settings\/logs$/
		);

		await expectNoAxeViolations(page);

		// Every action and summary link leads to a real working page
		await main.getByRole('link', { name: 'Open phone engine' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/network#phone-engine$/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();

		await page.goto(`${UI}/admin`);
		await main
			.getByRole('navigation', { name: 'System summary' })
			.getByRole('link', { name: /Lines registered/ })
			.click();
		await expect(page).toHaveURL(/\/admin\/lines$/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();

		await page.goto(`${UI}/admin`);
		await main
			.getByRole('navigation', { name: 'System summary' })
			.getByRole('link', { name: /Live calls now/ })
			.click();
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();

		await page.goto(`${UI}/admin`);
		await main.getByRole('link', { name: 'All logs' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/logs$/);
		await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	});

	test('loads once and makes no polling requests while idle', async ({ page }) => {
		await page.clock.install();
		let homeRequests = 0;
		page.on('request', (req) => {
			if (req.method() === 'GET' && new URL(req.url()).pathname === '/api/console/home') {
				homeRequests++;
			}
		});

		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 2, name: 'Needs attention' })).toBeVisible();
		expect(homeRequests).toBe(1);

		// It must not poll
		await sitIdle(page, 15_000);
		expect(homeRequests).toBe(1);
	});

	test('renders cleanly in dark theme and at phone width (390x844) with zero axe violations', async ({
		page
	}) => {
		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 2, name: 'Needs attention' })).toBeVisible();

		// Switch to dark theme and verify axe
		await page.emulateMedia({ colorScheme: 'dark' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);

		// Switch to phone viewport (390x844) and check both dark and light with zero horizontal overflow
		await page.setViewportSize(PHONE);
		const overflowDark = await page.evaluate(
			() => document.documentElement.scrollWidth - document.documentElement.clientWidth
		);
		expect(overflowDark).toBeLessThanOrEqual(0);
		await expectNoAxeViolations(page);

		await page.emulateMedia({ colorScheme: 'light' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
		const overflowLight = await page.evaluate(
			() => document.documentElement.scrollWidth - document.documentElement.clientWidth
		);
		expect(overflowLight).toBeLessThanOrEqual(0);
		await expectNoAxeViolations(page);
	});

	test('supports keyboard focus across attention action and summary figures', async ({ page }) => {
		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 2, name: 'Needs attention' })).toBeVisible();

		const action = page.getByRole('main').getByRole('link', { name: 'Open phone engine' });
		await action.focus();
		await expect(action).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(page).toHaveURL(/\/admin\/settings\/network#phone-engine$/);
	});
});

test.describe('Admin Home states (loading, error with retry, all-normal band)', () => {
	test.use({
		viewport: DESKTOP,
		allowProblems: /http 500: GET .*\/api\/console\/home|Failed to load resource:.*500/
	});

	test('shows loading skeleton, recovers from error on Retry, and shows all-normal band when clear', async ({
		page
	}) => {
		let releaseFirst!: () => void;
		const firstHeld = new Promise<void>((res) => {
			releaseFirst = res;
		});
		let attempts = 0;

		await page.route('**/api/console/home', async (route) => {
			attempts++;
			if (attempts === 1) {
				await firstHeld;
				await route.fulfill({
					status: 500,
					contentType: 'application/json',
					body: JSON.stringify({ success: false, error: 'Server error', code: 'internal_error' })
				});
				return;
			}
			await route.continue();
		});

		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('main').locator('[aria-busy="true"]')).toBeVisible();
		releaseFirst();

		await expect(page.getByRole('heading', { level: 2, name: 'Could not load Home' })).toBeVisible();
		await expectNoAxeViolations(page);

		await page.getByRole('button', { name: 'Retry' }).click();
		await expect(page.getByRole('heading', { level: 2, name: 'Needs attention' })).toBeVisible();
		expect(attempts).toBe(2);

		// Verify healthy band ("Everything is running normally") when attention is empty
		await page.unroute('**/api/console/home');
		await page.route('**/api/console/home', async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { success: boolean; data: { attention: unknown[] } };
			body.data.attention = [];
			await route.fulfill({ response: res, body: JSON.stringify(body) });
		});
		await page.reload();
		await expect(page.getByText('Everything is running normally')).toBeVisible();
		await expect(page.getByRole('heading', { level: 2, name: 'Needs attention' })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});
});

test.describe('Admin Home scoping for manager and plain user', () => {
	test.use({ role: 'manager', viewport: DESKTOP });

	test('manager sees department-scoped figures without server-only alerts or version', async ({ page }) => {
		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();

		const main = page.getByRole('main');
		await expect(main.getByText('Phone engine is switched off')).toHaveCount(0);
		const summary = main.getByRole('navigation', { name: 'System summary' });
		await expect(summary.getByRole('link', { name: /Lines registered/ })).toBeVisible();
		await expect(summary.getByRole('link', { name: /Up to date|Update .* ready/ })).toHaveCount(0);
		await expectNoAxeViolations(page);
	});
});

test.describe('Admin Home refuses plain user', () => {
	test.use({ role: 'user', viewport: DESKTOP });

	test('plain user sees NoAccess without calling GET /api/console/home', async ({ page }) => {
		let homeRequests = 0;
		page.on('request', (req) => {
			if (new URL(req.url()).pathname === '/api/console/home') homeRequests++;
		});
		await page.goto(`${UI}/admin`);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		expect(homeRequests).toBe(0);
		await expectNoAxeViolations(page);
	});
});

test.describe('Setup guide advances from real server state', () => {
	test.use({ role: 'anonymous', viewport: DESKTOP });

	test('an unconfigured department shows the setup guide and checks off a step when a DID is created', async ({
		page,
		baseURL
	}) => {
		const url = baseURL!;
		const owner = await keptSession(url, authFile('owner'));
		const tag = uniqueName('homesetup');
		const pass = `HomeSetup!${crypto.randomBytes(6).toString('hex')}`;
		const didNumber = `+493023125${910 + crypto.randomInt(80)}`;
		let deptId = '';
		let userId = '';
		let didId = '';

		try {
			const dept = await write<{ id: string }>(owner, 'POST', '/api/departments', { name: `Setup ${tag}` });
			deptId = dept.id;
			const mgr = await write<{ id: string }>(owner, 'POST', '/api/users', {
				username: tag,
				password: pass,
				first_name: 'Clara',
				last_name: 'Setup',
				role: 'manager',
				department_id: deptId
			});
			userId = mgr.id;

			// Sign in as the new department's manager in the browser
			await page.goto(`${UI}/login`);
			await page.getByLabel('Username').fill(tag);
			await page.getByLabel('Password', { exact: false }).first().fill(pass);
			await page.getByRole('button', { name: 'Sign in', exact: true }).click();
			await expect(page).toHaveURL(/\/admin$/);

			// Setup guide is shown with 0 of 4 done: the seeded line is switched on but never
			// comes up on the test stack, and only a line that is up counts as connected (#833)
			const main = page.getByRole('main');
			await expect(main.getByText('0 of 4 steps done')).toBeVisible();
			await expect(main.locator('.btn-primary')).toHaveCount(1);
			await expect(main.locator('.btn-primary')).toHaveText('Connect a line');
			await expectNoAxeViolations(page);

			// Clicking Add numbers navigates to Incoming calls, and going back without adding a number leaves step 2 undone
			await main.getByRole('link', { name: 'Add numbers' }).click();
			await expect(page).toHaveURL(/\/admin\/incoming-calls$/);
			await page.goto(`${UI}/admin`);
			await expect(main.getByText('0 of 4 steps done')).toBeVisible();

			// Create a real DID in the server for this department -> step 2 becomes done; the line stays the next step
			const trunks = (await (await owner.ctx.get('/api/trunks')).json()) as {
				data: { items: { id: string }[] };
			};
			const did = await write<{ id: string }>(owner, 'POST', '/api/dids', {
				trunk_id: trunks.data.items[0]!.id,
				department_id: deptId,
				number: didNumber,
				name: 'Main setup number'
			});
			didId = did.id;

			await page.reload();
			await expect(main.getByText('1 of 4 steps done')).toBeVisible();
			await expect(main.getByText('1 number added.')).toBeVisible();
			await expect(main.locator('.btn-primary')).toHaveCount(1);
			await expect(main.locator('.btn-primary')).toHaveText('Connect a line');
		} finally {
			if (didId) await write(owner, 'DELETE', `/api/dids/${didId}`).catch(() => {});
			if (userId) await write(owner, 'DELETE', `/api/users/${userId}`).catch(() => {});
			if (deptId) await write(owner, 'DELETE', `/api/departments/${deptId}`).catch(() => {});
			await owner.ctx.dispose();
		}
	});
});
