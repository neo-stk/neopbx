/**
 * Parking against a seeded server (.github/test-stack/up.sh): the seeded
 * slots and dial codes, a slot added, changed and deleted, a refused
 * number, the dial codes and the limit, a waiting call taken (the test
 * stack runs without Asterisk, so the server refuses and the page says
 * why; calls/parkconf_test.go parks and takes calls through Asterisk),
 * and who may do what. The specs change server-wide settings, so they
 * run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test callfeatures
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { ownerApi, pick, read, said } from './actions.ts';

const DIAL_CODE_INVALID =
	'A dial code starts with * or # and has up to seven more digits, * or #, and no code may start another.';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** A slot an earlier, broken run left behind would refuse the number */
test.beforeAll(async ({ baseURL }) => {
	const page = await read<{ items: { id: string; number: string }[] }>(baseURL!, '/api/park-slots?limit=500');
	const s = await ownerApi(baseURL!);
	for (const slot of page.items.filter((x) => x.number === '790'))
		await s.ctx.delete(`/api/park-slots/${slot.id}`, { headers: { 'X-CSRF-Token': s.csrf } });
});

test('lists the seeded slots, no parked calls and the dial codes, and axe finds nothing', async ({
	page
}) => {
	await open(page, '/admin/devices/parking', /^(Devices|Parking)$/);
	await expect(said(page, 'No calls are parked.')).toBeVisible();
	await expect(said(page, '3 slots')).toBeVisible();
	const slots = page.getByRole('table', { name: 'Slots' });
	const front = slots.getByRole('row', { name: /Front desk/ });
	await expect(front).toContainText('770');
	await expect(front).toContainText('Free');
	await expect(slots.getByRole('row', { name: /Workshop/ })).toContainText('771');
	await expect(slots.getByRole('row', { name: /Support hand-over/ })).toContainText('780');
	await expect(said(page, '*00*')).toBeVisible();
	await expect(said(page, '*10*')).toBeVisible();
	await expectNoAxeViolations(page);
});

test('adds a slot, changes how many calls it holds and deletes it', async ({ page }) => {
	await open(page, '/admin/devices/parking', /^(Devices|Parking)$/);
	await page.getByRole('button', { name: 'Add slot' }).click();
	const sheet = dialog(page, 'Add a parking slot');
	await sheet.getByRole('textbox', { name: /^Number/ }).fill('790');
	await sheet.getByRole('textbox', { name: /^Name/ }).fill('E2E orbit');
	await pick(sheet.getByRole('combobox', { name: /^When the time is up/ }), /^300 /);
	const added = nextRequest(page, 'POST', /^\/api\/park-slots$/);
	await sheet.getByRole('button', { name: 'Add slot' }).click();
	expect(bodyOf(await added)).toMatchObject({
		number: '790',
		name: 'E2E orbit',
		capacity: 1,
		return_destination: { kind: 'extension' }
	});
	await expect(said(page, 'E2E orbit was added.')).toBeVisible();
	const row = page.getByRole('table', { name: 'Slots' }).getByRole('row', { name: /E2E orbit/ });
	await expect(row).toContainText('790');

	await rowMenu(page, 'Actions for E2E orbit', 'Edit…');
	const edit = dialog(page, 'Edit E2E orbit');
	await edit.getByRole('spinbutton', { name: /^Calls at once/ }).fill('3');
	const changed = nextRequest(page, 'PATCH', /^\/api\/park-slots\/\d+$/);
	await edit.getByRole('button', { name: 'Save' }).click();
	expect(bodyOf(await changed)).toEqual({ capacity: 3 });
	await expect(said(page, 'E2E orbit was saved.')).toBeVisible();
	// The number is the row's header; the cells are name, comes back after, holds, calls
	await expect(row.getByRole('cell').nth(2)).toHaveText('3');

	await rowMenu(page, 'Actions for E2E orbit', 'Delete…');
	await confirm(page, 'Delete the slot?', 'Delete slot');
	await expect(said(page, 'E2E orbit was deleted.')).toBeVisible();
	await expect(row).toHaveCount(0);
});

test('a number with a leading 0 is refused before it is sent', async ({ page }) => {
	await open(page, '/admin/devices/parking', /^(Devices|Parking)$/);
	let sent = false;
	page.on('request', (r) => {
		if (r.method() === 'POST' && r.url().endsWith('/api/park-slots')) sent = true;
	});
	await page.getByRole('button', { name: 'Add slot' }).click();
	const sheet = dialog(page, 'Add a parking slot');
	await sheet.getByRole('textbox', { name: /^Number/ }).fill('0790');
	await sheet.getByRole('textbox', { name: /^Name/ }).fill('Wrong');
	await sheet.getByRole('button', { name: 'Add slot' }).click();
	await expect(sheet.getByText('A number has 2 to 8 digits and does not start with 0.')).toBeVisible();
	await sheet.getByRole('button', { name: 'Cancel' }).click();
	expect(sent).toBe(false);
});

test.describe('the dial codes and the limit', () => {
	/** A browser session proves the password before the settings change */
	test.use({ allowProblems: /http 403: PATCH .*\/api\/parking\/settings$|status of 403/ });

	test('codes that start each other are refused; the limit is saved after the password again', async ({
		page
	}) => {
		await open(page, '/admin/devices/parking', /^(Devices|Parking)$/);
		await page.getByRole('button', { name: 'Change dial codes…' }).click();
		const d = dialog(page, 'Dial codes and limit');
		await d.getByRole('textbox', { name: /^Retrieve code/ }).fill('*00*1');
		await d.getByRole('button', { name: 'Save' }).click();
		await expect(d.getByText(DIAL_CODE_INVALID)).toBeVisible();
		await d.getByRole('textbox', { name: /^Retrieve code/ }).fill('*10*');
		await d.getByRole('spinbutton', { name: /^Parked calls at most/ }).fill('4');
		const saved = nextRequest(page, 'PATCH', /^\/api\/parking\/settings$/);
		await d.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await saved)).toMatchObject({
			park_code: '*00*',
			retrieve_code: '*10*',
			max_parked_calls: 4
		});
		// Unless a step-up of an earlier test still counts
		const done = said(page, 'The parking settings were saved.');
		await stepUpIfAsked(page, done);
		await expect(done).toBeVisible();
		const codes = page.getByRole('region', { name: 'Dial codes and limit' });
		await expect(codes).toContainText('4');

		await page.getByRole('button', { name: 'Change dial codes…' }).click();
		await d.getByRole('spinbutton', { name: /^Parked calls at most/ }).fill('0');
		await d.getByRole('button', { name: 'Save' }).click();
		await expect(codes).toContainText('No limit');
	});
});

test.describe('a waiting call', () => {
	/** The server runs without Asterisk and refuses to ring the phone */
	test.use({ allowProblems: /http 409: POST .*\/api\/park-slots\/\d+\/retrieve|status of 409/ });

	test('shows with its slot and who parked it, and Take says why the phone does not ring', async ({
		page
	}) => {
		await page.route(/\/api\/park-slots(\?.*)?$/, async (route) => {
			const res = await route.fetch();
			const body = (await res.json()) as {
				data: { items: { number: string; id: string; calls: unknown[] }[] };
			};
			const front = body.data.items.find((s) => s.number === '770')!;
			const now = Date.now();
			front.calls = [
				{
					call_id: 'e2e-call',
					slot_id: front.id,
					party: { extension_id: '', extension: '', name: '', number: '+493023125992' },
					parker: { extension_id: '1', extension: '202', name: 'Lea Brandt', number: '202' },
					parked_at: new Date(now - 30_000).toISOString(),
					returns_at: new Date(now + 90_000).toISOString()
				}
			];
			await route.fulfill({ response: res, json: body });
		});
		await open(page, '/admin/devices/parking', /^(Devices|Parking)$/);
		const waiting = page.getByRole('table', { name: 'Parked calls' });
		const row = waiting.getByRole('row', { name: /\+493023125992/ });
		await expect(row).toContainText('770 Front desk');
		await expect(row).toContainText('Lea Brandt (202)');
		await expect(
			page.getByRole('table', { name: 'Slots' }).getByRole('row', { name: /Front desk/ })
		).toContainText('1 waiting');
		const taken = nextRequest(page, 'POST', /^\/api\/park-slots\/\d+\/retrieve$/);
		await row.getByRole('button', { name: 'Take the call of +493023125992' }).click();
		expect(bodyOf(await taken)).toEqual({ call_id: 'e2e-call' });
		await expect(said(page, 'This server runs without Asterisk.')).toBeVisible();
	});
});

test.describe('as the receptionist', () => {
	test.use({ role: 'receptionist' });

	test('sees the slots of their department on Live but cannot manage them', async ({ page }) => {
		await open(page, '/supervisor/live/parking', 'Live');
		await expect(page).toHaveURL(/\/supervisor\/live$/);
		const slots = page.locator('.slots-list li');
		await expect(slots).toHaveCount(2);
		// How many calls a slot takes and when they come back, without parking.edit (#849)
		await expect(slots.filter({ hasText: /^770 Front desk: 1 call at a time, back after 2/ })).toHaveCount(1);
		await expect(slots.filter({ hasText: /^771 Workshop: 2 calls at a time, back after 3/ })).toHaveCount(1);
		await expect(page.getByText(/Support hand-over/)).toHaveCount(0);
		await expect(page.getByRole('link', { name: 'Manage slots' })).toHaveCount(0);
	});
});

test.describe('as a person without parking permissions', () => {
	test.use({ role: 'user' });

	test('finds no parking page', async ({ page }) => {
		await open(page, '/parking', "You don't have access to this page");
	});
});
