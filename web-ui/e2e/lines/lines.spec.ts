/**
 * Lines › Providers against a seeded server (.github/test-stack/up.sh,
 * phone engine off): the list with each line's state in words, Add
 * provider from a known provider and by hand, a line's page with its
 * state, Test connection, one Save, where a line made by hand reads the
 * called number, the departments, turning it off and
 * deleting it, what a department role may do, and that the pages follow
 * the live events instead of asking the server again and again. Each test
 * removes what it made. Nothing is dialled and no provider is asked: the
 * stack has no phone engine, and the live events come from a routed
 * socket.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test lines/lines
 */
import type { Page, WebSocketRoute } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { write } from '../stack.ts';
import {
	bodyOf,
	confirm,
	dialog,
	nextRequest,
	open,
	ownerApi,
	pickProvider,
	removeTrunk,
	toast,
	trunkId
} from '../calling/actions.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// One after the other: tests change the seeded lines the others list
test.describe.configure({ mode: 'default' });

const LIST = /^(Lines|Providers)$/;

/** The list row of a line, by its name */
const row = (page: Page, name: string) => page.getByRole('link', { name: new RegExp(`^${name}`) });

/** Counts the API requests by path from now on */
function countRequests(page: Page): Map<string, number> {
	const asked = new Map<string, number>();
	page.on('request', (r) => {
		const path = new URL(r.url()).pathname;
		if (path.startsWith('/api/')) asked.set(path, (asked.get(path) ?? 0) + 1);
	});
	return asked;
}

test.describe('Providers', () => {
	test('sends calls to numbers nobody has to an extension, and back to refusing them (#347)', async ({
		page,
		baseURL
	}) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		await write(api, 'PATCH', `/api/trunks/${id}`, { default_destination: null });
		try {
			await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
			const picker = page.getByRole('combobox', { name: 'Calls to numbers nobody has' });
			await expect(picker).toHaveValue('');
			await picker.selectOption({ label: 'Extension 301, Ben Schulz' });
			const set = nextRequest(page, 'PATCH', /^\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await set)).toMatchObject({ default_destination: { kind: 'extension' } });
			await expect(toast(page, 'Fernhill backup line saved.')).toBeVisible();
			await page.reload();
			await expect(picker.locator('option:checked')).toHaveText('Extension 301, Ben Schulz');
			await picker.selectOption({ label: 'Refuse the call' });
			const back = nextRequest(page, 'PATCH', /^\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await back)).toEqual({ default_destination: null });
		} finally {
			await write(api, 'PATCH', `/api/trunks/${id}`, { default_destination: null });
		}
	});

	test('lists the lines with their state in words, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/lines', LIST);
		await expect(row(page, 'Main line')).toContainText('Off');
		await expect(row(page, 'Main line')).toContainText('Plusnet IPfonie Extended');
		// On, but the test stack runs without the phone engine
		await expect(row(page, 'Fernhill backup line')).toContainText('Not known');
		await expect(row(page, 'Fernhill backup line')).toContainText('The phone engine is off on this server');
		await expect(page.getByRole('button', { name: 'Add provider' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('the provider rows keep to the content column, as the mock-up has them', async ({ page }) => {
		await open(page, '/admin/lines', LIST);
		await expect(row(page, 'Main line')).toBeVisible();
		const list = await page.getByRole('list', { name: 'Providers' }).boundingBox();
		const heading = await page.getByRole('heading', { level: 1 }).boundingBox();
		const tabs = await page.locator('nav.page-tabs').boundingBox();
		expect(list && heading && tabs).toBeTruthy();
		// #881: the rows hung 12 px out of the column on each side
		expect(Math.abs(list!.x - heading!.x)).toBeLessThanOrEqual(1);
		expect(Math.abs(list!.x + list!.width - (tabs!.x + tabs!.width))).toBeLessThanOrEqual(1);
	});

	test('a list that sits idle does not ask the server again and again', async ({ page }) => {
		await page.clock.install();
		const asked = countRequests(page);
		await open(page, '/admin/lines', LIST);
		await expect(row(page, 'Fernhill backup line')).toContainText('Not known');
		const settled = new Map(asked);
		// The page used to ask every 15 seconds for each line's state
		await sitIdle(page, 16_000);
		for (const [path, n] of asked) expect(n - (settled.get(path) ?? 0), path).toBe(0);
		expect(asked.get('/api/trunks/states')).toBe(1);
		expect([...asked.keys()].filter((p) => /\/api\/trunks\/\d+\/status$/.test(p))).toEqual([]);
	});

	test('follows the live events: calls from trunk.calls, the state again after trunk.state', async ({
		page,
		baseURL
	}) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		let socket: WebSocketRoute | null = null;
		await page.routeWebSocket(/\/ws\/console-events/, (ws) => {
			socket = ws;
		});
		// The line is up as the server would say with a phone engine
		let up = {
			trunk_id: id,
			state: 'up',
			reason: 'registered',
			since: new Date().toISOString(),
			since_at_least: false,
			calls_up: 0,
			server: '',
			server_since: null
		};
		await page.route('**/api/trunks/states*', async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { data: { items: { trunk_id: string }[] } };
			body.data.items = body.data.items.map((s) => (s.trunk_id === id ? up : s));
			await route.fulfill({ response: res, json: body });
		});
		const asked = countRequests(page);
		await open(page, '/admin/lines', LIST);
		await expect(row(page, 'Fernhill backup line')).toContainText('Registered');
		await expect(row(page, 'Fernhill backup line')).toContainText('0 calls now');
		await expect.poll(() => socket).not.toBeNull();
		socket!.send(JSON.stringify({ type: 'trunk.calls', trunk: { id, state: 'up', calls_up: 2 } }));
		await expect(row(page, 'Fernhill backup line')).toContainText('2 calls now');
		expect(asked.get('/api/trunks/states')).toBe(1);
		up = { ...up, state: 'down', reason: 'rejected', calls_up: 0 };
		socket!.send(
			JSON.stringify({ type: 'trunk.state', trunk: { id, state: 'down', registration: 'Rejected' } })
		);
		await expect(row(page, 'Fernhill backup line')).toContainText('The provider refused the sign-in');
		expect(asked.get('/api/trunks/states')).toBe(2);
	});

	test('offers the internet protocol of a line while the server speaks IPv6, and saves it (#2657)', async ({
		page,
		baseURL
	}) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		// The setting itself needs a restart of Asterisk, which other tests
		// share: the page is told that IPv6 is on
		let on = false;
		await page.route('**/api/settings/network', async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as { data: { sip_ipv6: string } };
			body.data.sip_ipv6 = on ? 'on' : 'off';
			await route.fulfill({ response: res, json: body });
		});
		const choice = page.getByRole('combobox', { name: /^Internet protocol/ });
		await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
		await expect(page.getByRole('combobox', { name: 'Calls to numbers nobody has' })).toBeVisible();
		await expect(choice).toHaveCount(0);
		on = true;
		await page.reload();
		try {
			await expect(choice.locator('option:checked')).toHaveText('Automatic');
			await choice.selectOption({ label: 'IPv4' });
			const set = nextRequest(page, 'PATCH', /^\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			const body = bodyOf(await set) as { settings?: object; inputs?: object };
			expect(body.settings ?? body.inputs).toMatchObject({ ip_version: 'ipv4' });
			await expect(toast(page, 'Fernhill backup line saved.')).toBeVisible();
			await page.reload();
			await expect(choice.locator('option:checked')).toHaveText('IPv4');
		} finally {
			await choice.selectOption({ label: 'Automatic' });
			await page.getByRole('button', { name: 'Save changes' }).click();
			await expect(toast(page, 'Fernhill backup line saved.')).toBeVisible();
		}
	});

	test('adds a line from a known provider with only the fields the provider names', async ({
		page,
		baseURL
	}) => {
		const name = 'Plusnet basic e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		try {
			await open(page, '/admin/lines', LIST);
			await page.getByRole('button', { name: 'Add provider' }).click();
			const sheet = dialog(page, 'Add provider');
			await expect(sheet.getByText('Step 1 of 2: the provider')).toBeVisible();
			await expect(sheet.getByLabel('Country')).toHaveValue('DE');
			await pickProvider(page, 'plusnet basic', /IPfonie Basic/);
			await expect(sheet.getByLabel('SIP user name')).toBeVisible();
			await expect(sheet.getByLabel('SIP password')).toBeVisible();
			await expect(sheet.getByLabel(/^Phone numbers/)).toBeVisible();
			// The template names no proxy and no domain, so the sheet asks for neither
			await expect(sheet.getByLabel('Outbound proxy')).toHaveCount(0);
			await expect(sheet.getByLabel('SIP domain')).toHaveCount(0);
			await expect(sheet.getByText('Leave the SIP proxy field empty in the standard setup.')).toBeVisible();
			await expectNoAxeViolations(page);

			await sheet.getByLabel('Name', { exact: true }).fill(name);
			// A missing login is named before anything is sent
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(sheet.getByText('This field is needed.').first()).toBeVisible();

			await sheet.getByLabel('SIP user name').fill('3023125');
			await sheet.getByLabel('SIP password').fill('e2e-not-a-login');
			await sheet.getByLabel(/^Phone numbers/).fill('+49 30 23125 600\n+49 30 23125-601');
			const sent = nextRequest(page, 'POST', /^\/api\/trunks$/);
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			expect(bodyOf(await sent)).toEqual({
				name,
				template_id: 'plusnet-ipfonie-basic',
				variant: 'registration',
				transport: 'udp',
				inputs: { login: '3023125' },
				password: 'e2e-not-a-login',
				numbers: ['+493023125600', '+493023125601'],
				main_number: '+493023125600'
			});
			await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
			await expect(toast(page, `${name} added.`)).toBeVisible();
			await expect(page.getByText('+49 30 23125 601')).toBeVisible();
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('the steps of Add provider go on at the next field with the keyboard', async ({ page }) => {
		await open(page, '/admin/lines', LIST);
		await page.getByRole('button', { name: 'Add provider' }).focus();
		await page.keyboard.press('Enter');
		const sheet = dialog(page, 'Add provider');
		const search = sheet.getByRole('searchbox', { name: 'Search providers' });
		await expect(search).toBeFocused();
		await page.keyboard.type('plusnet basic');
		await page.keyboard.press('Tab');
		await expect(sheet.getByRole('button', { name: /IPfonie Basic/ })).toBeFocused();
		await page.keyboard.press('Enter');
		await expect(sheet.getByLabel('Name', { exact: true })).toBeFocused();
		await sheet.getByRole('button', { name: 'Back' }).focus();
		await page.keyboard.press('Enter');
		await expect(search).toBeFocused();
		await page.keyboard.press('Escape');
		await expect(page.getByRole('button', { name: 'Add provider' })).toBeFocused();
	});

	test('finds a provider by the names people know it by, and keeps the way to set one up by hand', async ({
		page
	}) => {
		await open(page, '/admin/lines', LIST);
		await page.getByRole('button', { name: 'Add provider' }).click();
		const sheet = dialog(page, 'Add provider');
		const search = sheet.getByRole('searchbox', { name: 'Search providers' });
		const providers = sheet.getByRole('list', { name: 'Providers', exact: true });
		// The server's country first, with every template of it
		await expect(sheet.getByLabel('Country')).toHaveValue('DE');
		await search.fill('magentazuhause regio');
		await expect(providers.getByRole('button')).toHaveCount(1);
		await expect(
			providers.getByRole('button', { name: /Deutsche Telekom.*MagentaZuhause Regio/ })
		).toBeVisible();
		await expect(sheet.getByRole('status').filter({ hasText: 'found' })).toHaveText('1 provider found.');
		await search.fill('magentazuhause');
		await expect(providers.getByRole('button', { name: /^Deutsche Telekom/ })).toHaveCount(2);
		await expect(sheet.getByRole('status').filter({ hasText: 'found' })).toHaveText('2 providers found.');
		await search.fill('qsc');
		await expect(providers.getByRole('button', { name: /^Plusnet/ })).toHaveCount(3);
		await search.fill('1und1');
		await expect(providers.getByRole('button', { name: /^1&1 DSL and Glasfaser/ })).toBeVisible();
		await search.fill('no such provider');
		await expect(sheet.getByText('No provider fits the search.')).toBeVisible();
		await expect(sheet.getByRole('button', { name: /My provider is not listed/ })).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: /My provider is not listed/ }).click();
		await expect(sheet.getByLabel('Server', { exact: true })).toBeVisible();
	});

	test('sets up an account with one login per number as one line per number', async ({ page, baseURL }) => {
		const base = 'One per number e2e';
		const names = [`${base} +493023125620`, `${base} +493023125621`];
		const api = await ownerApi(baseURL!);
		for (const n of names) await removeTrunk(api, n);
		try {
			await open(page, '/admin/lines', LIST);
			await page.getByRole('button', { name: 'Add provider' }).click();
			const sheet = dialog(page, 'Add provider');
			await pickProvider(page, '1und1', /DSL and Glasfaser/);
			// How it connects, in plain words, encrypted first
			await expect(sheet.getByRole('radio', { name: /Encrypted, calls too/ })).toBeChecked();
			await expect(sheet.getByRole('radio', { name: /Not encrypted, over UDP/ })).toBeVisible();
			await expect(sheet.getByText('so each becomes a line of its own')).toBeVisible();
			await sheet.getByLabel('Name', { exact: true }).fill(base);
			const first = sheet.getByRole('group', { name: 'Number 1' });
			await first.getByLabel('Phone number').fill('+49 30 23125 620');
			await first.getByLabel('Telephony password').fill('e2e-not-a-login-1');
			await sheet.getByRole('button', { name: 'Add another number' }).click();
			const second = sheet.getByRole('group', { name: 'Number 2' });
			await expect(second.getByLabel('Phone number')).toBeFocused();
			// The same number twice and a missing password are named before anything is sent
			await second.getByLabel('Phone number').fill('+49 30 23125 620');
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(second.getByText('This number is in the list twice.')).toBeVisible();
			await expect(second.getByText('This field is needed.')).toBeVisible();
			await expectNoAxeViolations(page);

			await second.getByLabel('Phone number').fill('+49 30 23125 621');
			await second.getByLabel('Telephony password').fill('e2e-not-a-login-2');
			const sent: Record<string, unknown>[] = [];
			page.on('request', (r) => {
				if (r.method() === 'POST' && new URL(r.url()).pathname === '/api/trunks') sent.push(bodyOf(r));
			});
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(toast(page, '2 lines added.')).toBeVisible();
			expect(sent).toEqual([
				{
					name: names[0],
					template_id: '1und1-dsl',
					variant: 'registration',
					transport: 'tls',
					inputs: {},
					password: 'e2e-not-a-login-1',
					numbers: ['+493023125620'],
					main_number: '+493023125620'
				},
				{
					name: names[1],
					template_id: '1und1-dsl',
					variant: 'registration',
					transport: 'tls',
					inputs: {},
					password: 'e2e-not-a-login-2',
					numbers: ['+493023125621'],
					main_number: '+493023125621'
				}
			]);
			// Several lines stay in the list
			await expect(page.getByRole('heading', { level: 1, name: LIST })).toBeVisible();
			for (const n of names) await expect(row(page, n.replace('+', '\\+'))).toBeVisible();
		} finally {
			for (const n of names) await removeTrunk(api, n);
		}
	});

	test('sets up an account with one login per block as one line per block', async ({ page, baseURL }) => {
		const base = 'One per block e2e';
		const names = [`${base} +493023125630`, `${base} +493023125640`];
		const api = await ownerApi(baseURL!);
		for (const n of names) await removeTrunk(api, n);
		try {
			await open(page, '/admin/lines', LIST);
			await page.getByRole('button', { name: 'Add provider' }).click();
			const sheet = dialog(page, 'Add provider');
			await pickProvider(page, 'plusnet extended', /IPfonie Extended$/);
			await expect(sheet.getByText('Each block of numbers signs in with its own login')).toBeVisible();
			await sheet.getByLabel('Name', { exact: true }).fill(base);
			// One password for the account, one login per block
			await sheet.getByLabel('SIP password').fill('e2e-not-a-login');
			const first = sheet.getByRole('group', { name: 'Block 1' });
			await first.getByLabel('First number').fill('+49 30 23125 630');
			await first.getByLabel('Last number').fill('+49 30 23125 639');
			await first.getByLabel('SIP user name').fill('0302312563');
			await sheet.getByRole('button', { name: 'Add another block' }).click();
			const second = sheet.getByRole('group', { name: 'Block 2' });
			await expect(second.getByLabel('First number')).toBeFocused();
			// A block that ends before it starts is named before anything is sent
			await second.getByLabel('First number').fill('+49 30 23125 640');
			await second.getByLabel('Last number').fill('+49 30 23125 631');
			await second.getByLabel('SIP user name').fill('0302312564');
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(second.getByText('The first number must not be above the last.')).toBeVisible();
			await expectNoAxeViolations(page);

			await second.getByLabel('Last number').fill('+49 30 23125 649');
			const sent: Record<string, unknown>[] = [];
			page.on('request', (r) => {
				if (r.method() === 'POST' && new URL(r.url()).pathname === '/api/trunks') sent.push(bodyOf(r));
			});
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(toast(page, '2 lines added.')).toBeVisible();
			const ten = (from: number) => Array.from({ length: 10 }, (_, i) => `+493023125${from + i}`);
			expect(sent).toEqual(
				[630, 640].map((from, i) => ({
					name: names[i],
					template_id: 'plusnet-ipfonie-extended',
					variant: 'ipfonie-domain',
					transport: 'udp',
					inputs: { login: `03023125${from / 10}` },
					password: 'e2e-not-a-login',
					numbers: ten(from),
					main_number: `+493023125${from}`
				}))
			);
			for (const n of names) await expect(row(page, n.replace('+', '\\+'))).toBeVisible();
		} finally {
			for (const n of names) await removeTrunk(api, n);
		}
	});

	test('switches a line over to one registration for its whole block', async ({ page, baseURL }) => {
		const name = 'Block e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		try {
			await write(api, 'POST', '/api/trunks', {
				name,
				template_id: 'telekom-deutschlandlan',
				variant: 'bulk-registration',
				transport: 'tls',
				password: 'e2e-not-a-login',
				inputs: { login: '+493023125650', auth_login: 'line@example.net', bulk_registration: false }
			});
			await open(page, `/admin/lines/providers/${await trunkId(api, name)}`, name);
			const block = page.getByLabel('Register all numbers at once');
			await expect(block).not.toBeChecked();
			await block.check();
			const sent = nextRequest(page, 'PATCH', /\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await sent)).toEqual({
				inputs: expect.objectContaining({ login: '+493023125650', bulk_registration: true })
			});
			await expect(toast(page, `${name} saved.`)).toBeVisible();
			await page.reload();
			await expect(block).toBeChecked();
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('adds a line by hand and refuses a port that is none', async ({ page, baseURL }) => {
		const name = 'Generic e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		try {
			await open(page, '/admin/lines', LIST);
			await page.getByRole('button', { name: 'Add provider' }).click();
			const sheet = dialog(page, 'Add provider');
			await sheet.getByRole('button', { name: /My provider is not listed/ }).click();
			await sheet.getByLabel('Name', { exact: true }).fill(name);
			await sheet.getByRole('radio', { name: /By address/ }).check();
			await sheet.getByLabel('Server', { exact: true }).fill('192.0.2.40');
			await sheet.getByLabel('Port', { exact: true }).fill('99999');
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			await expect(sheet.getByText('Enter a port from 1 to 65535.')).toBeVisible();
			await sheet.getByLabel('Port', { exact: true }).fill('5070');
			const sent = nextRequest(page, 'POST', /^\/api\/trunks$/);
			await sheet.getByRole('button', { name: 'Add provider' }).click();
			const body = bodyOf(await sent);
			expect(body.template_id).toBe('generic');
			expect(body.settings).toMatchObject({ mode: 'address', host: '192.0.2.40', port: 5070 });
			await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
			await expect(page.getByText('192.0.2.40:5070')).toBeVisible();
			await expect(page.getByText('Set up by hand')).toBeVisible();
		} finally {
			await removeTrunk(api, name);
		}
	});
});

test.describe("A line's page", () => {
	test('shows the state, says plainly why the test could not run, and axe finds nothing', async ({
		page,
		baseURL
	}) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
		const band = page.getByRole('status').filter({ hasText: 'Not known' });
		await expect(band).toContainText('The phone engine is off on this server.');
		const sent = nextRequest(page, 'POST', /\/api\/trunks\/\d+\/test$/);
		await band.getByRole('button', { name: 'Test connection' }).click();
		await sent;
		await expect(band).toContainText(
			'The phone engine is off on this server, so the line could not be tested.'
		);
		await expect(page.getByRole('heading', { name: 'What happened lately' })).toBeVisible();
		await expect(page.getByText('No changes yet.')).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a test while the line signs in says when to try again, as no failure', async ({
		page,
		baseURL,
		problems
	}) => {
		problems.allow.push(/http 409: POST .*\/api\/trunks\/\d+\/test|status of 409/);
		const words =
			'This line is signing in with its provider. Try again once the provider has answered, in a minute at the latest.';
		await page.route(/\/api\/trunks\/\d+\/test$/, (route) =>
			route.fulfill({
				status: 409,
				headers: { 'Retry-After': '64' },
				json: { success: false, error: words, code: 'trunk_sign_in_under_way' }
			})
		);
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
		const band = page.getByRole('status').filter({ hasText: 'Not known' });
		await band.getByRole('button', { name: 'Test connection' }).click();
		const line = band.locator('.test-line');
		await expect(line).toHaveText(words);
		await expect(line).toHaveClass(/is-neutral/);
	});

	test('the old address of a trunk opens its page', async ({ page, baseURL }) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		await open(page, `/trunks/${id}`, 'Fernhill backup line');
		await expect(page).toHaveURL(new RegExp(`/admin/lines/providers/${id}$`));
	});

	test('one Save sends only what changed', async ({ page, baseURL }) => {
		const name = 'Save me e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		const t = await write<{ id: string }>(api, 'POST', '/api/trunks', {
			name,
			template_id: 'generic',
			transport: 'udp',
			settings: { mode: 'address', host: '192.0.2.42' }
		});
		try {
			await open(page, `/admin/lines/providers/${t.id}`, name);
			await page.getByLabel('Calls at once').fill('4');
			await page.getByLabel('Outgoing number').fill('+49 30 23125 100');
			await expect(page.getByText('Unsaved changes')).toBeVisible();
			const sent = nextRequest(page, 'PATCH', /\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await sent)).toEqual({ call_limit: 4, main_number: '+493023125100' });
			await expect(toast(page, `${name} saved.`)).toBeVisible();
			await page.getByLabel('Calls at once').fill('x');
			await page.getByRole('button', { name: 'Save changes' }).click();
			await expect(page.getByText('Enter 0 to 10000.')).toBeVisible();
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('a line made by hand reads the called number where the person picks', async ({ page, baseURL }) => {
		const name = 'Called from e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		const t = await write<{ id: string }>(api, 'POST', '/api/trunks', {
			name,
			template_id: 'generic',
			transport: 'udp',
			settings: { mode: 'address', host: '192.0.2.43' }
		});
		try {
			await open(page, `/admin/lines/providers/${t.id}`, name);
			const place = page.getByLabel('Called number from');
			await expect(place).toHaveValue('');
			await place.selectOption({ label: 'P-Called-Party-ID' });
			const sent = nextRequest(page, 'PATCH', /\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await sent)).toMatchObject({
				settings: { host: '192.0.2.43', inbound_source: 'header', inbound_header: 'P-Called-Party-ID' }
			});
			await expect(toast(page, `${name} saved.`)).toBeVisible();
			await page.reload();
			await expect(page.getByLabel('Called number from')).toHaveValue('called_party');
			// Without a phone engine no call was seen, so there is nothing to list.
			await expect(page.getByText('Where the last calls carried the called number')).toHaveCount(0);
			await expectNoAxeViolations(page);
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('a line made by hand gets a second server, and its page and Home say when it runs there (#213)', async ({
		page,
		baseURL
	}) => {
		const name = 'Second server e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		const t = await write<{ id: string }>(api, 'POST', '/api/trunks', {
			name,
			template_id: 'generic',
			transport: 'udp',
			password: crypto.randomUUID(),
			settings: { mode: 'register', host: '192.0.2.44', username: '493023125044' }
		});
		try {
			await open(page, `/admin/lines/providers/${t.id}`, name);
			await expect(page.getByLabel('Register at the second server')).toHaveCount(0);
			await page.getByLabel(/^Second server/).fill('192.0.2.45');
			await page.getByLabel('Port of the second server').fill('5070');
			await page.getByLabel('Outbound proxy', { exact: true }).fill('192.0.2.46');
			await page.getByLabel('Port of the outbound proxy').fill('5080');
			await page.getByLabel('Register at the second server').selectOption({ label: 'Always' });
			const sent = nextRequest(page, 'PATCH', /\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await sent)).toMatchObject({
				settings: {
					host: '192.0.2.44',
					outbound_proxy: '192.0.2.46',
					outbound_proxy_port: 5080,
					second_server: { host: '192.0.2.45', port: 5070, register: 'always' }
				}
			});
			await expect(toast(page, `${name} saved.`)).toBeVisible();
			await page.reload();
			await expect(page.getByLabel(/^Second server/)).toHaveValue('192.0.2.45');
			await expect(page.getByLabel('Register at the second server')).toHaveValue('always');

			// The stack has no phone engine: the state of a line that moved,
			// as the server answers it
			const since = '2027-03-03T09:02:00.000Z';
			await page.route(/\/api\/trunks\/\d+\/status$/, async (route) => {
				const res = await route.fetch();
				const body = (await res.json()) as { data: Record<string, unknown> };
				Object.assign(body.data, {
					state: 'up',
					reason: 'registered',
					since,
					since_at_least: false,
					server: 'second',
					server_since: since
				});
				await route.fulfill({ response: res, body: JSON.stringify(body) });
			});
			await page.reload();
			await expect(page.getByRole('status').filter({ hasText: 'On the second server since' })).toBeVisible();
			await expectNoAxeViolations(page);

			await page.route('**/api/console/home', async (route) => {
				const res = await route.fetch();
				const body = (await res.json()) as { data: { attention: unknown[] } };
				body.data.attention.unshift({
					kind: 'lines_on_second_server',
					severity: 'warning',
					count: 1,
					href: `/admin/lines/providers/${t.id}`,
					details: { name, names: name, since }
				});
				await route.fulfill({ response: res, body: JSON.stringify(body) });
			});
			await open(page, '/admin', 'Home');
			const item = page.getByRole('main').getByText(`${name} runs on its second server`);
			await expect(item).toBeVisible();
			await expect(page.getByRole('main')).toContainText(
				'The first server stopped taking the sign-in. The line moves back once it takes it again. On the second server since'
			);
			await expectNoAxeViolations(page);
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('a line made by hand changes its From domain on its page, as set when it was added', async ({
		page,
		baseURL
	}) => {
		const name = 'From domain e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		const t = await write<{ id: string }>(api, 'POST', '/api/trunks', {
			name,
			template_id: 'generic',
			transport: 'udp',
			settings: { mode: 'address', host: '192.0.2.46', from_domain: 'sip.provider.example' }
		});
		try {
			await open(page, `/admin/lines/providers/${t.id}`, name);
			const field = page.getByLabel('From domain');
			await expect(field).toHaveValue('sip.provider.example');
			await field.fill('voice.provider.example');
			const sent = nextRequest(page, 'PATCH', /\/api\/trunks\/\d+$/);
			await page.getByRole('button', { name: 'Save changes' }).click();
			expect(bodyOf(await sent)).toMatchObject({
				settings: { host: '192.0.2.46', from_domain: 'voice.provider.example' }
			});
			await expect(toast(page, `${name} saved.`)).toBeVisible();
			await page.reload();
			await expect(page.getByLabel('From domain')).toHaveValue('voice.provider.example');
			await expectNoAxeViolations(page);
		} finally {
			await removeTrunk(api, name);
		}
	});

	test('departments and their limits are saved and shown', async ({ page, baseURL }) => {
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		try {
			await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
			await expect(page.getByText(/No department chosen/)).toBeVisible();
			await page.getByRole('button', { name: 'Change', exact: true }).click();
			const sheet = dialog(page, 'Departments and call limits');
			await sheet.getByRole('checkbox', { name: 'Sales' }).check();
			await sheet.getByLabel('Call limit of Sales').fill('3');
			const sent = nextRequest(page, 'PUT', /\/api\/trunks\/\d+\/departments$/);
			await sheet.getByRole('button', { name: 'Save' }).click();
			const body = bodyOf(await sent) as { departments: { department_id: string; call_limit: number }[] };
			expect(body.departments).toHaveLength(1);
			expect(body.departments[0]!.call_limit).toBe(3);
			await expect(page.getByRole('listitem').filter({ hasText: 'Sales' })).toContainText('3 calls at once');
		} finally {
			await write(api, 'PUT', `/api/trunks/${id}/departments`, { departments: [] });
		}
	});

	test('turns a line off with its switch and deletes it after asking', async ({ page, baseURL }) => {
		const name = 'Delete me e2e';
		const api = await ownerApi(baseURL!);
		await removeTrunk(api, name);
		const t = await write<{ id: string }>(api, 'POST', '/api/trunks', {
			name,
			template_id: 'generic',
			transport: 'udp',
			settings: { mode: 'address', host: '192.0.2.41' }
		});
		try {
			await open(page, `/admin/lines/providers/${t.id}`, name);
			const on = page.getByRole('checkbox', { name: 'On' });
			await expect(on).toBeChecked();
			await on.click();
			await confirm(page, 'Turn off this line?', 'Turn off');
			await expect(toast(page, `${name} is off.`)).toBeVisible();
			await expect(on).not.toBeChecked();
			await expect(page.getByRole('status').filter({ hasText: 'Off' })).toContainText(
				'This line is turned off and carries no calls.'
			);
			await page.getByRole('button', { name: 'Delete provider' }).click();
			await confirm(page, 'Delete this line?', 'Delete provider');
			await expect(page.getByRole('heading', { level: 1, name: LIST })).toBeVisible();
			await expect(toast(page, `${name} deleted.`)).toBeVisible();
			await expect(row(page, name)).toHaveCount(0);
		} finally {
			await removeTrunk(api, name);
		}
	});

	test("a line's page that sits idle does not ask the server again and again", async ({ page, baseURL }) => {
		await page.clock.install();
		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Fernhill backup line');
		const asked = countRequests(page);
		await open(page, `/admin/lines/providers/${id}`, 'Fernhill backup line');
		await expect(page.getByText('No changes yet.')).toBeVisible();
		const settled = new Map(asked);
		await sitIdle(page, 16_000);
		for (const [path, n] of asked) expect(n - (settled.get(path) ?? 0), path).toBe(0);
		expect(asked.get(`/api/trunks/${id}/status`)).toBe(1);
	});
});

test.describe('Lines for a department role', () => {
	test.use({ role: 'manager' });

	test('a manager sees the lines Support may use and cannot change them', async ({ page, baseURL }) => {
		await open(page, '/admin/lines', LIST);
		await expect(row(page, 'Main line')).toBeVisible();
		// Sales line is for Sales only
		await expect(row(page, 'Sales line')).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add provider' })).toHaveCount(0);
		await expectNoAxeViolations(page);

		const api = await ownerApi(baseURL!);
		const id = await trunkId(api, 'Main line');
		await row(page, 'Main line').click();
		await expect(page).toHaveURL(new RegExp(`/admin/lines/providers/${id}$`));
		await expect(page.getByRole('heading', { level: 1, name: 'Main line' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Test connection' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Delete provider' })).toHaveCount(0);
		await expect(page.getByLabel('Name', { exact: true })).toHaveAttribute('readonly', '');
		await expectNoAxeViolations(page);
	});
});
