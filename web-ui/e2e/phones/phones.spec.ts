/**
 * Desk phones against a seeded server (.github/test-stack/up.sh): the list
 * of every Fernhill desk phone, the four provisioned ones of four vendors
 * and the desk phone devices set up by hand, at desktop and phone width,
 * light and dark, with the requests it makes; a phone added with a scanned
 * MAC address on a new desk phone device and deleted again; a phone NeoPBX
 * does not know added by hand, its values with the password only after
 * the password again, and switched to automatic set-up; the phone's page
 * with its URL behind a step-up, the supported phones with what each
 * vendor leaves unconfirmed, the fetch log, and a person without device
 * permissions who finds no page. The add spec changes the data, so the
 * specs run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test phones
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { e2ePassword } from '../roles.ts';
import { bodyOf, confirm, dialog, nextRequest, open, stepUp } from '../people/actions.ts';
import { deleteNumbers, makeExtension, ownerApi } from '../extensions/actions.ts';
import { write } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** Counts the API requests by path from now on */
function countRequests(page: Page): Map<string, number> {
	const asked = new Map<string, number>();
	page.on('request', (r) => {
		const path = new URL(r.url()).pathname;
		if (path.startsWith('/api/')) asked.set(path, (asked.get(path) ?? 0) + 1);
	});
	return asked;
}

const ROWS = 'main tbody tr:not(.spacer)';

test('lists every Fernhill desk phone, set up automatically or by hand, and axe finds nothing', async ({
	page
}) => {
	await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
	// The seed's four provisioned phones and its ten desk phone and adapter
	// devices that no phone uses: before, the list held only the four
	await expect(page.locator(ROWS)).toHaveCount(14);
	const yealink = page.getByRole('row', { name: /80:5e:c0:a1:b2:01/ });
	await expect(yealink).toContainText('T54W');
	await expect(yealink).toContainText('202 Lea Brandt');
	await expect(yealink).toContainText('Automatically');
	const byHand = page.getByRole('row', { name: /201 Jonas Weber/ });
	await expect(byHand).toContainText('Desk phone');
	await expect(byHand).toContainText('By hand');
	// No Asterisk on the test stack: nobody knows who is registered
	await expect(byHand).toContainText('Unknown');
	await expect(page.getByRole('row', { name: /c0:74:ad:a1:b2:99/ })).toContainText('No device');
	await expectNoAxeViolations(page);

	await page.getByRole('combobox', { name: 'Show' }).selectOption({ label: 'By hand' });
	await expect(page.getByText('10 phones')).toBeVisible();
	await expect(page).toHaveURL(/setup=manual/);
	await page.getByRole('combobox', { name: 'Show' }).selectOption({ label: 'Every phone' });
	await page.getByRole('searchbox', { name: 'Search phones' }).fill('0004.13a1');
	await expect(page.getByText('1 phone')).toBeVisible();
	await expect(page).toHaveURL(/q=0004\.13a1/);
	await page.getByRole('searchbox', { name: 'Search phones' }).fill('Jonas');
	await expect(page.getByText('1 phone')).toBeVisible();
	await page
		.getByRole('row', { name: /201 Jonas Weber/ })
		.getByText('Desk phone')
		.click();
	await expect(page.getByRole('heading', { level: 1, name: 'Desk phone' })).toBeVisible();
	await expect(page.getByText('Type these into the SIP account on the phone')).toBeVisible();
});

test('the list asks the server once for the phones and once for the catalogue', async ({ page }) => {
	const asked = countRequests(page);
	await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
	await expect(page.locator(ROWS)).toHaveCount(14);
	await page.waitForTimeout(1_000);
	expect(asked.get('/api/desk-phones')).toBe(1);
	expect(asked.get('/api/provisioning/models')).toBe(1);
	expect(asked.get('/api/provisioning/vendors')).toBe(1);
	expect(asked.get('/api/phones') ?? 0).toBe(0);
});

for (const [width, scheme] of [
	[390, 'light'],
	[390, 'dark'],
	[1440, 'light'],
	[1440, 'dark']
] as const) {
	test(`the list and a phone set up by hand at ${width} px, ${scheme}, with no page scroll sideways and axe finds nothing`, async ({
		page
	}) => {
		await page.setViewportSize({ width, height: 900 });
		await page.emulateMedia({ colorScheme: scheme });
		await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
		await expect(page.locator(ROWS)).toHaveCount(14);
		await expectNoAxeViolations(page);
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
		await page
			.getByRole('row', { name: /201 Jonas Weber/ })
			.getByText('Desk phone')
			.click();
		await expect(page.getByRole('button', { name: 'Show password' })).toBeVisible();
		await expectNoAxeViolations(page);
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
	});
}

test.describe('a phone NeoPBX does not know', () => {
	/** The step-ups ask with a 403 (#372, #579) */
	test.use({
		allowProblems: /http 403: POST .*\/api\/(devices|phones)(\/\d+\/password\/reveal)?$|status of 403/
	});

	test('is added by hand, shows its values with the password only after the password again, and switches to automatic set-up', async ({
		page
	}) => {
		await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
		await page.getByRole('button', { name: 'Add phone' }).click();
		const sheet = dialog(page, 'Add a desk phone');
		await sheet.getByRole('combobox', { name: 'Vendor' }).selectOption({ label: 'Another phone' });
		await expect(sheet.getByRole('textbox', { name: /MAC address/ })).toHaveCount(0);
		await sheet.getByRole('combobox', { name: /Extension/ }).selectOption({ label: '302 Ada Kim' });
		await sheet.getByRole('textbox', { name: /^Name/ }).fill('Panasonic KX-HDV130');
		const created = nextRequest(page, 'POST', /^\/api\/devices$/);
		await sheet.getByRole('button', { name: 'Add phone' }).click();
		const asked = dialog(page, 'Confirm it is you');
		const heading = page.getByRole('heading', { level: 1, name: 'Panasonic KX-HDV130' });
		await expect(asked.or(heading)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		expect(bodyOf(await created)).toMatchObject({ name: 'Panasonic KX-HDV130', kind: 'desk_phone' });
		await expect(heading).toBeVisible();
		// Just made: the password is there this once, with the other values
		const values = page.getByRole('region', { name: 'SIP account' }).or(page.locator('main section').first());
		await expect(values.getByText(/^dev-\d+$/)).toBeVisible();
		await expect(page.getByRole('button', { name: 'Show password' })).toHaveCount(0);
		await expectNoAxeViolations(page);

		// Again: the password only after the password again (a step-up of
		// the add counts for a few minutes, so a fresh page asks the server)
		await page.reload();
		await expect(heading).toBeVisible();
		const reveal = nextRequest(page, 'POST', /^\/api\/devices\/\d+\/password\/reveal$/);
		await page.getByRole('button', { name: 'Show password' }).click();
		const again = dialog(page, 'Confirm it is you');
		await reveal;
		if (await again.isVisible()) await stepUp(page, e2ePassword());
		await expect(page.getByRole('button', { name: 'Show password' })).toHaveCount(0);

		await page.goto(
			page.url().replace(/\/admin\/devices\/phones\/by-hand\/\d+$/, '/admin/devices?setup=manual')
		);
		await expect(page.getByRole('row', { name: /Panasonic KX-HDV130/ })).toContainText('By hand');
		await page
			.getByRole('row', { name: /Panasonic KX-HDV130/ })
			.getByText('Panasonic KX-HDV130')
			.click();
		await expect(heading).toBeVisible();

		// A model NeoPBX knows after all: the same device, provisioned
		await page.getByRole('combobox', { name: /^Model/ }).selectOption({ label: 'Yealink T54W' });
		await page.getByRole('textbox', { name: /MAC address/ }).fill('00:15:65:aa:bb:30');
		const switched = nextRequest(page, 'POST', /^\/api\/phones$/);
		await page.getByRole('button', { name: 'Set up automatically' }).click();
		const third = dialog(page, 'Confirm it is you');
		const phoneHeading = page.getByRole('heading', { level: 1, name: 'Phone 00:15:65:aa:bb:30' });
		await expect(third.or(phoneHeading)).toBeVisible();
		if (await third.isVisible()) await stepUp(page, e2ePassword());
		expect(bodyOf(await switched)).toMatchObject({
			mac: '00:15:65:aa:bb:30',
			model: 'yealink-t54w',
			device_id: expect.any(String)
		});
		await expect(phoneHeading).toBeVisible();
		await expect(page.getByText('302 Ada Kim').first()).toBeVisible();
		await page.getByRole('link', { name: 'Set up by hand' }).click();
		await expect(heading).toBeVisible();
		await expect(page.getByText('NeoPBX sets this phone up by its MAC address.')).toBeVisible();
		await page.getByRole('link', { name: 'Open the phone' }).click();
		await expect(phoneHeading).toBeVisible();

		await page.getByRole('button', { name: 'Delete phone…' }).click();
		const removed = nextRequest(page, 'DELETE', /^\/api\/phones\/\d+$/);
		await confirm(page, 'Delete the phone?', 'Delete');
		await removed;
		await expect(page.getByRole('row', { name: /Panasonic KX-HDV130/ })).toContainText('By hand');
	});
});

test.describe('a new phone', () => {
	/** The step-up asks with a 403 (#579) */
	test.use({ allowProblems: /http 403: POST .*\/api\/phones$|status of 403/ });

	test('adds a phone with a scanned MAC address on a new desk phone device, then deletes it', async ({
		page
	}) => {
		await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
		await page.getByRole('button', { name: 'Add phone' }).click();
		const sheet = dialog(page, 'Add a desk phone');
		await sheet.getByRole('combobox', { name: 'Vendor' }).selectOption({ label: 'Snom' });
		await sheet.getByRole('combobox', { name: /^Model/ }).selectOption({ label: 'D735' });
		await expect(
			sheet
				.getByText('Checked against the vendor’s authority')
				.or(sheet.getByText("Checked against the vendor's authority"))
		).toBeVisible();
		await sheet.getByRole('textbox', { name: /MAC address/ }).fill('MAC: 00-04-13-E2-E0-01');
		await expect(sheet.getByText('Read as 00:04:13:e2:e0:01.')).toBeVisible();
		await sheet.getByRole('combobox', { name: /Extension/ }).selectOption({ label: '302 Ada Kim' });
		await sheet.getByRole('radio', { name: /Make a new desk phone device/ }).check();
		// The server makes the device with the phone, in one request (#469)
		const created = nextRequest(page, 'POST', /^\/api\/phones$/);
		await sheet.getByRole('button', { name: 'Add phone' }).click();
		// The phone's open window hands out the new device's SIP password, so
		// the password is asked again unless a step-up of an earlier spec still counts (#579)
		const asked = dialog(page, 'Confirm it is you');
		const heading = page.getByRole('heading', { level: 1, name: 'Phone 00:04:13:e2:e0:01' });
		await expect(asked.or(heading)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		expect(bodyOf(await created)).toMatchObject({
			mac: '00:04:13:e2:e0:01',
			model: 'snom-d735',
			new_device: { name: expect.stringContaining('D735') }
		});
		await expect(page.getByRole('heading', { level: 1, name: 'Phone 00:04:13:e2:e0:01' })).toBeVisible();
		await expect(page.getByText('Window open', { exact: true })).toBeVisible();

		await page.getByRole('button', { name: 'Delete phone…' }).click();
		const removed = nextRequest(page, 'DELETE', /^\/api\/phones\/\d+$/);
		await confirm(page, 'Delete the phone?', 'Delete');
		await removed;
		await expect(page.getByRole('heading', { level: 1, name: /^(Devices|Desk phones)$/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /00:04:13:e2:e0:01/ })).toHaveCount(0);
	});
});

test.describe('a phone of its own', () => {
	/** The step-up asks with a 403, and without Asterisk the resync is refused with a 409 */
	test.use({
		allowProblems:
			/http 403: (GET .*\/provisioning|POST .*\/window)$|http 409: POST .*\/resync$|status of 40[39]/
	});

	test("shows a phone's facts and keys, and its URL only after the password again", async ({ page }) => {
		await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
		await page
			.getByRole('row', { name: /80:5e:c0:a1:b2:01/ })
			.getByText('T54W')
			.click();
		await expect(page.getByRole('heading', { level: 1, name: 'Phone 80:5e:c0:a1:b2:01' })).toBeVisible();
		await expect(page.getByText('The phone gets the 11 keys of its device.')).toBeVisible();
		await expect(
			page
				.getByRole('link', { name: 'Edit the device’s keys' })
				.or(page.getByRole('link', { name: "Edit the device's keys" }))
		).toBeVisible();
		await expect(page.getByText('The phone got its configuration.').first()).toBeVisible();
		await expectNoAxeViolations(page);

		// No answer the page gets carries a SIP password until a person asks
		// for that one password (decision P91)
		const answers: { method: string; path: string; body: string }[] = [];
		page.on('response', async (res) => {
			const path = new URL(res.url()).pathname;
			if (!path.startsWith('/api/')) return;
			answers.push({ method: res.request().method(), path, body: await res.text().catch(() => '') });
		});
		await page.getByRole('button', { name: 'Show URL and QR code' }).click();
		// A step-up of an earlier spec within five minutes still counts
		const asked = dialog(page, 'Confirm it is you');
		const d = dialog(page, 'Provisioning URL');
		await expect(asked.or(d)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(d).toBeVisible();
		await expect(d.getByText(/https:\/\/pbx\.fernhill\.example\/provisioning\/\d+\//)).toBeVisible();
		const provisioning = answers.findLast((a) => /^\/api\/phones\/\d+\/provisioning$/.test(a.path));
		expect(provisioning?.body).toContain('"device_id"');
		expect(answers.filter((a) => /"(sip_)?password"/.test(a.body)).map((a) => a.path)).toEqual([]);
		const revealed = page.waitForResponse((res) => /\/api\/devices\/\d+\/password\/reveal$/.test(res.url()));
		await d.getByRole('button', { name: 'Show password' }).first().click();
		const sip = ((await (await revealed).json()) as { data: { sip_password: string } }).data.sip_password;
		await expect(d.getByText(sip, { exact: true })).toBeVisible();
		await expect
			.poll(() => answers.filter((a) => a.body.includes(sip)).map((a) => `${a.method} ${a.path}`))
			.toEqual([expect.stringMatching(/^POST \/api\/devices\/\d+\/password\/reveal$/)]);
		await expect(
			d
				.getByRole('img', { name: 'The phone’s URL as a QR code' })
				.or(d.getByRole('img', { name: "The phone's URL as a QR code" }))
		).toBeVisible();
		await d.getByRole('button', { name: 'Done' }).click();
		await expect(page.getByText('The URL is shown. Reading it is in the audit log.')).toBeVisible();

		// Without Asterisk on the test stack the resync says why it cannot
		await page.getByRole('button', { name: 'Resync' }).click();
		await expect(
			page
				.locator('.form-status, [role="status"]')
				.filter({ hasText: /Asterisk/ })
				.first()
		).toBeVisible();

		// An action under the facts says how it went there, not at the page head
		const facts = page.locator('section', { has: page.getByRole('heading', { level: 2, name: 'Phone' }) });
		await facts.getByRole('button', { name: 'Open the window' }).click();
		await expect(facts.getByText(/The window is open\./)).toBeVisible();
	});
});

test.describe('phones found on the network', () => {
	/** The step-up asks with a 403 (#579) */
	test.use({ allowProblems: /http 403: POST .*\/api\/phones$|status of 403/ });

	test('adds a found phone with its model and MAC address filled in', async ({ page }) => {
		// No phone announces itself on the test network: the list is the
		// answer of a server that heard two
		const found = (mac: string, over: object) => ({
			mac,
			vendor: 'Yealink',
			model: 'SIP-T54W',
			firmware: '96.86.0.100',
			address: '192.168.1.20',
			at: new Date().toISOString().replace(/\d{3}Z$/, '000Z'),
			model_id: 'yealink-t54w',
			phone_id: null,
			...over
		});
		await page.route(/\/api\/provisioning\/discovered/, (route) =>
			route.fulfill({
				json: {
					success: true,
					data: {
						items: [
							found('00:15:65:aa:bb:50', {}),
							found('00:15:65:aa:bb:51', {
								vendor: 'OEM',
								model: '<b>Desk</b>',
								model_id: null,
								firmware: ''
							})
						],
						total: 2,
						limit: 50,
						offset: 0
					}
				}
			})
		);
		await open(page, '/admin/devices', /^(Devices|Desk phones)$/);
		await page.getByRole('tab', { name: 'Found on the network' }).click();
		await expect(page).toHaveURL(/tab=found/);
		// What a phone says about itself is shown as text
		await expect(page.getByText('OEM <b>Desk</b>')).toBeVisible();
		await expectNoAxeViolations(page);
		await page
			.getByRole('row', { name: /00:15:65:aa:bb:50/ })
			.getByRole('button', { name: 'Add phone' })
			.click();
		const sheet = dialog(page, 'Add a desk phone');
		await expect(sheet.getByRole('textbox', { name: /MAC address/ })).toHaveValue('00:15:65:aa:bb:50');
		await expect(sheet.getByRole('combobox', { name: /^Model/ })).toHaveValue('yealink-t54w');
		await sheet.getByRole('combobox', { name: /Extension/ }).selectOption({ label: '302 Ada Kim' });
		await sheet.getByRole('radio', { name: /Make a new desk phone device/ }).check();
		await sheet.getByRole('button', { name: 'Add phone' }).click();
		const asked = dialog(page, 'Confirm it is you');
		const heading = page.getByRole('heading', { level: 1, name: 'Phone 00:15:65:aa:bb:50' });
		await expect(asked.or(heading)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(heading).toBeVisible();
	});
});

test.describe("a phone's own settings", () => {
	/** A refused log server, and the clean-up's delete */
	test.use({ allowProblems: /http 400: PATCH .*\/api\/phones\/\d+$|status of 400/ });

	test('sets the firmware and the log server under More settings, and a log server outside is refused', async ({
		page
	}) => {
		await open(page, '/admin/devices?q=00:15:65:aa:bb:50', /^(Devices|Desk phones)$/);
		await page
			.getByRole('row', { name: /00:15:65:aa:bb:50/ })
			.getByText('T54W')
			.click();
		await page.getByRole('button', { name: 'Edit', exact: true }).click();
		const sheet = dialog(page, 'Edit phone 00:15:65:aa:bb:50');
		await sheet.getByText('More settings').click();
		await sheet.getByLabel('Firmware address').fill('https://pbx.fernhill.example/t54w.rom');
		await sheet.getByLabel('Log server').fill('198.51.100.7');
		await expectNoAxeViolations(page);
		await sheet.getByRole('button', { name: 'Save' }).click();
		await expect(sheet.getByText(/This log server is outside the server's networks/)).toBeVisible();
		await sheet.getByLabel('Log server').fill('192.168.1.9');
		const saved = nextRequest(page, 'PATCH', /^\/api\/phones\/\d+$/);
		await sheet.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await saved)).toMatchObject({
			settings: {
				firmware: { url: 'https://pbx.fernhill.example/t54w.rom' },
				syslog: { host: '192.168.1.9', port: 514, transport: 'udp', level: 6 },
				phonebook: null
			}
		});
		await expect(sheet).toHaveCount(0);
		await page.getByText('Files the phone gets next').click();
		await expect(page.getByText(/static\.syslog\.server = 192\.168\.1\.9/)).toBeVisible();

		await page.getByRole('button', { name: 'Delete phone…' }).click();
		const removed = nextRequest(page, 'DELETE', /^\/api\/phones\/\d+$/);
		await confirm(page, 'Delete the phone?', 'Delete');
		await removed;
	});
});

test('lists the supported phones with their capabilities and what each vendor leaves unconfirmed', async ({
	page
}) => {
	await open(page, '/admin/devices?tab=models', /^(Devices|Desk phones)$/);
	const snom = page.locator('[data-vendor="snom"]');
	await expect(snom.getByRole('heading', { name: 'Snom' })).toBeVisible();
	await expect(
		snom
			.getByText('Checked against the vendor’s authority')
			.or(snom.getByText("Checked against the vendor's authority"))
	).toBeVisible();
	await expect(snom.getByRole('row', { name: /D385/ })).toBeVisible();
	await snom.locator('summary', { hasText: 'Still to confirm on a real phone' }).click();
	await expect(snom.getByText(/documented only behind a sign-in/)).toBeVisible();
	await expectNoAxeViolations(page);
});

test('shows the fetch log with the reasons in words', async ({ page }) => {
	await open(page, '/admin/devices?tab=log', /^(Devices|Desk phones)$/);
	await expect(page.getByText('No phone has this URL or MAC address.')).toBeVisible();
	await expect(
		page
			.getByText('The request does not come from this vendor’s model.')
			.or(page.getByText("The request does not come from this vendor's model."))
	).toBeVisible();
});

test.describe('the provisioning settings', () => {
	test.use({ allowProblems: /http 403: PATCH .*\/provisioning\/settings$|status of 403/ });

	test('saves a provisioning setting after the password again', async ({ page }) => {
		await open(page, '/admin/devices?tab=settings', /^(Devices|Desk phones)$/);
		await page.getByRole('textbox', { name: /Resync every/ }).fill('120');
		await page.getByRole('textbox', { name: 'Firmware hosts' }).fill('firmware.fernhill.example\n');
		// On without anybody's doing (#2664)
		const book = page.getByRole('checkbox', { name: 'Phones load the phonebook' });
		await expect(book).toBeChecked();
		await book.click();
		const saved = nextRequest(page, 'PATCH', /^\/api\/provisioning\/settings$/);
		await page.getByRole('button', { name: 'Save settings' }).click();
		const asked = dialog(page, 'Confirm it is you');
		const done = page.getByText('The provisioning settings are saved.');
		await expect(asked.or(done)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		expect(bodyOf(await saved)).toMatchObject({
			resync_minutes: 120,
			phonebook: false,
			firmware_hosts: ['firmware.fernhill.example']
		});
		await expect(done).toBeVisible();
		await expect(page.getByText('https://pbx.fernhill.example/provisioning/mac/')).toBeVisible();
	});
});

test.describe('the handsets of a multi-cell DECT manager', () => {
	test.use({
		allowProblems:
			/http 403: PUT .*\/api\/phones\/\d+\/handsets\/\d+$|status of 403|http 409: PUT .*\/handsets\/1$|status of 409/
	});

	test('a handset gets an extension and its IPUI, which one handset only has', async ({ page, baseURL }) => {
		const numbers = ['271', '272'];
		await deleteNumbers(baseURL!, numbers);
		const own = await makeExtension(baseURL!, '271', 'Warehouse gate');
		await makeExtension(baseURL!, '272', 'Warehouse office');
		const s = await ownerApi(baseURL!);
		const token = await write<{ item: { id: string }; token: string }>(s, 'POST', '/api/tokens', {
			name: 'e2e handsets',
			permissions: ['device.view', 'device.edit']
		});
		const auth = { headers: { Authorization: `Bearer ${token.token}` } };
		const made = (await (
			await s.ctx.post('/api/phones', {
				...auth,
				data: { mac: '80:5e:c0:a1:b2:71', model: 'yealink-w80dm', new_device: { extension_id: own } }
			})
		).json()) as { data: { id: string } };
		try {
			await open(page, `/admin/devices/phones/${made.data.id}`, /80:5e:c0:a1:b2:71/);
			const handsets = page.getByRole('region', { name: 'Handsets' });
			const second = handsets.locator('li[data-slot="2"]');
			await second.getByRole('button', { name: 'Give an extension' }).click();
			const sheet = dialog(page, /^Handset/);
			await sheet.getByLabel(/^IPUI/).fill('0328 D3C9');
			await sheet.getByLabel(/^Extension/).selectOption({ label: '272 Warehouse office' });
			await sheet.getByRole('button', { name: 'Save' }).click();
			await expect(sheet.getByText('The IPUI has 10 letters and digits.')).toBeVisible();
			await expectNoAxeViolations(page);

			await sheet.getByLabel(/^IPUI/).fill('0328 D3C9 18');
			const put = nextRequest(page, 'PUT', /^\/api\/phones\/\d+\/handsets\/2$/);
			await sheet.getByRole('button', { name: 'Save' }).click();
			expect(bodyOf(await put)).toMatchObject({ ipui: '0328 D3C9 18' });
			const asked = dialog(page, 'Confirm it is you');
			await expect(asked.or(second.getByText('0328D3C918')).first()).toBeVisible();
			if (await asked.isVisible()) await stepUp(page, e2ePassword());
			await expect(second).toContainText('272 Warehouse office');
			await expect(second).toContainText('0328D3C918');

			// Handset 1 rings for the manager's own device, so only its IPUI changes
			const first = handsets.locator('li[data-slot="1"]');
			await first.getByRole('button', { name: 'Change' }).click();
			await expect(sheet.getByLabel(/^Extension/)).toHaveCount(0);
			await sheet.getByLabel(/^IPUI/).fill('0328d3c918');
			await sheet.getByRole('button', { name: 'Save' }).click();
			await expect(sheet.getByText('Another handset of this base has this IPUI.').first()).toBeVisible();
			await sheet.getByLabel(/^IPUI/).fill('0328d3c919');
			await sheet.getByRole('button', { name: 'Save' }).click();
			await expect(first).toContainText('0328D3C919');
			await expectNoAxeViolations(page);

			// A manager that takes handsets in by their IPUI drops one taken off
			await second.getByRole('button', { name: 'Remove' }).click();
			const removing = dialog(page, 'Take handset 2 off 272?');
			await expect(removing).toContainText(
				'The base drops the handset the next time it fetches its settings.'
			);
			await removing.getByRole('button', { name: 'Remove' }).click();
			await expect(second).toContainText('No extension');
		} finally {
			await s.ctx.delete(`/api/phones/${made.data.id}`, auth);
			await write(s, 'DELETE', `/api/tokens/${token.item.id}`);
			await s.ctx.dispose();
			await deleteNumbers(baseURL!, numbers);
		}
	});
});

test.describe('as a person without device permissions', () => {
	test.use({ role: 'user' });

	test('finds no phones page and no phone', async ({ page }) => {
		await page.goto('/phones');
		await expect(page.getByRole('heading', { level: 1, name: 'Phones' })).toHaveCount(0);
	});
});
