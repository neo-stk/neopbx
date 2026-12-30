/**
 * People and one person, as an owner, against the fixture server
 * (NEOPBX_FIXTURES=1): the list says who can be reached, the filters go to
 * the server and into the address, Add a person makes the account, the
 * extension and the desk phone with one request (POST /api/people) and ends
 * with the sign-in link, a refused number or a cancelled step-up makes
 * nothing, the person's page
 * saves only what changed through the old routes, and the abilities of the
 * old account page are still there. The data is tests/fixtures/accounts
 * (people.json, person.json); the steps are in actions.ts.
 */
import type { WebSocketRoute } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import fs from 'node:fs';
import {
	addPerson,
	bodyOf,
	confirm,
	dialog,
	moreAction,
	nextRequest,
	open,
	openPerson,
	rowMenu,
	searchPeople,
	stepUp
} from './actions.ts';
import { sitIdle } from '../idle.ts';

const person = JSON.parse(fs.readFileSync('tests/fixtures/accounts/person.json', 'utf8')) as {
	data: { user: Record<string, unknown> } & Record<string, unknown>;
};
const extension = (
	JSON.parse(fs.readFileSync('tests/fixtures/extensions/extension-of-account.json', 'utf8')) as {
		data: { items: Record<string, unknown>[] };
	}
).data.items[0];

test.skip(process.env.NEOPBX_FIXTURES !== '1', 'the sample data is the fixture server’s');

test.describe('People', () => {
	test('says for each person whether calls reach them, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/people', 'People');
		const rows = page.getByRole('list', { name: 'People' });
		await expect(rows.getByRole('link', { name: /^Lena Hoffmann 400/ })).toContainText('Cannot be reached');
		await expect(rows.getByRole('link', { name: /^Lena Hoffmann/ })).toContainText('Desk phone offline');
		// The state says it once; the line under the name does not repeat it
		const noah = rows.getByRole('link', { name: /^Noah Wolf/ });
		await expect(noah).toContainText('No device');
		await expect(noah).not.toContainText(/No device.*No device/);
		await expect(rows.getByRole('link', { name: /^Jonas Becker 201/ })).toContainText('On a call');
		await expect(rows.getByRole('link', { name: /^Mia Wagner/ })).toContainText('Away');
		await expect(rows.getByRole('link', { name: /^Sara Klein/ })).toContainText('Disabled');
		await expect(page.getByRole('button', { name: 'Cannot be reached (1)' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'No device (1)' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('search and the reach filter go to the server and into the address', async ({ page }) => {
		await open(page, '/admin/people', 'People');
		const searched = nextRequest(page, 'GET', /^\/api\/people$/);
		await searchPeople(page, '400');
		expect(new URL((await searched).url()).searchParams.get('q')).toBe('400');
		await expect(page).toHaveURL(/\/admin\/people\?q=400$/);
		const filtered = nextRequest(page, 'GET', /^\/api\/people$/);
		await page.getByRole('button', { name: /^Cannot be reached/ }).click();
		const query = new URL((await filtered).url()).searchParams;
		expect(query.get('reach')).toBe('unreachable');
		expect(query.get('q')).toBe('400');
		await expect(page).toHaveURL(/reach=unreachable/);
		await expect(page.getByRole('button', { name: /^Cannot be reached/ })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
	});

	test('a page that sits idle does not ask the server again and again', async ({ page }) => {
		await page.clock.install();
		const asked = new Map<string, number>();
		page.on('request', (r) => {
			const path = new URL(r.url()).pathname;
			if (path.startsWith('/api/')) asked.set(path, (asked.get(path) ?? 0) + 1);
		});
		await open(page, '/admin/people', 'People');
		await expect(page.getByRole('link', { name: /^Jonas Becker/ })).toBeVisible();
		const settled = new Map(asked);
		await sitIdle(page, 15_000);
		for (const [path, n] of asked) expect(n - (settled.get(path) ?? 0), path).toBe(0);
		expect(asked.get('/api/people')).toBe(1);
	});

	test('the counts follow a registration on the page, and ask the server when the page cannot know (#814)', async ({
		page
	}) => {
		// The console socket of the fixture server sends nothing: this one
		// sends what the test says
		let socket: WebSocketRoute | undefined;
		await page.routeWebSocket(/\/ws\/console-events/, (ws) => {
			socket = ws;
		});
		const asked: string[] = [];
		page.on('request', (r) => {
			if (new URL(r.url()).pathname === '/api/people') asked.push(r.url());
		});
		const registers = (device: string, extension: string) =>
			socket!.send(
				JSON.stringify({
					type: 'device.registration',
					device: { id: device, extension_id: extension, registered: true }
				})
			);

		// The page holds all nine people: Lena's desk phone registers and
		// the counts change here, without the server
		await open(page, '/admin/people', 'People');
		await expect(page.getByRole('button', { name: 'Cannot be reached (1)' })).toBeVisible();
		await expect.poll(() => socket).toBeTruthy();
		registers('25', '103');
		await expect(page.getByRole('button', { name: 'Cannot be reached (0)' })).toBeVisible();
		await page.waitForTimeout(1500);
		expect(asked).toHaveLength(1);

		// Under the reach filter the counts hold people the list hides: a
		// registration asks the server once, however many come at once
		await page.getByRole('button', { name: /^Cannot be reached/ }).click();
		await expect.poll(() => asked.length).toBe(2);
		const again = nextRequest(page, 'GET', /^\/api\/people$/);
		for (const device of ['21', '22', '23', '24']) registers(device, '999');
		expect(new URL((await again).url()).searchParams.get('reach')).toBe('unreachable');
		await page.waitForTimeout(1500);
		expect(asked).toHaveLength(3);
	});

	test("a person's page sits idle without asking the server again and again", async ({ page }) => {
		await page.clock.install();
		const asked = new Map<string, number>();
		page.on('request', (r) => {
			const path = new URL(r.url()).pathname;
			if (path.startsWith('/api/')) asked.set(path, (asked.get(path) ?? 0) + 1);
		});
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		const settled = new Map(asked);
		await sitIdle(page, 15_000);
		for (const [path, n] of asked) expect(n - (settled.get(path) ?? 0), path).toBe(0);
		expect(asked.get('/api/people/2')).toBe(1);
	});
});

test.describe('The row menu of People (#1244)', () => {
	// The link is refused until the password was proven again
	test.use({ allowProblems: [/http 403: POST .*\/password-link$|status of 403/] });

	test('makes a password link and deletes a person, as the person page does', async ({ page }) => {
		// The fixtures name the signed-in Erika u1 in the session and 1 in the list
		await page.route('**/api/console/bootstrap', async (route) => {
			const response = await route.fetch();
			const json = (await response.json()) as { data: { user: { id: string } } };
			json.data.user.id = '1';
			await route.fulfill({ response, json });
		});
		await open(page, '/admin/people', 'People');
		await rowMenu(page, 'Actions for Noah Wolf', 'Password link…');
		const made = page.waitForResponse(
			(r) =>
				r.request().method() === 'POST' &&
				r.url().endsWith('/api/users/8/password-link') &&
				r.status() === 201
		);
		await stepUp(page, 'correct horse');
		await made;
		const shown = dialog(page, 'Password link');
		await expect(shown).toBeVisible();
		await shown.getByRole('button', { name: 'Done' }).click();
		await expect(shown).toBeHidden();

		const deleted = nextRequest(page, 'DELETE', /^\/api\/users\/8$/);
		await rowMenu(page, 'Actions for Noah Wolf', 'Delete…');
		await confirm(page, 'Delete this account?', 'Delete account');
		await deleted;
		await expect(page.getByText('Noah Wolf deleted.')).toBeVisible();

		// The signed-in person cannot delete themselves from the list
		await page.getByRole('button', { name: 'Actions for Erika Mustermann' }).click();
		await expect(page.getByRole('menuitem', { name: 'Password link…' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Delete…' })).toHaveCount(0);
		await page.keyboard.press('Escape');
		await expectNoAxeViolations(page);
	});
});

test.describe('Add a person', () => {
	test.beforeEach(async ({ page }) => {
		await page.route('**/api/numbers/free?*', (route) =>
			route.fulfill({ json: { success: true, data: { department_id: '1', numbers: ['204'] } } })
		);
		await page.route('**/api/extensions/bulk/check', (route) =>
			route.fulfill({
				json: {
					success: true,
					data: { items: [{ index: 0, number: '204', ok: true, code: '', error: '' }], valid: 1 }
				}
			})
		);
	});

	test('makes the account and the extension with one request and ends with the sign-in link', async ({
		page
	}) => {
		await open(page, '/admin/people', 'People');
		const others: string[] = [];
		page.on('request', (r) => {
			if (r.method() === 'POST' && /\/api\/(users|extensions|devices)$/.test(r.url())) others.push(r.url());
		});
		const person = nextRequest(page, 'POST', /^\/api\/people$/);
		await addPerson(page, { firstName: 'Ida', lastName: 'Krause', email: 'ida@fernhill-it.example' });
		const sent = bodyOf(await person);
		expect(sent).toMatchObject({
			username: 'ida',
			first_name: 'Ida',
			last_name: 'Krause',
			role: 'user',
			extension: { number: '204', desk_phone: false, voicemail: true }
		});
		expect(sent).not.toHaveProperty('password');
		const sheet = dialog(page, 'Ready for Ida Krause');
		await expect(sheet.getByText('Extension 204 created')).toBeVisible();
		// The apps get an invitation; the password link stays for a browser
		await expect(sheet.getByRole('button', { name: 'Invite to the app' })).toBeVisible();
		await expect(
			sheet.getByText('http://localhost:3376/set-password#example-link-token').first()
		).toBeVisible();
		await expect(sheet.getByText(/It works once, until /)).toBeVisible();
		await expectNoAxeViolations(page);

		const invite = nextRequest(page, 'POST', /^\/api\/users\/10\/app-invitations$/);
		await sheet.getByRole('button', { name: 'Invite to the app' }).click();
		expect(bodyOf(await invite)).toEqual({ hours: 24 });
		await expect(
			sheet.getByRole('img', { name: 'QR code of the app invitation for Ida Krause' })
		).toBeVisible();
		await expect(
			sheet.getByText('http://localhost:3376/invite#secret=example-invitation-secret&v=1').first()
		).toBeVisible();
		await expect(sheet.getByText('Install the NeoPBX app on your phone.').first()).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'Print' })).toBeVisible();
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Done' }).click();
		await expect(sheet).toBeHidden();
		expect(others).toEqual([]);
	});

	test('a missing console address leaves a choice to create the account without mail', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 409: POST .*\/api\/people|status of 409/);
		await page.route('**/api/people', (route) => {
			if (route.request().method() !== 'POST' || bodyOf(route.request()).send_mail === false)
				return route.fallback();
			return route.fulfill({
				status: 409,
				json: { success: false, error: 'Set the console address first.', code: 'public_url_required' }
			});
		});
		await open(page, '/admin/people', 'People');
		await addPerson(page, { firstName: 'Ida', lastName: 'Krause', email: 'ida@fernhill-it.example' });
		const sheet = dialog(page, 'Add a person');
		await expect(sheet.getByRole('link', { name: 'Console address' })).toHaveAttribute(
			'href',
			/\/admin\/settings\/server#public-url$/
		);
		await sheet.getByRole('checkbox', { name: /Send by mail/ }).uncheck();
		await sheet.getByRole('button', { name: 'Create person' }).click();
		await expect(dialog(page, 'Ready for Ida Krause')).toBeVisible();
	});

	test('a desk phone asks for the password first, and a cancelled step-up makes nothing', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 403: POST .*\/api\/people|status of 403/);
		let asked = 0;
		await page.route('**/api/people', (route) => {
			if (route.request().method() !== 'POST') return route.fallback();
			asked++;
			return route.fulfill({
				status: 403,
				json: { success: false, error: 'Confirm your password first.', code: 'step_up_required' }
			});
		});
		await open(page, '/admin/people', 'People');
		await addPerson(page, {
			firstName: 'Ida',
			lastName: 'Krause',
			email: 'ida@fernhill-it.example',
			devices: /^Desk phone$/
		});
		const ask = dialog(page, 'Confirm it is you');
		await expect(ask).toBeVisible();
		await ask.getByRole('button', { name: 'Cancel' }).click();
		// The sheet stays as it was, with nothing made: one refused request, no second
		await expect(dialog(page, 'Add a person')).toBeVisible();
		await expect(dialog(page, 'Add a person').getByLabel('First name')).toHaveValue('Ida');
		expect(asked).toBe(1);
	});

	test('a number the server refuses keeps the sheet open and makes no account', async ({ page }) => {
		await page.route('**/api/extensions/bulk/check', (route) =>
			route.fulfill({
				json: {
					success: true,
					data: {
						items: [
							{ index: 0, number: '204', ok: false, code: 'number_taken', error: 'This number is taken.' }
						],
						valid: 0
					}
				}
			})
		);
		await open(page, '/admin/people', 'People');
		let posted = false;
		page.on('request', (r) => {
			if (r.method() === 'POST' && /\/api\/(users|extensions|people)$/.test(r.url())) posted = true;
		});
		await addPerson(page, { firstName: 'Ida', lastName: 'Krause', email: 'ida@fernhill-it.example' });
		const sheet = dialog(page, 'Add a person');
		await expect(sheet.getByText('This number is taken.')).toBeVisible();
		expect(posted).toBe(false);
	});

	test('without a name nothing is sent', async ({ page }) => {
		await open(page, '/admin/people', 'People');
		let posted = false;
		page.on('request', (r) => {
			if (r.method() === 'POST' && /\/api\/(users|people)$/.test(r.url())) posted = true;
		});
		await page.getByRole('button', { name: 'Add a person' }).first().click();
		const sheet = dialog(page, 'Add a person');
		await sheet.getByRole('button', { name: 'Create person' }).click();
		await expect(sheet.getByText('Enter a first or last name.')).toBeVisible();
		expect(posted).toBe(false);
	});
});

test.describe('One person', () => {
	test('shows whether calls reach them, their devices and departments, and axe finds nothing', async ({
		page
	}) => {
		await open(page, '/admin/people', 'People');
		await openPerson(page, 'Jonas Becker');
		await expect(page.getByText('Extension 201', { exact: true })).toBeVisible();
		await expect(page.getByRole('status').filter({ hasText: 'On a call' })).toBeVisible();
		const devices = page.getByRole('list', { name: 'Devices' });
		await expect(devices.getByRole('listitem')).toHaveCount(2);
		await expect(devices.getByText('Online')).toHaveCount(2);
		await expect(page.getByRole('row', { name: /Vertrieb/ })).toContainText('Manager');
		await expectNoAxeViolations(page);
	});

	test('one save sends only what changed, through the account route', async ({ page }) => {
		let extensionPatched = false;
		page.on('request', (r) => {
			if (r.method() === 'PATCH' && /\/api\/extensions\/\d+$/.test(r.url())) extensionPatched = true;
		});
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Email', { exact: true }).fill('jonas.becker@fernhill-it.example');
		const sent = nextRequest(page, 'PATCH', /^\/api\/users\/2$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		const request = await sent;
		// Only the changed field, on the copy the page loaded (#813)
		expect(bodyOf(request)).toEqual({ email: 'jonas.becker@fernhill-it.example' });
		expect(request.headers()['if-match']).toBe(`"${String(person.data.user.updated_at)}"`);
		expect(extensionPatched).toBe(false);
	});

	test('a save on a copy someone changed meanwhile names their change and keeps mine', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 412: PATCH .*\/api\/users\/2|status of 412/);
		const theirs = {
			...person,
			data: {
				...person.data,
				user: { ...person.data.user, language: 'de', updated_at: '2026-12-08T09:30:00.000Z' }
			}
		};
		let refused = false;
		await page.route('**/api/users/2', (route) => {
			if (route.request().method() !== 'PATCH' || refused) return route.fallback();
			refused = true;
			return route.fulfill({
				status: 412,
				json: { success: false, error: 'This changed after you loaded it.', code: 'changed_meanwhile' }
			});
		});
		await page.route('**/api/people/2', (route) =>
			refused ? route.fulfill({ json: theirs }) : route.fallback()
		);
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Email', { exact: true }).fill('jonas.becker@fernhill-it.example');
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		await expect(
			page.getByText(/Someone else changed this person meanwhile: Language\./).first()
		).toBeVisible();
		// Their language shows, my address is still in the field
		await expect(page.getByLabel('Email', { exact: true })).toHaveValue('jonas.becker@fernhill-it.example');
		const again = nextRequest(page, 'PATCH', /^\/api\/users\/2$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		const request = await again;
		expect(bodyOf(request)).toEqual({ email: 'jonas.becker@fernhill-it.example' });
		expect(request.headers()['if-match']).toBe('"2026-12-08T09:30:00.000Z"');
	});

	test('after a part saved and another was refused, the next Save of the saved part goes on its new copy', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 409: PATCH .*\/api\/extensions\/102|status of 409/);
		const mine = { ...person.data.user, last_name: 'Lang', updated_at: '2026-12-08T09:40:00.000Z' };
		await page.route('**/api/users/2', (route) =>
			route.request().method() === 'PATCH'
				? route.fulfill({ json: { success: true, data: mine } })
				: route.fallback()
		);
		await page.route('**/api/extensions/102', (route) =>
			route.request().method() === 'PATCH'
				? route.fulfill({
						status: 409,
						json: { success: false, error: 'This number is taken.', code: 'number_taken' }
					})
				: route.fallback()
		);
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Last name', { exact: true }).fill('Lang');
		await page.getByLabel('Extension', { exact: true }).fill('209');
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText('This number is taken.').first()).toBeVisible();
		await page.getByLabel('Last name', { exact: true }).fill('Lang-Becker');
		const again = nextRequest(page, 'PATCH', /^\/api\/users\/2$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		const request = await again;
		expect(bodyOf(request)).toEqual({ last_name: 'Lang-Becker' });
		// The copy the first Save made, not the one the page loaded
		expect(request.headers()['if-match']).toBe('"2026-12-08T09:40:00.000Z"');
	});

	test('what is typed while the rest of the person still loads stays', async ({ page }) => {
		let answer = () => {};
		const held = new Promise<void>((done) => (answer = done));
		await page.route(/\/api\/extensions\/102$/, async (route) => {
			if (route.request().method() === 'GET') await held;
			await route.fallback();
		});
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		const last = page.getByLabel('Last name', { exact: true });
		await expect(last).toHaveValue('Becker');
		await last.fill('Lang');
		const loaded = page.waitForResponse(/\/api\/extensions\/102$/);
		answer();
		await loaded;
		await page.getByLabel('Extension', { exact: true }).fill('209');
		const sent = nextRequest(page, 'PATCH', /^\/api\/users\/2$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toEqual({ last_name: 'Lang' });
	});

	test('a part refused as changed meanwhile names only what the other admin changed', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 412: PATCH .*\/api\/extensions\/102|status of 412/);
		const mine = { ...person.data.user, last_name: 'Lang', updated_at: '2026-12-08T09:40:00.000Z' };
		await page.route('**/api/users/2', (route) =>
			route.request().method() === 'PATCH'
				? route.fulfill({ json: { success: true, data: mine } })
				: route.fallback()
		);
		let refused = false;
		await page.route('**/api/extensions/102', (route) => {
			if (route.request().method() !== 'PATCH') return route.fallback();
			refused = true;
			return route.fulfill({
				status: 412,
				json: { success: false, error: 'This changed after you loaded it.', code: 'changed_meanwhile' }
			});
		});
		const now = {
			...person,
			data: {
				...person.data,
				user: mine,
				extension: { ...(person.data.extension as object), outbound_caller_id: '+493023125209' }
			}
		};
		await page.route('**/api/people/2', (route) =>
			refused ? route.fulfill({ json: now }) : route.fallback()
		);
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Last name', { exact: true }).fill('Lang');
		await page.getByLabel('Extension', { exact: true }).fill('209');
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		const said = page.getByText(/Someone else changed this person meanwhile/).first();
		await expect(said).toBeVisible();
		// The last name this Save made is not theirs
		await expect(said).not.toContainText('Last name');
		await expect(page.getByLabel('Extension', { exact: true })).toHaveValue('209');
	});

	test('a new extension number is saved through the extension route', async ({ page }) => {
		await page.route('**/api/extensions/102', (route) =>
			route.request().method() === 'PATCH'
				? route.fulfill({ json: { success: true, data: { ...extension, id: '102', number: '209' } } })
				: route.fallback()
		);
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Extension', { exact: true }).fill('209');
		const sent = nextRequest(page, 'PATCH', /^\/api\/extensions\/102$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toMatchObject({ number: '209' });
	});

	test('changes a role in a department', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await rowMenu(page, 'Actions for Support', 'Change role…');
		const d = dialog(page, 'Role in Support');
		await d.getByLabel('Role', { exact: true }).selectOption({ label: 'Receptionist' });
		const sent = nextRequest(page, 'PUT', /^\/api\/departments\/\d+\/members\/2$/);
		await d.getByRole('button', { name: 'Change role' }).click();
		expect(bodyOf(await sent)).toEqual({ role: 'receptionist' });
		await expect(page.getByText(/is now Receptionist in Support\./).first()).toBeVisible();
	});

	test('an unsaved name stays when a change beside it takes effect at once', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Last name', { exact: true }).fill('Lang');
		await rowMenu(page, 'Actions for Support', 'Change role…');
		const d = dialog(page, 'Role in Support');
		await d.getByLabel('Role', { exact: true }).selectOption({ label: 'Receptionist' });
		// The page loads the person again, the voicemail box last
		const again = page.waitForResponse((r) =>
			/\/api\/voicemail\/boxes\/\d+$/.test(new URL(r.url()).pathname)
		);
		await d.getByRole('button', { name: 'Change role' }).click();
		await (await again).finished();
		await expect(d).toBeHidden();
		await expect(page.getByLabel('Last name', { exact: true })).toHaveValue('Lang');
	});

	test('an unsaved number goes with the extension that is deleted', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.locator('#p-number').fill('299');
		const unsaved = page.locator('#person-form').getByText('Unsaved changes');
		await expect(unsaved).toBeVisible();
		await page.route('**/api/people/2', (route) =>
			route.fulfill({ json: { ...person, data: { ...person.data, extension: null } } })
		);
		await page.route('**/api/extensions/*', (route) =>
			route.request().method() === 'DELETE' ? route.fulfill({ json: { success: true } }) : route.fallback()
		);
		await page.getByRole('button', { name: 'Delete extension' }).click();
		await confirm(page, 'Delete this extension?', 'Delete extension');
		await expect(page.locator('#p-number')).toBeHidden();
		await expect(unsaved).toBeHidden();
	});

	test('More extension settings opens the extension the person has', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.route('**/api/numbers/free?*', (route) =>
			route.fulfill({ json: { success: true, data: { department_id: '3', numbers: ['110'] } } })
		);
		await moreAction(page, /^More extension settings/);
		await expect(page.getByRole('dialog', { name: /^Edit extension \d+/ })).toBeVisible();
	});

	test('lists the app invitations, makes one with a lifetime and withdraws an open one', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		const section = page.getByRole('region', { name: 'App invitations' });
		await expect(section.getByText(/^Open until /)).toBeVisible();
		await expect(section.getByText(/in the app NeoPBX on Pixel 9 from 198\.51\.100\.74$/)).toBeVisible();
		await expectNoAxeViolations(page);

		await section.getByRole('button', { name: 'Invite to the app' }).click();
		const d = dialog(page, 'Invite to the app');
		await d.getByLabel('Works for').selectOption({ label: '3 days' });
		const made = nextRequest(page, 'POST', /^\/api\/users\/2\/app-invitations$/);
		await d.getByRole('button', { name: 'Make invitation' }).click();
		expect(bodyOf(await made)).toEqual({ hours: 72 });
		await expect(
			d.getByRole('img', { name: 'QR code of the app invitation for Jonas Becker' })
		).toBeVisible();
		await expect(d.getByRole('button', { name: 'Print' })).toBeVisible();
		await expectNoAxeViolations(page);
		await d.getByRole('button', { name: 'Done' }).click();

		const gone = nextRequest(page, 'DELETE', /^\/api\/users\/2\/app-invitations\/8$/);
		await section.getByRole('button', { name: 'Withdraw' }).click();
		await confirm(page, 'Withdraw the invitation?', 'Withdraw');
		await gone;
		await expect(page.getByText('The invitation was withdrawn.').first()).toBeVisible();
	});

	test('a missing console address points to the setting for password links and app invitations', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 409: POST .*\/(password-link|app-invitations)|status of 409/);
		await page.route(/\/api\/users\/2\/(password-link|app-invitations)$/, (route) => {
			if (route.request().method() !== 'POST') return route.fallback();
			return route.fulfill({
				status: 409,
				json: { success: false, error: 'Set the console address first.', code: 'public_url_required' }
			});
		});
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await moreAction(page, 'Password link…');
		await expect(page.getByRole('alert').getByRole('link', { name: 'Console address' })).toHaveAttribute(
			'href',
			/\/admin\/settings\/server#public-url$/
		);
		await page
			.getByRole('region', { name: 'App invitations' })
			.getByRole('button', { name: 'Invite to the app' })
			.click();
		const invite = dialog(page, 'Invite to the app');
		await invite.getByRole('checkbox', { name: /Send by mail/ }).check();
		await invite.getByRole('button', { name: 'Make invitation' }).click();
		await expect(invite.getByRole('link', { name: 'Console address' })).toHaveAttribute(
			'href',
			/\/admin\/settings\/server#public-url$/
		);
	});

	test.describe('a password link', () => {
		// The link is refused until the password was proven again, and the wrong password on purpose
		test.use({
			allowProblems: [/http 403: POST .*\/(password-link|auth\/step-up)$|status of 403/]
		});

		test('asks for the password again, then shows the link in a dialog', async ({ page }) => {
			await open(page, '/users/2', 'Jonas Becker');
			let links = 0;
			page.on('request', (r) => {
				if (r.method() === 'POST' && r.url().endsWith('/api/users/2/password-link')) links++;
			});
			await moreAction(page, 'Password link…');
			const ask = dialog(page, 'Confirm it is you');
			await expect(ask).toBeVisible();
			await expectNoAxeViolations(page);
			// Cancelled: no link and no word about it
			await ask.getByRole('button', { name: 'Cancel' }).click();
			await expect(ask).toBeHidden();
			await expect(dialog(page, 'Password link')).toBeHidden();
			expect(links).toBe(1);

			await moreAction(page, 'Password link…');
			await stepUp(page, 'wrong one');
			await expect(ask.getByText('The password or code is wrong.')).toBeVisible();
			const made = page.waitForResponse(
				(r) =>
					r.request().method() === 'POST' &&
					r.url().endsWith('/api/users/2/password-link') &&
					r.status() === 201
			);
			await stepUp(page, 'correct horse');
			await made;
			const d = dialog(page, 'Password link');
			await expect(d.getByText('http://localhost:3376/set-password#example-link-token')).toBeVisible();
			await expectNoAxeViolations(page);
			expect(links).toBe(3);
		});

		// The console offers to send a link by mail only when the server can
		// send mail; without mail the link is shown to copy (decision P143)
		for (const mailReady of [true, false]) {
			test(`a link goes by mail only when the server can send mail (mail ready: ${mailReady})`, async ({
				page
			}) => {
				await page.route('**/api/numbers/free?*', (route) =>
					route.fulfill({ json: { success: true, data: { department_id: '1', numbers: ['204'] } } })
				);
				await page.route('**/api/console/bootstrap', async (route) => {
					const answer = await route.fetch();
					const body = (await answer.json()) as { data: Record<string, unknown> };
					body.data.mail_ready = mailReady;
					await route.fulfill({ response: answer, json: body });
				});
				await open(page, '/admin/people/users/2', 'Jonas Becker');
				const asked: Record<string, unknown>[] = [];
				page.on('request', (r) => {
					if (r.method() === 'POST' && r.url().endsWith('/api/users/2/password-link')) asked.push(bodyOf(r));
				});
				await moreAction(page, 'Password link…');
				await stepUp(page, 'correct horse');
				await expect(
					dialog(page, 'Password link').getByText('http://localhost:3376/set-password#example-link-token')
				).toBeVisible();
				expect(asked.at(-1)?.send_mail === true).toBe(mailReady);
				await dialog(page, 'Password link').getByRole('button', { name: 'Done' }).click();
				await page
					.getByRole('region', { name: 'App invitations' })
					.getByRole('button', { name: 'Invite to the app' })
					.click();
				await expect(
					dialog(page, 'Invite to the app').getByRole('checkbox', { name: /Send by mail/ })
				).toHaveCount(mailReady ? 1 : 0);
				await dialog(page, 'Invite to the app').getByRole('button', { name: 'Cancel' }).click();
				await open(page, '/admin/people', 'People');
				await page.getByRole('button', { name: 'Add a person' }).first().click();
				const sheet = dialog(page, 'Add a person');
				await sheet.getByLabel('Email', { exact: true }).fill('ida@fernhill-it.example');
				await expect(sheet.getByRole('checkbox', { name: /Send by mail/ })).toHaveCount(mailReady ? 1 : 0);
			});
		}
	});

	test('disable asks first and says it worked', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		const sent = nextRequest(page, 'POST', /^\/api\/users\/2\/disable$/);
		await page.getByRole('button', { name: /^Disable/ }).click();
		await confirm(page, 'Disable this account?', 'Disable account');
		await sent;
		await expect(page.getByText(/disabled\.$/).first()).toBeVisible();
	});

	test.describe('with a second factor', () => {
		// The first DELETE and the wrong password are refused on purpose
		test.use({
			allowProblems: [/http 403: (DELETE .*\/second-factor|POST .*\/auth\/step-up)|status of 403/]
		});

		test('removing it asks for the password again first', async ({ page }) => {
			await page.route('**/api/people/2', (route) =>
				route.fulfill({
					json: { ...person, data: { ...person.data, user: { ...person.data.user, second_factor: 'totp' } } }
				})
			);
			await page.route('**/api/me', (route) => route.fulfill({ path: 'tests/fixtures/accounts/me.json' }));
			await open(page, '/users/2', 'Jonas Becker');
			await moreAction(page, 'Remove second factor…');
			await confirm(page, 'Remove the second factor?', 'Remove');
			await stepUp(page, 'wrong one');
			await expect(
				dialog(page, 'Confirm it is you').getByText('The password or code is wrong.')
			).toBeVisible();
			const removed = nextRequest(page, 'DELETE', /^\/api\/users\/2\/second-factor$/);
			await stepUp(page, 'correct horse');
			await removed;
			await expect(page.getByText(/Second factor of .* removed\./).first()).toBeVisible();
		});
	});

	test('the sign-in method links the account to a person of a provider', async ({ page }) => {
		await open(page, '/users/2', 'Jonas Becker');
		await moreAction(page, 'Change sign-in method…');
		const sheet = dialog(page, 'How Jonas Becker signs in');
		await expect(sheet.getByRole('button', { name: 'Change' })).toBeDisabled();
		const providers = sheet.getByLabel('Signs in with');
		await providers.selectOption({ index: 2 });
		await expect(sheet.getByText('is signed out everywhere')).toBeVisible();
		await sheet.getByRole('button', { name: 'Change' }).click();
		await expect(
			sheet.getByText('Enter the person’s ID').or(sheet.getByText("Enter the person's ID"))
		).toBeVisible();
		await sheet.getByLabel('ID at the provider (sub)').fill('8f2c1b7e');
		const sent = nextRequest(page, 'PUT', /^\/api\/users\/2\/sign-in-source$/);
		await sheet.getByRole('button', { name: 'Change' }).click();
		expect(bodyOf(await sent)).toMatchObject({ source: 'oidc', subject: '8f2c1b7e' });
		await expect(page.getByText('Sign-in method of Jonas Becker changed.').first()).toBeVisible();
	});

	test('removing one passkey says when it is the only way to sign in', async ({ page }) => {
		const passkeys = JSON.parse(fs.readFileSync('tests/fixtures/accounts/user-passkeys.json', 'utf8'));
		passkeys.data.items = [{ ...passkeys.data.items[0], id: '7', name: 'Phone', only_sign_in: true }];
		await page.route('**/api/users/2/passkeys', (route) => route.fulfill({ json: passkeys }));
		await open(page, '/users/2', 'Jonas Becker');
		const section = page.getByRole('region', { name: 'Passkeys' });
		await section.getByRole('button', { name: 'Remove…' }).click();
		await expect(dialog(page, 'Remove Phone?').getByText('has no other way to sign in')).toBeVisible();
		const removed = nextRequest(page, 'DELETE', /^\/api\/users\/2\/passkeys\/7$/);
		await confirm(page, 'Remove Phone?', 'Remove');
		expect(new URL((await removed).url()).searchParams.get('allow_no_sign_in')).toBe('true');
		await expect(page.getByText('Passkey Phone removed.').first()).toBeVisible();
	});

	test('sign in as asks for the password and a reason, then loads the console as the account', async ({
		page
	}) => {
		await page.route('**/api/impersonation/start', (route) =>
			route.fulfill({
				json: {
					success: true,
					data: {
						active: true,
						username: 'jonas',
						admin_username: 'erika',
						reason: 'Ticket 4711',
						started_at: '2026-12-05T10:00:00.000Z',
						expires_at: '2026-12-05T10:30:00.000Z',
						can_extend: true
					}
				}
			})
		);
		await open(page, '/users/2', 'Jonas Becker');
		await moreAction(page, 'Sign in as…');
		const d = dialog(page, 'Sign in as Jonas Becker');
		await d.getByLabel('Your password').fill('correct horse');
		await d.getByLabel(/^Reason/).fill('Ticket 4711');
		const started = nextRequest(page, 'POST', /^\/api\/impersonation\/start$/);
		await d.getByRole('button', { name: 'Start' }).click();
		expect(bodyOf(await started)).toEqual({ user_id: '2', reason: 'Ticket 4711' });
		await expect(page).toHaveURL(/\/admin$/);
	});

	test('sign in as asks for the code when the admin has a second factor', async ({ page }) => {
		const me = JSON.parse(fs.readFileSync('tests/fixtures/accounts/me.json', 'utf8')) as {
			data: Record<string, unknown>;
		};
		await page.route('**/api/me', (route) =>
			route.fulfill({ json: { ...me, data: { ...me.data, second_factor: 'totp' } } })
		);
		let steppedUp = false;
		page.on('request', (r) => {
			if (r.url().endsWith('/api/auth/step-up')) steppedUp = true;
		});
		await open(page, '/users/2', 'Jonas Becker');
		await moreAction(page, 'Sign in as…');
		const d = dialog(page, 'Sign in as Jonas Becker');
		await d.getByLabel('Your password').fill('correct horse');
		await d.getByLabel(/^Reason/).fill('Ticket 4711');
		await d.getByRole('button', { name: 'Start' }).click();
		await expect(d.getByText('Enter the code.')).toBeVisible();
		expect(steppedUp).toBe(false);
	});
});

test.describe('One person, a part the server refuses', () => {
	test.use({ allowProblems: /http 409: PATCH .*\/api\/extensions\/102|status of 409/ });

	test('sends calls nobody answers to a queue picked by name', async ({ page }) => {
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		const rule = page.getByRole('group', { name: 'When nobody answers, callers from inside' });
		await rule.getByRole('combobox', { name: /^Where calls go for/ }).selectOption({ label: 'Queue' });
		await rule
			.getByRole('combobox', { name: /^Destination for/ })
			.selectOption({ label: '700 Support line' });
		const sent = nextRequest(page, 'PATCH', /^\/api\/extensions\/102\/forwarding$/);
		await page.locator('#person-form').getByRole('button', { name: 'Save' }).click();
		const profiles = bodyOf(await sent).profiles as { forward: Record<string, unknown> }[];
		expect(profiles[0]?.forward.no_answer).toMatchObject({ internal: { kind: 'queue', id: '3' } });
	});

	test('after a refused part a second save sends only what is still unsaved', async ({ page }) => {
		let refuse = true;
		await page.route('**/api/extensions/102', (route) => {
			if (route.request().method() !== 'PATCH') return route.fallback();
			if (refuse)
				return route.fulfill({
					status: 409,
					json: { success: false, error: 'This number is taken.', code: 'number_taken' }
				});
			return route.fulfill({ json: { success: true, data: { ...extension, id: '102', number: '209' } } });
		});
		const sent: string[] = [];
		page.on('request', (r) => {
			if (r.method() === 'PATCH') sent.push(new URL(r.url()).pathname);
		});
		await open(page, '/admin/people/users/2', 'Jonas Becker');
		await page.getByLabel('Email', { exact: true }).fill('jonas.becker@fernhill-it.example');
		await page.getByLabel('Extension', { exact: true }).fill('209');
		const save = page.locator('#person-form').getByRole('button', { name: 'Save' });
		await save.click();
		await expect(page.getByText('This number is taken.')).toBeVisible();
		expect(sent).toEqual(['/api/users/2', '/api/extensions/102']);
		refuse = false;
		sent.length = 0;
		const again = nextRequest(page, 'PATCH', /^\/api\/extensions\/102$/);
		await save.click();
		expect(bodyOf(await again)).toMatchObject({ number: '209' });
		await expect(page.getByText('This number is taken.')).toBeHidden();
		expect(sent).toEqual(['/api/extensions/102']);
	});
});
