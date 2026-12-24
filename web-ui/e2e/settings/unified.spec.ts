/**
 * Admin > Settings against a seeded server (.github/test-stack/up.sh), in
 * Chromium and Firefox:
 *
 * - each of the eight sections is one page without sub-tabs; the Save bar
 *   comes with the first change and says once when changes apply
 * - every setting id of the settings list is found with Ctrl+K and the jump
 *   lands on it highlighted, opening a closed More on the way
 * - an idle section asks the server nothing after it loaded
 * - Active sessions signs another session out
 * - accounts that may see only part of a section (integration.view,
 *   backup.view, a group admin) see that part and ask for nothing else
 * - phone width, light and dark, axe finds nothing
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { keptSession, signInApi, uniqueName, write } from '../stack.ts';
import { SEARCH_INDEX } from '../../src/lib/settings/search-index.ts';
import { placeHref, type PlaceId } from '../../src/lib/settings/tabs.ts';
import { answerStepUps } from '../people/actions.ts';
import { keepSettings, ownerSteppedUp } from './actions.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

const DESKTOP = { width: 1440, height: 900 };
const SECTIONS = [
	['/admin/settings/server', 'Server'],
	['/admin/settings/network', 'Network and certificates'],
	['/admin/settings/security', 'Sign-in and security'],
	['/admin/settings/mail', 'Mail and fax'],
	['/admin/settings/recording', 'Recording and speech'],
	['/admin/settings/backup', 'Backup and updates'],
	['/admin/settings/integrations', 'Integrations and API'],
	['/admin/settings/logs', 'Logs']
] as const;
const PHONE = { width: 390, height: 844 };

const HERE = path.dirname(fileURLToPath(import.meta.url));
const EN = JSON.parse(
	fs.readFileSync(path.resolve(HERE, '../../../neopbx-server/console/static/files/lang/en.json'), 'utf8')
) as Record<string, unknown>;

function enText(key: string): string {
	let cur: unknown = EN;
	for (const part of key.split('.')) {
		if (!cur || typeof cur !== 'object') return '';
		cur = (cur as Record<string, unknown>)[part];
	}
	return typeof cur === 'string' ? cur.replace(/\s+/g, ' ').replace(/:$/, '').trim() : '';
}

/** Every setting of the settings list, grouped by the place (old tab) it lived on */
const SETTINGS = SEARCH_INDEX.map(([place, id, labelKey, sectionKey]) => ({
	place: place as PlaceId,
	id,
	label: enText(labelKey),
	section: sectionKey ? enText(sectionKey) : '',
	href: placeHref(place as PlaceId, id)
}));
const PLACES = [...new Set(SETTINGS.map((s) => s.place))];

const esc = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

const LABEL_COUNTS = new Map<string, number>();
for (const row of SEARCH_INDEX) {
	const lbl = enText(row[2]).toLowerCase();
	LABEL_COUNTS.set(lbl, (LABEL_COUNTS.get(lbl) ?? 0) + 1);
}

test.describe('unified Settings structure, Ctrl+K search and idle network', () => {
	// settings.spec.ts uploads a logo for dark backgrounds and removes it
	// again on the same server; Appearance may show it in between, and its
	// image then answers 404. Only that request may fail.
	test.use({ viewport: DESKTOP, allowProblems: /^http 404: GET \S+\/branding\/logo-dark\?v=[0-9a-f]+$/ });

	test('every section is one page: no sub-tabs, no Save bar until a change, and axe finds nothing', async ({
		page
	}) => {
		test.setTimeout(120_000);
		for (const [route, name] of SECTIONS) {
			await page.goto(`${UI}${route}`);
			await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
			await expect(page.getByRole('heading', { level: 2, name })).toBeVisible();
			await expect(page.locator('.settings-subtabs')).toHaveCount(0);
			await expect(page.getByRole('region', { name: 'Unsaved changes' })).toHaveCount(0);
			await expectNoAxeViolations(page);
		}

		// Changing a setting on Sign-in and security reveals exactly one Save bar with the applies line
		await page.goto(`${UI}/admin/settings/security`);
		const idleInput = page.getByLabel('Sign out after idle minutes');
		const before = await idleInput.inputValue();
		await idleInput.fill('45');
		const bars = page.getByRole('region', { name: 'Unsaved changes' });
		await expect(bars).toHaveCount(1);
		await expect(bars).toContainText(/Changes apply within seconds/);
		await bars.getByRole('button', { name: 'Discard' }).click();
		await expect(bars).toHaveCount(0);
		await expect(idleInput).toHaveValue(before);

		// Dark mode on both rebuilt sections passes axe
		await page.emulateMedia({ colorScheme: 'dark' });
		await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
		await expectNoAxeViolations(page);
		await page.goto(`${UI}/admin/settings/backup`);
		await expect(page.getByRole('heading', { level: 2, name: 'Backup and updates' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	for (const place of PLACES) {
		test(`every setting of the old ${place} tab is found with Ctrl+K and lands highlighted`, async ({
			page
		}) => {
			const items = SETTINGS.filter((s) => s.place === place);
			test.setTimeout(30_000 + items.length * 8_000);
			await page.goto(`${UI}/admin/settings`);
			await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();

			for (const item of items) {
				const duplicate = (LABEL_COUNTS.get(item.label.toLowerCase()) ?? 0) > 1;
				const query = duplicate && item.section ? `${item.label} ${item.section}` : item.label;

				await page.keyboard.press('Control+k');
				const dlg = page.getByRole('dialog', { name: 'Search' });
				await expect(dlg, `Ctrl+K dialog for ${item.id}`).toBeVisible();
				await dlg.getByRole('combobox').fill(query);

				let opt = dlg
					.getByRole('group', { name: /^Settings/ })
					.getByRole('option')
					.filter({
						has: page.locator('.search-result-title', { hasText: new RegExp(`^${esc(item.label)}:?$`) })
					});
				if (duplicate && item.section) {
					opt = opt.filter({ has: page.locator('.search-result-sub', { hasText: item.section }) });
				}
				await expect(opt.first(), `search option for ${item.id} (query "${query}")`).toBeVisible();
				await opt.first().click();

				await expect(page, `address after choosing ${item.id}`).toHaveURL(new RegExp(`${esc(item.href)}$`));
				const target = page.locator(`[id="${item.id}"]`);
				await expect(target, `#${item.id} shows after the jump`).toBeVisible({ timeout: 10_000 });
				await expect
					.poll(
						() =>
							page.evaluate((elId) => {
								const el = document.getElementById(elId);
								if (!el) return false;
								const block =
									el.closest(
										'.setting-row, .form-group, .check-field, .choice, .facts, .settings-group, .settings-subgroup, .section, .danger-zone'
									) ?? el;
								return block.classList.contains('is-found') || el.classList.contains('is-found');
							}, item.id),
						{ message: `#${item.id} is highlighted`, timeout: 5_000 }
					)
					.toBe(true);
			}
		});
	}

	test('an idle Settings section does not ask the server again and again', async ({ page }) => {
		await page.clock.install();
		// What other specs save meanwhile loads the badge of Admin home again, which
		// is no timer of this page: their events do not reach it
		await page.routeWebSocket(/\/ws\/console-events/, (ws) => {
			ws.connectToServer().onMessage(() => {});
		});
		for (const [route] of SECTIONS) {
			await page.goto(`${UI}${route}`);
			await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
			// Wait for initial data fetches to settle cleanly
			await page.waitForLoadState('networkidle');
			await page.waitForTimeout(500);

			const idleRequests: string[] = [];
			const listener = (req: { method: () => string; url: () => string }) => {
				const u = new URL(req.url());
				if (u.pathname.startsWith('/api/')) {
					idleRequests.push(`${req.method()} ${u.pathname}`);
				}
			};
			page.on('request', listener);
			// Longer than the slowest old timer (10 s), so a poll in a loop shows
			await sitIdle(page, 11_000);
			page.off('request', listener);

			expect(idleRequests, `idle API requests on ${route}`).toEqual([]);
		}
	});
});

test.describe('Active sessions on Sign-in and security', () => {
	test.use({ viewport: DESKTOP });

	test('lists active sessions with This browser and signs out another session', async ({ page, baseURL }) => {
		const extra = await signInApi(baseURL!, 'e2e_user', e2ePassword());
		try {
			await page.goto(`${UI}/admin/settings/security`);
			const group = page.locator('#active-sessions');
			await expect(group).toBeVisible();
			await expect(group.getByText('This browser')).toBeVisible();
			// Other specs on the same server sign e2e_user in too: one row fewer after Sign out
			const rows = group.locator('li.calm-row').filter({ hasText: 'e2e_user' });
			await expect(rows.first()).toBeVisible();
			const before = await rows.count();

			const del = page.waitForResponse(
				(r) =>
					r.request().method() === 'DELETE' &&
					/\/api\/users\/\d+\/sessions\/\d+$/.test(new URL(r.url()).pathname) &&
					r.ok()
			);
			await rows.first().getByRole('button', { name: 'Sign out' }).click();
			await del;
			await expect(rows).toHaveCount(before - 1);
		} finally {
			await extra.ctx.dispose();
		}
	});
});

test.describe('Active sessions with many sessions', () => {
	test.use({ viewport: DESKTOP });

	test('pages through every session, not only the first 50', async ({ page }) => {
		const offsets: string[] = [];
		await page.route('**/api/sessions?*', (route) => {
			const url = new URL(route.request().url());
			const offset = Number(url.searchParams.get('offset') ?? '0');
			offsets.push(String(offset));
			const items = Array.from({ length: Math.min(50, 120 - offset) }, (_, i) => ({
				id: String(9000 + offset + i),
				created_at: '2026-12-01T08:00:00.000Z',
				last_seen_at: '2026-12-01T09:00:00.000Z',
				expires_at: null,
				remember: false,
				ip: '192.0.2.40',
				user_agent: '',
				current: false,
				impersonating_id: null,
				account_id: '9999',
				username: `many_${offset + i}`,
				display_name: '',
				can_end: false
			}));
			return route.fulfill({
				contentType: 'application/json',
				body: JSON.stringify({ success: true, data: { items, total: 120, limit: 50, offset } })
			});
		});
		await page.goto(`${UI}/admin/settings/security`);
		const group = page.locator('#active-sessions');
		await expect(group.getByText('many_0', { exact: true })).toBeVisible();
		await group.getByRole('button', { name: 'Page 3' }).click();
		await expect(group.getByText('many_119', { exact: true })).toBeVisible();
		expect(offsets).toEqual(['0', '100']);
	});
});

test.describe('One Save bar over several routes', () => {
	test.use({ viewport: DESKTOP });

	test('a save refused in a later part says what saved, keeps the rest and sends the saved part once', async ({
		page,
		baseURL,
		problems
	}) => {
		problems.allow.push(/http 422: PUT .*\/api\/security\/password-policy$|status of 422/);
		await keepSettings<{ session_idle_seconds: number }>(
			baseURL!,
			'/api/settings/accounts',
			(v) => ({ session_idle_seconds: v.session_idle_seconds }),
			async () => {
				await ownerSteppedUp(baseURL!);
				const sent = { accounts: 0, policy: 0 };
				await answerStepUps(page);
				page.on('response', (r) => {
					if (r.request().method() === 'PATCH' && r.url().endsWith('/api/settings/accounts') && r.ok())
						sent.accounts++;
				});
				await page.route('**/api/security/password-policy', (route) => {
					if (route.request().method() !== 'PUT') return route.fallback();
					sent.policy++;
					return route.fulfill({
						status: 422,
						contentType: 'application/json',
						body: JSON.stringify({ success: false, error: 'The policy was refused.', code: 'invalid' })
					});
				});
				await page.goto(`${UI}/admin/settings/security`);
				const idle = page.getByLabel('Sign out after idle minutes');
				const fewest = page.getByLabel('Fewest characters');
				const idleWas = Number(await idle.inputValue());
				await idle.fill(String(idleWas + 7));
				await fewest.fill(String(Number(await fewest.inputValue()) + 1));

				const bar = page.getByRole('region', { name: 'Unsaved changes' });
				await bar.getByRole('button', { name: 'Save changes' }).click();
				await expect(
					page.locator('.toast-message', { hasText: `Saved: Sign out after idle minutes ${idleWas + 7}` })
				).toBeVisible();
				await expect(bar).toContainText('Not saved: The policy was refused.');
				await expect(bar).toContainText('1 unsaved change');
				await expect(bar).toContainText('Fewest characters');
				await expect(bar).not.toContainText('Sign out after idle minutes');

				await bar.getByRole('button', { name: 'Save changes' }).click();
				await expect.poll(() => sent.policy).toBe(2);
				expect(sent.accounts).toBe(1);
				await bar.getByRole('button', { name: 'Discard' }).click();
				await expect(bar).toBeHidden();
			}
		);
	});
});

test.describe('Multi-panel permission isolation in rebuilt Settings sections', () => {
	test.use({ role: 'anonymous', viewport: DESKTOP });

	test('integration.view-only user sees only SSO and Directory on Sign-in and security and fetches no config/session routes', async ({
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
		const deptId = depts[0]!.id;
		const roleKey = uniqueName('int_view').replace(/-/g, '_');
		const username = uniqueName('int_user');
		let userId = '';
		try {
			await write(owner, 'POST', '/api/roles', {
				key: roleKey,
				name: 'Identity viewer',
				base_role: 'system_admin',
				permissions: ['integration.view']
			});
			const created = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
				username,
				first_name: 'Iris',
				last_name: 'Identity',
				email: `${username}@fernhill.example`,
				password: e2ePassword(),
				department_id: deptId,
				role: 'user'
			});
			userId = created.user.id;
			await ownerSteppedUp(baseURL!);
			await write(owner, 'PUT', `/api/users/${userId}/system-role`, { role: roleKey });

			const s = await signInApi(baseURL!, username, e2ePassword());
			await context.addCookies((await s.ctx.storageState()).cookies);
			await s.ctx.dispose();

			const forbiddenFetches: string[] = [];
			page.on('request', (req) => {
				const p = new URL(req.url()).pathname;
				if (
					p.startsWith('/api/settings/accounts') ||
					p.startsWith('/api/security/') ||
					p === '/api/sessions'
				) {
					forbiddenFetches.push(`${req.method()} ${p}`);
				}
			});

			await page.goto(`${UI}/admin/settings/security`);
			await expect(page.getByRole('heading', { level: 2, name: 'Sign-in and security' })).toBeVisible();
			await expect(page.locator('#sso-directory')).toBeVisible();
			await expect(page.locator('#directory-sync')).toBeVisible();
			await expect(page.locator('#signin-methods')).toHaveCount(0);
			await expect(page.locator('#active-sessions')).toHaveCount(0);
			await expect(page.locator('#password-policy')).toHaveCount(0);
			await expect(page.locator('#attack-protection')).toHaveCount(0);
			await expect(page.locator('#call-limits')).toHaveCount(0);
			expect(forbiddenFetches).toEqual([]);

			// Integrations shows its lists without asking for the departments it may not read
			const departments: string[] = [];
			page.on('request', (req) => {
				if (new URL(req.url()).pathname === '/api/departments') departments.push(req.url());
			});
			await page.goto(`${UI}/admin/settings/integrations`);
			await expect(page.getByRole('heading', { level: 3, name: 'Webhooks' })).toBeVisible();
			await expect(page.getByRole('heading', { level: 3, name: 'Lookup providers' })).toBeVisible();
			await page.waitForLoadState('networkidle');
			expect(departments).toEqual([]);
		} finally {
			if (userId) await write(owner, 'DELETE', `/api/users/${userId}`).catch(() => undefined);
			await write(owner, 'DELETE', `/api/roles/${roleKey}`).catch(() => undefined);
			await owner.ctx.dispose();
		}
	});

	test('backup.view-only user sees only Backups on Backup and updates and fetches no system config routes', async ({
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
		const deptId = depts[0]!.id;
		const roleKey = uniqueName('bkp_view').replace(/-/g, '_');
		const username = uniqueName('bkp_user');
		let userId = '';
		try {
			await write(owner, 'POST', '/api/roles', {
				key: roleKey,
				name: 'Backup viewer',
				base_role: 'system_admin',
				permissions: ['backup.view']
			});
			const created = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
				username,
				first_name: 'Bruno',
				last_name: 'Backup',
				email: `${username}@fernhill.example`,
				password: e2ePassword(),
				department_id: deptId,
				role: 'user'
			});
			userId = created.user.id;
			await ownerSteppedUp(baseURL!);
			await write(owner, 'PUT', `/api/users/${userId}/system-role`, { role: roleKey });

			const s = await signInApi(baseURL!, username, e2ePassword());
			await context.addCookies((await s.ctx.storageState()).cookies);
			await s.ctx.dispose();

			const forbiddenFetches: string[] = [];
			page.on('request', (req) => {
				const p = new URL(req.url()).pathname;
				if (p.startsWith('/api/system/') || p.startsWith('/api/settings/alerts')) {
					forbiddenFetches.push(`${req.method()} ${p}`);
				}
			});

			await page.goto(`${UI}/admin/settings/backup`);
			await expect(page.getByRole('heading', { level: 2, name: 'Backup and updates' })).toBeVisible();
			await expect(page.locator('#backups-list')).toBeVisible();
			await expect(page.locator('#backup-schedule')).toBeVisible();
			await expect(page.locator('#backup-targets')).toBeVisible();
			await expect(page.locator('#system-updates')).toHaveCount(0);
			await expect(page.locator('#system-storage')).toHaveCount(0);
			await expect(page.locator('#system-alerts')).toHaveCount(0);
			expect(forbiddenFetches).toEqual([]);
		} finally {
			if (userId) await write(owner, 'DELETE', `/api/users/${userId}`).catch(() => undefined);
			await write(owner, 'DELETE', `/api/roles/${roleKey}`).catch(() => undefined);
			await owner.ctx.dispose();
		}
	});
});

test.describe('A group admin on the sections that hold parts of several pages', () => {
	test.use({ role: 'group_admin', viewport: DESKTOP });

	test('sees only API tokens on Integrations and only the audit log on Logs, and asks for nothing else', async ({
		page
	}) => {
		const asked: string[] = [];
		page.on('request', (req) => {
			const p = new URL(req.url()).pathname;
			if (
				p.startsWith('/api/webhooks') ||
				p.startsWith('/api/lookup') ||
				p.startsWith('/api/settings/') ||
				p.startsWith('/api/event-log') ||
				p.startsWith('/api/pbx')
			)
				asked.push(`${req.method()} ${p}`);
		});

		await page.goto(`${UI}/admin/settings/integrations`);
		await expect(page.getByRole('heading', { level: 2, name: 'Integrations and API' })).toBeVisible();
		await expect(page.locator('#api-tokens')).toBeVisible();
		await expect(page.locator('#webhooks')).toHaveCount(0);
		await expect(page.locator('#caller-lookup')).toHaveCount(0);
		await expect(page.locator('#mobile-push')).toHaveCount(0);
		await expect(page.locator('#click-to-call')).toHaveCount(0);

		await page.goto(`${UI}/admin/settings/logs?log=events`);
		await expect(page.getByRole('heading', { level: 3, name: 'Audit log' })).toBeVisible();
		await expect(page.locator('#event-log')).toHaveCount(0);
		await expect(page.getByRole('group', { name: 'Which log' })).toHaveCount(0);
		await expect(page.locator('#logs-more')).toHaveCount(0);

		const side = page.getByRole('navigation', { name: 'Settings', exact: true });
		await expect(side.getByRole('link')).toHaveText(['Integrations and API', 'Logs']);
		expect(asked).toEqual([]);
	});
});

/** Opens every More of the page, so the lists in them are measured too */
async function openAllMore(page: import('@playwright/test').Page) {
	await page.evaluate(() => {
		for (const d of document.querySelectorAll('.settings-unified details'))
			(d as HTMLDetailsElement).open = true;
	});
}

/** Lists and groups that reach past the form column, and tables other than the one that compares sizes */
async function outsideTheColumn(page: import('@playwright/test').Page) {
	return page.evaluate(() => {
		const main = document.querySelector('.settings-unified');
		if (!main) return ['no section'];
		const reading = 720;
		const left = main.getBoundingClientRect().left;
		const limit = Math.min(left + reading, document.documentElement.clientWidth) + 1;
		const wide: string[] = [];
		for (const el of main.querySelectorAll('ul.list, .settings-group, details.disclosure')) {
			const r = el.getBoundingClientRect();
			if (r.width && r.right > limit) {
				wide.push(`${el.id || el.getAttribute('aria-label') || el.className} ends at ${Math.round(r.right)}`);
			}
		}
		for (const table of main.querySelectorAll('table')) {
			const name =
				table.querySelector('caption')?.textContent?.trim() ?? table.getAttribute('aria-label') ?? '';
			if (name !== 'What the data takes') wide.push(`table ${name}`);
		}
		if (document.documentElement.scrollWidth > document.documentElement.clientWidth + 1)
			wide.push('page scrolls sideways');
		return wide;
	});
}

for (const viewport of [DESKTOP, PHONE]) {
	test.describe(`Lists inside the column at ${viewport.width}`, () => {
		test.use({ viewport });

		test('Sign-in and security and Backup and updates show their lists as rows inside the column', async ({
			page
		}) => {
			for (const route of ['/admin/settings/security', '/admin/settings/backup']) {
				await page.goto(`${UI}${route}`);
				await expect(page.locator('.settings-unified ul.list').first()).toBeVisible();
				await openAllMore(page);
				await page.waitForLoadState('networkidle');
				expect(await outsideTheColumn(page), route).toEqual([]);
			}
			// The providers and the addresses are rows with their state, read in full
			await page.goto(`${UI}/admin/settings/security`);
			const providers = page.getByRole('list', { name: 'Identity providers' });
			await expect(providers.getByRole('listitem').filter({ hasText: 'Fernhill Login' })).toBeVisible();
			const addresses = page.getByRole('list', { name: 'Blocked and allowed addresses' });
			await expect(addresses.getByRole('listitem').first()).toContainText(/Ends|Never ends/);
		});
	});
}

test.describe('Phone width (390x844)', () => {
	test.use({ viewport: PHONE });

	test('rebuilt Settings pages switch via native select, have no overflow, and pass axe in light and dark', async ({
		page
	}) => {
		await page.goto(`${UI}/admin/settings/security`);
		const picker = page.getByRole('combobox', { name: 'Settings section', exact: true });
		await expect(picker).toBeVisible();
		await expect(page.locator('#signin-methods')).toBeVisible();
		await expectNoAxeViolations(page);

		await picker.selectOption({ label: 'Backup and updates' });
		await expect(page).toHaveURL(/\/admin\/settings\/backup$/);
		await expect(page.locator('#backups-list')).toBeVisible();
		await expectNoAxeViolations(page);

		await page.emulateMedia({ colorScheme: 'dark' });
		await expectNoAxeViolations(page);
	});
});
