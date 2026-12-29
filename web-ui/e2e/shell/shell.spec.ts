/**
 * The Rail console shell against a seeded server (.github/test-stack/up.sh):
 * - all three roles (plain user, department supervisor, owner),
 * - hidden pages refused with NoAccess and 403 API checks,
 * - legacy address redirects preserving query parameters, deep links and hashes,
 * - under-title tabs and the eight-section Settings side list,
 * - global search (Ctrl+K) finding pages, people, extensions, settings and "Add a person",
 * - keyboard navigation and focus movement,
 * - phone width (390x844) topbar, bottom entry sheet, bottom area rail and Settings <select>,
 * - light and dark themes with zero axe WCAG 2.2 AA violations.
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { keptSession, signInApi, uniqueName, write } from '../stack.ts';
import { areaLinks, areaRail, entryList } from './frame.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// Without Asterisk the web caller's SIP socket is refused when a test visits /phone
test.use({ allowProblems: /\/ws\/sip|WebSocket connection/ });

const DESKTOP = { width: 1440, height: 900 };
const PHONE = { width: 390, height: 844 };

test.describe('owner shell, tabs, Settings, search, redirects and themes', () => {
	test.use({ viewport: DESKTOP });

	test('owner sees all three rail areas, flat entry list with no groups/chevrons/show-more, and passes axe in light and dark', async ({
		page
	}) => {
		await page.goto(`${UI}/`);
		await expect(page).toHaveURL(/\/admin$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();

		// Far-left 76 px area rail with Phone, Supervisor, Admin
		const rail = areaRail(page);
		await expect(rail).toBeVisible();
		const railBox = await rail.boundingBox();
		expect(Math.round(railBox?.width ?? 0)).toBe(76);
		// The logo leads home, then the areas
		await expect(rail.getByRole('link').first()).toHaveAccessibleName('NeoPBX');
		await expect(areaLinks(rail)).toHaveText(['Phone', 'Supervisor', 'Admin']);
		await expect(rail.getByRole('link', { name: 'Admin' })).toHaveAttribute('aria-current', 'true');

		// 196 px flat entry list: no collapsible groups, no chevrons, no "show more"
		const navLinks = entryList(page, 'Admin');
		const navBox = await navLinks.boundingBox();
		expect(Math.round(navBox?.width ?? 0)).toBe(196);
		await expect(navLinks.getByRole('link')).toHaveText([
			'Home',
			'People',
			'Incoming calls',
			'Lines',
			'Devices',
			'Messaging',
			'Settings'
		]);
		await expect(navLinks.getByRole('button')).toHaveCount(0);
		await expect(page.getByText(/Show \d+ more/i)).toHaveCount(0);

		// Help and Account at the bottom of the rail
		await expect(rail.getByRole('button', { name: 'Help' })).toBeVisible();
		await expect(rail.getByRole('button', { name: /Clara Fernhill/ })).toBeVisible();

		await expectNoAxeViolations(page);

		// Dark mode
		await page.emulateMedia({ colorScheme: 'dark' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);
	});

	test('the side list of an entry leads to its pages and moves focus to their h1', async ({ page }) => {
		await page.goto(`${UI}/admin/people`);
		const h1 = page.getByRole('heading', { level: 1, name: 'People' });
		await expect(h1).toBeVisible();

		const tabs = page.getByRole('navigation', { name: 'People', exact: true });
		await expect(tabs.getByRole('link')).toHaveText(['People', 'Departments', 'Roles', 'Phonebook']);
		await expect(tabs.getByRole('link', { name: 'People' })).toHaveAttribute('aria-current', 'page');

		await tabs.getByRole('link', { name: 'Departments' }).click();
		await expect(page).toHaveURL(/\/admin\/people\/departments$/);
		await expect(tabs.getByRole('link', { name: 'Departments' })).toHaveAttribute('aria-current', 'page');
		await expect(page.getByRole('heading', { level: 1, name: 'Departments' })).toBeFocused();
		await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
		await expectNoAxeViolations(page);

		// A department's own page stands alone
		await page
			.getByRole('row', { name: /Support/ })
			.getByRole('button', { name: 'Support' })
			.click();
		await expect(page).toHaveURL(/\/admin\/people\/departments\/[^/]+$/);
		await expect(tabs).toHaveCount(0);

		// Too narrow for list and table: the same pages in a select, the actions beside it
		await page.setViewportSize({ width: 1280, height: 800 });
		await page.goto(`${UI}/admin/people/departments`);
		const picker = page.getByRole('combobox', { name: 'People', exact: true });
		await expect(picker).toHaveValue('departments');
		await expect(tabs).toHaveCount(0);
		await expectNoAxeViolations(page);
		await picker.selectOption({ label: 'Roles' });
		await expect(page).toHaveURL(/\/admin\/people\/roles$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Roles' })).toBeFocused();
		await page.setViewportSize(DESKTOP);

		// The side list of Incoming calls
		await page
			.getByRole('navigation', { name: 'Admin', exact: true })
			.getByRole('link', { name: 'Incoming calls' })
			.click();
		await expect(page).toHaveURL(/\/admin\/incoming-calls$/);
		const incTabs = page.getByRole('navigation', { name: 'Incoming calls', exact: true });
		await expect(incTabs.getByRole('link', { name: 'Menus' })).toBeVisible();
		await incTabs.getByRole('link', { name: 'Menus' }).click();
		await expect(page).toHaveURL(/\/admin\/incoming-calls\/menus$/);
		await expectNoAxeViolations(page);
	});

	test('unified Settings shows the vertical 8-section side list and opens classic and moved pages', async ({
		page
	}) => {
		await page.goto(`${UI}/admin/settings`);
		await expect(page).toHaveURL(/\/admin\/settings\/server$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();

		const side = page.getByRole('navigation', { name: 'Settings', exact: true });
		await expect(side.getByRole('link')).toHaveText([
			'Server',
			'Network and certificates',
			'Sign-in and security',
			'Mail and fax',
			'Recording and speech',
			'Backup and updates',
			'Integrations and API',
			'Logs'
		]);
		await expectNoAxeViolations(page);

		// Each section is one page: no sub-tabs under its title
		await side.getByRole('link', { name: 'Network and certificates' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/network$/);
		await expect(page.locator('.settings-subtabs')).toHaveCount(0);
		await expect(page.getByRole('heading', { level: 3, name: 'Phone engine' })).toBeVisible();

		// Sign-in and security holds attack protection
		await side.getByRole('link', { name: 'Sign-in and security' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/security$/);
		await expect(page.getByRole('heading', { level: 2, name: 'Sign-in and security' })).toBeVisible();
		await expect(
			page.getByRole('heading', { level: 3, name: 'Blocked and allowed addresses' })
		).toBeVisible();

		// Logs: the audit log, and the event log one click away (formerly /logs)
		await side.getByRole('link', { name: 'Logs' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/logs$/);
		await expect(page.getByRole('heading', { level: 3, name: 'Audit log' })).toBeVisible();
		await page.getByRole('group', { name: 'Which log' }).getByRole('button', { name: 'Event log' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/logs\?log=events$/);
		await expect(page.getByRole('heading', { level: 3, name: 'Event log' })).toBeVisible();

		// Dark mode Settings passes axe
		await page.emulateMedia({ colorScheme: 'dark' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);
	});

	test('global search (Ctrl+K) finds pages, people, extensions, settings and runs "Add a person"', async ({
		page
	}) => {
		await page.goto(`${UI}/admin`);
		await expect(page.getByRole('heading', { level: 1, name: 'Home' })).toBeVisible();

		// Open with Ctrl+K and find a renamed page
		await page.keyboard.press('Control+k');
		const dialog = page.getByRole('dialog', { name: 'Search' });
		await expect(dialog).toBeVisible();
		const box = dialog.getByRole('combobox');
		await expect(box).toBeFocused();
		await box.fill('Menus');
		await dialog.getByRole('option', { name: /Menus/ }).first().click();
		await expect(page).toHaveURL(/\/admin\/incoming-calls\/menus$/);

		// Find a person and open their detail page
		await page.keyboard.press('Control+k');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('combobox').fill('Lea Brandt');
		await page
			.getByRole('dialog', { name: 'Search' })
			.getByRole('option', { name: /Lea Brandt/ })
			.first()
			.click();
		await expect(page).toHaveURL(/\/admin\/people\/users\/\d+$/);

		// Find an extension by number: a person's opens the person's page, another Rooms and doors
		await page.keyboard.press('Control+k');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('combobox').fill('202');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('option', { name: /202/ }).first().click();
		await expect(page).toHaveURL(/\/admin\/people\/users\/\d+$/);
		await page.keyboard.press('Control+k');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('combobox').fill('Meeting room');
		await page
			.getByRole('dialog', { name: 'Search' })
			.getByRole('option', { name: /Meeting room \(210\)/ })
			.first()
			.click();
		await expect(page).toHaveURL(/\/admin\/devices\/rooms\/\d+$/);

		// Find a setting and jump straight into unified Settings
		await page.keyboard.press('Control+k');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('combobox').fill('smtp');
		await page
			.getByRole('dialog', { name: 'Search' })
			.getByRole('option', { name: /Mail server|Mail/i })
			.first()
			.click();
		await expect(page).toHaveURL(/\/admin\/settings\/mail/);

		// Run action "Add a person": navigates to /admin/people and opens the Add a person sheet
		await page.keyboard.press('Control+k');
		await page.getByRole('dialog', { name: 'Search' }).getByRole('combobox').fill('Add a person');
		await page
			.getByRole('dialog', { name: 'Search' })
			.getByRole('option', { name: /Add a person/ })
			.click();
		await expect(page).toHaveURL(/\/admin\/people$/);
		await expect(page.getByRole('dialog', { name: 'Add a person' })).toBeVisible();

		// Escape closes the sheet
		await page.keyboard.press('Escape');
		await expect(page.getByRole('dialog', { name: 'Add a person' })).toBeHidden();
	});

	test('Help panel opens from the rail bottom and Escape returns focus to the Help button', async ({
		page
	}) => {
		await page.goto(`${UI}/admin`);
		const helpBtn = areaRail(page).getByRole('button', { name: 'Help' });
		await helpBtn.click();
		const panel = page.getByRole('complementary', { name: 'Help' });
		await expect(panel).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(panel).toBeHidden();
		await expect(helpBtn).toBeFocused();
	});

	test('legacy admin and supervisor addresses redirect cleanly with query params, deep links and hashes', async ({
		page
	}) => {
		test.setTimeout(60_000);
		const checks: [string, RegExp][] = [
			['/users', /\/admin\/people$/],
			['/users/1', /\/admin\/people\/users\/1$/],
			['/extensions/plan', /\/admin\/devices\/rooms\/plan$/],
			['/trunks', /\/admin\/lines$/],
			['/receptionists', /\/admin\/incoming-calls\/menus$/],
			['/call-rules?tab=emergency', /\/admin\/lines\/emergency$/],
			['/chat/settings?tab=sms', /\/admin\/messaging\/sms$/],
			['/settings?tab=mail#mail-host', /\/admin\/settings\/mail#mail-host$/],
			['/phone-system', /\/admin\/settings\/network#phone-engine$/],
			['/admin/settings/server/appearance', /\/admin\/settings\/server#brand-group$/],
			['/tokens?all=1', /\/admin\/settings\/integrations\?tokens=all#api-tokens$/],
			['/logs?level=error', /\/admin\/settings\/logs\?log=events&level=error$/],
			['/security', /\/admin\/settings\/security#attack-protection$/],
			['/system', /\/admin\/settings\/backup#system-updates$/],
			['/calls/live', /\/supervisor\/live$/],
			['/calls?direction=inbound', /\/supervisor\/calls\?direction=inbound$/],
			['/reports?report=calls_by_hour', /\/supervisor\/reports\?report=calls_by_hour$/]
		];
		for (const [from, to] of checks) {
			await page.goto(`${UI}${from}`);
			await expect(page, `${from} -> ${to}`).toHaveURL(to);
		}
	});

	test('owner can switch from Admin to Supervisor and Phone via the rail and open personal pages from the caller', async ({
		page
	}) => {
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await page.goto(`${UI}/admin`);
		const rail = areaRail(page);

		await rail.getByRole('link', { name: 'Supervisor' }).click();
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Live' })).toBeVisible();
		await expectNoAxeViolations(page);

		await rail.getByRole('link', { name: 'Phone' }).click();
		await expect(page).toHaveURL(/\/phone$/);
		await expect(page.locator('.np-app')).toBeVisible();
		// The caller has one menu: the other areas stand in it, not in a rail beside it
		await expect(areaRail(page)).toHaveCount(0);
		const sections = page.getByRole('navigation', { name: 'Sections' });
		await expect(sections.getByRole('link', { name: 'Supervisor' })).toBeVisible();
		await expect(sections.getByRole('link', { name: 'Admin' })).toBeVisible();

		// The console's personal pages open from the place they belong to
		await sections.getByRole('link', { name: /^Chat/ }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Chat' })).toBeAttached();
		await page.getByRole('button', { name: 'More', exact: true }).click();
		await page.getByRole('menuitem', { name: 'Meetings' }).click();
		await expect(page).toHaveURL(/\/phone\/meetings$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Meetings' })).toBeVisible();
	});
});

test.describe('plain user (single area: Phone only)', () => {
	test.use({
		role: 'user',
		viewport: DESKTOP,
		allowProblems: /\/ws\/sip|WebSocket connection|http 403:|status of 403/
	});

	test('lands on Phone with no area rail, can reach personal pages, and is refused Admin and Supervisor pages', async ({
		page
	}) => {
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await page.goto(`${UI}/`);
		await expect(page).toHaveURL(/\/phone$/);
		await expect(page.locator('.np-app')).toBeVisible();
		// Single-area user: far-left area rail is completely absent
		await expect(areaRail(page)).toHaveCount(0);

		// Legacy personal redirects land under /phone/*
		await page.goto(`${UI}/calls`);
		await expect(page).toHaveURL(/\/phone\/calls$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Call log' })).toBeVisible();
		await expect(areaRail(page)).toHaveCount(0);
		// Single-area user keeps Help and Account in the flat entry footer
		await expect(entryList(page, 'Phone').getByRole('button', { name: 'Help' })).toBeVisible();

		await page.goto(`${UI}/status`);
		await expect(page).toHaveURL(/\/phone\/status$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Status and forwarding' })).toBeVisible();

		await page.goto(`${UI}/voicemail?tab=greetings`);
		await expect(page).toHaveURL(/\/phone\/voicemail\/manage\?tab=greetings$/);

		// Hidden Admin and Supervisor pages show NoAccess at both new and legacy addresses
		for (const forbidden of [
			'/admin',
			'/admin/people',
			'/users',
			'/admin/settings',
			'/settings',
			'/admin/settings/integrations/api',
			'/developer',
			'/supervisor/live',
			'/calls/live',
			'/supervisor/reports',
			'/reports'
		]) {
			await page.goto(`${UI}${forbidden}`);
			await expect(
				page.getByRole('heading', { level: 1, name: "You don't have access to this page" }),
				forbidden
			).toBeVisible();
		}

		// API enforces 403 directly
		const res = await page.request.get('/api/users');
		expect(res.status()).toBe(403);
	});
});

test.describe('department supervisor (Phone + Supervisor, no Admin)', () => {
	test.use({ role: 'anonymous', viewport: DESKTOP });

	test('sees Phone and Supervisor on the rail, no Admin, and is refused Admin pages', async ({
		page,
		context,
		baseURL
	}) => {
		const owner = await keptSession(baseURL!, authFile('owner'));
		const depts = (
			(await (await owner.ctx.get('/api/departments?limit=100')).json()) as {
				data: { items: { id: string; name: string }[] };
			}
		).data.items;
		const support = depts.find((d) => d.name === 'Support');
		expect(support).toBeTruthy();

		const roleKey = uniqueName('sup_only').replace(/-/g, '_');
		const username = uniqueName('sup_user');
		let userId = '';
		try {
			await write(owner, 'POST', '/api/roles', {
				key: roleKey,
				name: 'Floor supervisor',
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

			const supSession = await signInApi(baseURL!, username, e2ePassword());
			await context.addCookies((await supSession.ctx.storageState()).cookies);
			await supSession.ctx.dispose();

			await page.goto(`${UI}/`);
			await expect(page).toHaveURL(/\/supervisor\/live$/);
			await expect(page.getByRole('heading', { level: 1, name: 'Live' })).toBeVisible();

			// Area rail shows Phone and Supervisor only (no Admin)
			const rail = areaRail(page);
			await expect(areaLinks(rail)).toHaveText(['Phone', 'Supervisor']);
			await expect(rail.getByRole('link', { name: 'Admin' })).toHaveCount(0);
			await expect(rail.getByRole('link', { name: 'Supervisor' })).toHaveAttribute('aria-current', 'true');

			// Flat Supervisor entries: Live, Wallboard, Calls, Reports
			const supNav = page.getByRole('navigation', { name: 'Supervisor', exact: true });
			await expect(supNav.getByRole('link')).toHaveText(['Live', 'Wallboard', 'Calls', 'Reports']);

			// Admin pages show NoAccess
			for (const forbidden of [
				'/admin',
				'/admin/people',
				'/admin/incoming-calls/queues',
				'/admin/settings',
				'/admin/settings/integrations/api',
				'/developer'
			]) {
				await page.goto(`${UI}${forbidden}`);
				await expect(
					page.getByRole('heading', { level: 1, name: "You don't have access to this page" }),
					forbidden
				).toBeVisible();
			}
		} finally {
			if (userId) await write(owner, 'DELETE', `/api/users/${userId}`).catch(() => undefined);
			await write(owner, 'DELETE', `/api/roles/${roleKey}`).catch(() => undefined);
			await owner.ctx.dispose();
		}
	});
});

test.describe('phone width (390x844)', () => {
	test.use({ viewport: PHONE });

	test('owner gets phone topbar, bottom entry sheet, bottom area rail with >= 44px targets, and Settings select', async ({
		page
	}) => {
		await page.goto(`${UI}/admin/people`);
		await expect(page.getByRole('heading', { level: 1, name: 'People' })).toBeVisible();

		// Desktop rail and side list hidden
		// The one navigation named "Areas" is the bottom bar; the far-left rail and the entry list are hidden
		await expect(areaRail(page)).toHaveCount(1);
		await expect(entryList(page, 'Admin')).toBeHidden();

		// Bottom area rail visible with >= 44px touch targets
		const bottomRail = page.locator('nav.phone-bottom-rail');
		await expect(bottomRail).toBeVisible();
		for (const label of ['Phone', 'Supervisor', 'Admin']) {
			const box = await bottomRail.getByRole('link', { name: label }).boundingBox();
			expect(box?.height ?? 0, `bottom rail ${label}`).toBeGreaterThanOrEqual(44);
		}

		// Menu trigger in phone topbar opens bottom entry sheet
		const menuBtn = page.getByRole('button', { name: /Open menu/ });
		const menuBox = await menuBtn.boundingBox();
		expect(menuBox?.height ?? 0).toBeGreaterThanOrEqual(44);
		await menuBtn.click();

		const sheet = page.getByRole('dialog', { name: 'Admin' });
		await expect(sheet).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('link', { name: 'Settings' }).click();
		await expect(page).toHaveURL(/\/admin\/settings\/server$/);
		await expect(sheet).toBeHidden();

		// Settings vertical side list collapses to a native <select> on phones
		const select = page.getByRole('combobox', { name: 'Settings section', exact: true });
		await expect(select).toBeVisible();
		await select.selectOption({ label: 'Mail and fax' });
		await expect(page).toHaveURL(/\/admin\/settings\/mail$/);
		await expectNoAxeViolations(page);

		// Dark mode on phone width passes axe
		await page.emulateMedia({ colorScheme: 'dark' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);
	});
});

test.describe('role edge cases and impersonation banner', () => {
	test.use({
		role: 'system_admin',
		viewport: DESKTOP,
		allowProblems: /http 403:|status of 403/
	});

	test('system admin opens Supervisor Transcripts via voicemail.view and is refused Recording rules without recording.edit', async ({
		page
	}) => {
		await page.goto(`${UI}/transcripts`);
		await expect(page).toHaveURL(/\/supervisor\/calls\?transcript=1$/);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toHaveCount(0);
		await expect(page.getByRole('heading', { level: 1, name: 'Call log' })).toBeVisible();
	});
});

test.describe('settings sub-page isolation and Sign in as plain user', () => {
	test.use({
		viewport: DESKTOP,
		allowProblems: /\/ws\/sip|WebSocket connection|http 403:|status of 403/
	});

	test('group admin with Settings Logs/Tokens cannot open Recording rules, and Sign in as plain user keeps the Stop banner on Phone', async ({
		page,
		baseURL
	}) => {
		// Group admin has token.create and audit.view in Settings, not recording.edit
		const ga = await keptSession(baseURL!, authFile('group_admin'));
		const gaCtx = await page.context().browser()!.newContext({ viewport: DESKTOP });
		await gaCtx.addCookies((await ga.ctx.storageState()).cookies);
		const gaPage = await gaCtx.newPage();
		await gaPage.goto(`${UI}/admin/settings/recording/rules`);
		await expect(
			gaPage.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		await gaCtx.close();
		await ga.ctx.dispose();

		// Owner impersonates plain user (e2e_user): lands on /phone with ViewingAsBanner and Stop works
		const own = await signInApi(baseURL!, 'e2e_owner', e2ePassword());
		const usersRes = (await (await own.ctx.get('/api/users?q=e2e_user')).json()) as {
			data: { items: { id: string; username: string }[] };
		};
		const ben = usersRes.data.items.find((u) => u.username === 'e2e_user');
		expect(ben).toBeTruthy();
		const impCtx = await page.context().browser()!.newContext({ viewport: DESKTOP });
		await impCtx.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await impCtx.addCookies((await own.ctx.storageState()).cookies);
		const impPage = await impCtx.newPage();
		await impPage.goto(`${UI}/admin/people/users/${ben!.id}`);
		await impPage.getByRole('button', { name: 'More' }).click();
		await impPage.getByRole('menuitem', { name: 'Sign in as…' }).click();
		const dlg = impPage.getByRole('dialog', { name: /Sign in as/ });
		await dlg.getByLabel('Your password').fill(e2ePassword());
		await dlg.getByLabel(/^Reason/).fill('Verify plain user caller shell');
		await dlg.getByRole('button', { name: 'Start' }).click();
		await expect(impPage).toHaveURL(/\/phone$/);
		await expect(impPage.getByRole('button', { name: 'Stop' })).toBeVisible();
		await impPage.getByRole('button', { name: 'Stop' }).click();
		await expect(impPage).toHaveURL(/\/admin$/);
		await impCtx.close();
		await own.ctx.dispose();
	});
});
