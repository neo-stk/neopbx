/**
 * Incoming calls against a seeded server (.github/test-stack/up.sh): the
 * overview "what happens when someone calls" with a path per number, its
 * filters in the address, adding a range of numbers, one number's page
 * where the path changes in place with a live preview and is saved through
 * the routes the product has, a menu's keys changed from there, deleting a
 * number, what a department role sees, the phone width, and that the pages
 * do not ask the server again and again.
 *
 * The seeded lines are off, so the tests bring a line of their own that
 * takes calls (on an address of the documentation range; the stack runs
 * without Asterisk, so nothing is dialled) with numbers from
 * +49 30 23125 72x, and remove it again.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test incoming
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { write, type ApiSession } from '../stack.ts';
import {
	bodyOf,
	confirm,
	dialog,
	listOf,
	nextRequest,
	open,
	ownerApi,
	removeNumbers,
	removeTrunk
} from '../calling/actions.ts';
import { UI } from '../roles.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const LINE = 'E2E incoming line';
const PREFIX = '+49302312572';

interface Made {
	api: ApiSession;
	trunk: string;
	clara: string;
	mira: string;
	menu: string;
	dids: Record<string, string>;
}

async function idOf(api: ApiSession, url: string, number: string): Promise<string> {
	const x = (await listOf(api, url)).find((r) => r.number === number);
	if (!x) throw new Error(`no ${number} in ${url}`);
	return x.id;
}

async function cleanUp(api: ApiSession) {
	await removeNumbers(api, PREFIX);
	await removeTrunk(api, LINE);
	for (const m of await listOf(api, '/api/ivr-menus'))
		if (m.name === 'E2E menu') await write(api, 'DELETE', `/api/ivr-menus/${m.id}`);
}

/** A line that takes calls, a menu of its own and three numbers on the line */
async function setUp(baseURL: string): Promise<Made> {
	const api = await ownerApi(baseURL);
	await cleanUp(api);
	const trunk = await write<{ id: string }>(api, 'POST', '/api/trunks', {
		name: LINE,
		template_id: 'generic',
		transport: 'udp',
		// No call goes out over it, so other files see the lines for emergency calls as seeded
		outbound: false,
		settings: { mode: 'address', host: '192.0.2.30' }
	});
	const clara = await idOf(api, '/api/extensions', '200');
	const mira = await idOf(api, '/api/extensions', '300');
	const menu = await write<{ id: string }>(api, 'POST', '/api/ivr-menus', {
		number: '879',
		name: 'E2E menu',
		options: [{ key: '1', action: 'destination', destination: { kind: 'extension', id: clara } }],
		timeout_destination: { kind: 'extension', id: clara }
	});
	const dids: Record<string, string> = {};
	const add = async (n: string, body: Record<string, unknown>) => {
		const d = await write<{ id: string }>(api, 'POST', '/api/dids', {
			number: PREFIX + n,
			trunk_id: trunk.id,
			...body
		});
		dids[n] = d.id;
	};
	await add('0', { name: 'E2E main', destination: { kind: 'ivr_menu', id: menu.id } });
	await add('1', { name: 'E2E Clara', destination: { kind: 'extension', id: clara } });
	await add('2', { name: 'E2E spare' });
	return { api, trunk: trunk.id, clara, mira, menu: menu.id, dids };
}

const numberRow = (page: Page, digits: string) => page.getByRole('link', { name: new RegExp(digits) });

async function openNumber(page: Page, id: string | undefined, heading: string) {
	if (!id) throw new Error(`no number made for ${heading}`);
	const [number, path] = await Promise.all([
		page.waitForResponse(`**/api/dids/${id}`),
		page.waitForResponse(`**/api/incoming-paths/${id}`),
		page.goto(`${UI}/admin/incoming-calls/numbers/${id}`)
	]);
	expect(number.ok(), `number: ${number.status()}`).toBe(true);
	expect(path.ok(), `incoming path: ${path.status()}`).toBe(true);
	await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible();
}

test.describe('Incoming calls as the owner', () => {
	let made: Made;
	test.beforeAll(async ({ baseURL }) => {
		made = await setUp(baseURL!);
	});
	test.afterAll(async () => {
		await cleanUp(made.api);
	});

	test('says per number what happens when someone calls, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls?q=2312572', 'Numbers');
		const main = numberRow(page, '\\+49 30 23125 720');
		await expect(main).toContainText('E2E main');
		await expect(main).toContainText('E2E menu');
		await expect(main).toContainText('1Clara Fernhill 200');
		const clara = numberRow(page, '\\+49 30 23125 721');
		await expect(clara).toContainText(/Clara Fernhill 200/);
		await expect(numberRow(page, '\\+49 30 23125 722')).toContainText('Not set, calls are refused');
		// Each line is one sentence for screen readers
		await expect(main.getByText('Always: E2E menu, 1 for Clara Fernhill 200')).toBeAttached();
		await expectNoAxeViolations(page);
	});

	test('the seeded lines are off, and their numbers say so', async ({ page }) => {
		await open(page, '/admin/incoming-calls?q=23125001', 'Numbers');
		await expect(numberRow(page, '\\+49 30 23125 001')).toContainText('Line off, calls are refused');
	});

	test('the department filter is in the address', async ({ page }) => {
		await open(page, '/admin/incoming-calls', 'Numbers');
		await page.getByRole('combobox', { name: 'Department' }).selectOption({ label: 'Sales' });
		await expect(page).toHaveURL(/department=\d+/);
		await expect(numberRow(page, '\\+49 30 23125 100')).toBeVisible();
		await expect(numberRow(page, '\\+49 30 23125 001')).toHaveCount(0);
		await page.getByRole('button', { name: 'Clear filters' }).click();
		await expect(numberRow(page, '\\+49 30 23125 001')).toBeVisible();
		await page.goto(`${UI}/numbers?q=2312572`);
		await expect(page).toHaveURL(/\/admin\/incoming-calls\?q=2312572$/);
		await expect(numberRow(page, '\\+49 30 23125 720')).toBeVisible();
	});

	test('adds a range of numbers in one go, and refuses one the wrong way round', async ({ page }) => {
		await open(page, '/admin/incoming-calls', 'Numbers');
		await page.getByRole('button', { name: 'Add numbers' }).click();
		const sheet = dialog(page, 'Add numbers');
		await sheet.getByRole('button', { name: 'A range' }).click();
		await sheet.getByLabel(/^From/).fill('+493023125729');
		await sheet.getByLabel(/^To/).fill('+493023125727');
		await sheet.getByRole('button', { name: 'Add numbers' }).click();
		await expect(sheet.getByText('The first number must not be above the last.')).toBeVisible();
		await sheet.getByLabel(/^From/).fill('+49 30 23125 727');
		await sheet.getByLabel(/^To/).fill('+49 30 23125 729');
		await expect(sheet.getByText('3 numbers will be added.')).toBeVisible();
		await sheet.getByLabel(/^Line/).selectOption({ label: LINE });
		// Only a number with a name has one to show on ringing phones (#2663)
		const shown = sheet.getByRole('combobox', { name: 'On ringing phones' });
		await expect(shown).toHaveCount(0);
		await sheet.getByLabel(/^Name/).fill('Block');
		await shown.selectOption('The caller, then the name');
		const sent = nextRequest(page, 'POST', /^\/api\/dids\/range$/);
		await sheet.getByRole('button', { name: 'Add numbers' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			first: '+493023125727',
			last: '+493023125729',
			show_name: 'after'
		});
		await page.getByRole('searchbox', { name: 'Search numbers' }).fill('2312572');
		await expect(numberRow(page, '\\+49 30 23125 72[7-9]')).toHaveCount(3);
	});

	test('imports numbers from a German spreadsheet and leaves out the refused row', async ({ page }) => {
		await open(page, '/admin/incoming-calls', 'Numbers');
		await page.locator('.page-actions').getByRole('button', { name: 'More', exact: true }).click();
		await page.getByRole('menuitem', { name: 'Import CSV…' }).click();
		const sheet = dialog(page, 'Import numbers');
		await sheet.getByLabel(/^Line/).selectOption({ label: LINE });
		await sheet.getByLabel('CSV file').setInputFiles({
			name: 'nummern.csv',
			mimeType: 'text/csv',
			// Windows-1252, as Excel saves it
			buffer: Buffer.from(
				'Number;Name;Destination\r\n030 23125724;B\xfcro;200\r\n4,93023E+11;;\r\n',
				'latin1'
			)
		});
		await expect(sheet.getByText('1 row is left out. Rows to import: 1.')).toBeVisible();
		await expect(sheet.getByRole('row', { name: /Büro/ }).getByText('200 Clara Fernhill')).toBeVisible();
		await expect(sheet.getByText(/^Number: The spreadsheet rounded this number/)).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Import 1 row' }).click();
		await page.getByRole('searchbox', { name: 'Search numbers' }).fill('23125724');
		await expect(numberRow(page, '\\+49 30 23125 724')).toBeVisible();
	});

	test("a number's page changes where calls go in place, with a preview, and saves it", async ({ page }) => {
		await openNumber(page, made.dids['1'], '+49 30 23125 721');
		const preview = page.getByRole('region', {
			name: /What (happens when someone calls|will happen after saving)/
		});
		await expect(preview).toContainText('Clara Fernhill 200');
		await expectNoAxeViolations(page);

		await page
			.getByRole('combobox', { name: 'Destination' })
			.selectOption({ label: 'Extension 300, Mira Novak' });
		await expect(page.getByRole('heading', { name: 'What will happen after saving' })).toBeVisible();
		await expect(preview).toContainText('Mira Novak 300');
		// The preview saved nothing
		const saved = (await (await made.api.ctx.get(`/api/dids/${made.dids['1']}`)).json()) as {
			data: { destination: { id: string } };
		};
		expect(saved.data.destination.id).toBe(made.clara);

		const sent = nextRequest(page, 'PATCH', /^\/api\/dids\/\d+$/);
		await page.getByRole('button', { name: 'Save path' }).click();
		expect(bodyOf(await sent)).toMatchObject({ destination: { kind: 'extension', id: made.mira } });
		await expect(page.getByRole('heading', { name: 'What happens when someone calls' })).toBeVisible();
		await expect(preview).toContainText('Mira Novak 300');
	});

	test("a menu's keys and where a caller without a key goes are changed from the number", async ({
		page
	}) => {
		await openNumber(page, made.dids['0'], '+49 30 23125 720');
		await page.getByRole('combobox', { name: 'Key 1' }).selectOption({ label: 'Extension 300, Mira Novak' });
		await page.getByRole('spinbutton', { name: 'Seconds to wait for a key' }).fill('8');
		const preview = page.getByRole('region', { name: 'What will happen after saving' });
		await expect(preview).toContainText('1Mira Novak 300');
		const sent = nextRequest(page, 'PATCH', /^\/api\/ivr-menus\/\d+$/);
		await page.getByRole('button', { name: 'Save path' }).click();
		const body = bodyOf(await sent) as {
			options: { key: string; destination: { id: string } }[];
			timeout_seconds: number;
		};
		expect(body.options[0]).toMatchObject({ key: '1', destination: { id: made.mira } });
		expect(body.timeout_seconds).toBe(8);
		await expect(page.getByRole('heading', { name: 'What happens when someone calls' })).toBeVisible();
		const menu = (await (await made.api.ctx.get(`/api/ivr-menus/${made.menu}`)).json()) as {
			data: { timeout_seconds: number };
		};
		expect(menu.data.timeout_seconds).toBe(8);
	});

	test('explains a partial save when the number saves and the destination is refused', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 403: PATCH .*\/api\/ivr-menus\/\d+$|status of 403/);
		await openNumber(page, made.dids['0'], '+49 30 23125 720');
		await page
			.getByRole('combobox', { name: 'Schedule' })
			.selectOption({ label: 'Fernhill IT office hours' });
		await page.getByRole('spinbutton', { name: 'Seconds to wait for a key' }).fill('11');
		await page.route(`**/api/ivr-menus/${made.menu}`, (route) =>
			route.request().method() === 'PATCH'
				? route.fulfill({
						status: 403,
						contentType: 'application/json',
						body: JSON.stringify({
							success: false,
							error: 'You may not change this menu.',
							code: 'forbidden'
						})
					})
				: route.continue()
		);
		await page.getByRole('button', { name: 'Save path' }).click();
		await expect(
			page.getByText('The number was saved, its destination was not: You may not change this menu.')
		).toBeVisible();
		// Restore schedule back to Always open without route interception
		await page.unroute(`**/api/ivr-menus/${made.menu}`);
		await page.getByRole('combobox', { name: 'Schedule' }).selectOption({ label: 'Always open' });
		await page.getByRole('button', { name: 'Save path' }).click();
		await expect(page.getByRole('heading', { name: 'What happens when someone calls' })).toBeVisible();
	});

	test('office hours on a number add the line outside them', async ({ page }) => {
		await openNumber(page, made.dids['1'], '+49 30 23125 721');
		await page
			.getByRole('combobox', { name: 'Schedule' })
			.selectOption({ label: 'Fernhill IT office hours' });
		await page
			.getByRole('combobox', { name: 'Outside office hours' })
			.selectOption({ label: 'Extension 200, Clara Fernhill' });
		const preview = page.getByRole('region', { name: 'What will happen after saving' });
		await expect(preview).toContainText('Outside hours');
		const sent = nextRequest(page, 'PATCH', /^\/api\/dids\/\d+$/);
		await page.getByRole('button', { name: 'Save path' }).click();
		expect(bodyOf(await sent)).toMatchObject({ closed_destination: { kind: 'extension', id: made.clara } });
		await expect(page.getByRole('link', { name: 'Edit office hours' })).toBeVisible();
	});

	test('deletes a number after asking', async ({ page }) => {
		await openNumber(page, made.dids['2'], '+49 30 23125 722');
		await page.getByRole('button', { name: 'Delete…' }).click();
		const [deleted] = await Promise.all([
			page.waitForResponse(`**/api/dids/${made.dids['2']}`),
			confirm(page, 'Delete this number?', 'Delete')
		]);
		expect(deleted.ok(), `delete number: ${deleted.status()}`).toBe(true);
		await expect(page).toHaveURL(/\/admin\/incoming-calls$/);
		expect((await listOf(made.api, '/api/dids?q=23125722')).length).toBe(0);
	});

	test('the pages do not ask the server again and again', async ({ page }) => {
		await page.clock.install();
		const idle = new Map<string, number>();
		let watching = false;
		page.on('request', (r) => {
			if (!watching) return;
			const p = new URL(r.url()).pathname;
			if (p.startsWith('/api/') && p !== '/api/events' && p !== '/api/auth/verify')
				idle.set(p, (idle.get(p) ?? 0) + 1);
		});
		await open(page, '/admin/incoming-calls?q=2312572', 'Numbers');
		await expect(numberRow(page, '\\+49 30 23125 720')).toBeVisible();
		watching = true;
		await sitIdle(page, 15_000);
		watching = false;
		expect([...idle.entries()]).toEqual([]);

		await openNumber(page, made.dids['0'], '+49 30 23125 720');
		await expect(page.getByRole('combobox', { name: 'Key 1' })).toBeVisible();
		watching = true;
		await sitIdle(page, 15_000);
		watching = false;
		expect([...idle.entries()]).toEqual([]);
	});

	test('on a phone the list and a number fit the width', async ({ page }) => {
		await page.setViewportSize({ width: 390, height: 844 });
		await open(page, '/admin/incoming-calls?q=2312572', 'Numbers');
		await expect(numberRow(page, '\\+49 30 23125 720')).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
		await openNumber(page, made.dids['0'], '+49 30 23125 720');
		await expect(page.getByRole('combobox', { name: 'Key 1' })).toBeVisible();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
	});
});

test.describe('Incoming calls for a department role', () => {
	// The other department's number answers 404 on purpose
	test.use({
		role: 'group_admin',
		allowProblems: /http 404: GET .*\/api\/(dids|incoming-paths)\/\d+$|status of 404/
	});

	test("a group admin sees the numbers of Sales only, and not another department's number", async ({
		page,
		baseURL
	}) => {
		await open(page, '/admin/incoming-calls', 'Numbers');
		await expect(numberRow(page, '\\+49 30 23125 100')).toBeVisible();
		await expect(numberRow(page, '\\+49 30 23125 001')).toHaveCount(0);
		const api = await ownerApi(baseURL!);
		const other = await idOf(api, '/api/dids', '+493023125001');
		await open(page, `/admin/incoming-calls/numbers/${other}`, 'Number not found');
	});
});

test.describe('Incoming calls without the permission', () => {
	test.use({ role: 'user' });

	test('a person without number.view is told so', async ({ page }) => {
		await page.goto(`${UI}/admin/incoming-calls`);
		await expect(page.getByRole('heading', { level: 1 })).not.toHaveText('Numbers');
		await expect(page.getByRole('link', { name: /\+49 30 23125/ })).toHaveCount(0);
	});
});
