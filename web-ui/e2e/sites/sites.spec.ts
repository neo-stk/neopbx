/**
 * Remote sites against a seeded server (.github/test-stack/up.sh): the
 * seeded Potsdam warehouse with its paired gateway, devices, a phone seen
 * there and one found by plug and play, and the Leipzig office without a
 * gateway; a new site with a wrong port, its pairing code and install
 * line, a change of its gateway's settings, its devices, and its
 * deletion; what a manager and a user see. The pairing code needs a
 * step-up from a browser session; the owner's kept session proves its
 * password first. The tests change the server's data, so they run in
 * order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test sites
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { answerStepUps, bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { ownerSteppedUp } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test.describe('Remote sites', () => {
	test.beforeEach(async ({ page, baseURL }) => {
		await answerStepUps(page);
		await ownerSteppedUp(baseURL!);
	});

	test('lists the seeded sites with their gateway and devices; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await expect(page.getByRole('table', { name: 'Sites' }).locator('tbody tr:not(.spacer)')).toHaveCount(2);
		const potsdam = page
			.getByRole('table', { name: 'Sites' })
			.getByRole('row', { name: /Potsdam warehouse/ });
		await expect(potsdam).toContainText('Not connected');
		await expect(potsdam).toContainText('Version 0.0.70');
		await expect(potsdam).toContainText('2 devices');
		await expect(potsdam).toContainText('Every department');
		const leipzig = page.getByRole('table', { name: 'Sites' }).getByRole('row', { name: /Leipzig office/ });
		await expect(leipzig).toContainText('No gateway yet');
		await expect(leipzig).toContainText('No devices');
		await expect(leipzig).toContainText('Sales');
		await expectNoAxeViolations(page);
	});

	test('a site shows its gateway, devices, the phones seen and those found by plug and play', async ({
		page
	}) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('link', { name: 'Potsdam warehouse' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Potsdam warehouse' })).toBeVisible();
		await expect(page.getByText('warehouse-pi, 0.0.70, arm64')).toBeVisible();
		await expect(page.getByText('192.168.20.5:5060')).toBeVisible();
		await expect(page.getByText('https://192.168.20.5:3377/provisioning/mac/')).toBeVisible();
		const devices = page.getByRole('table', { name: 'Devices' });
		await expect(devices.getByRole('row', { name: /212/ })).toContainText('Desk phone');
		await expect(devices.getByRole('row', { name: /211/ })).toContainText('Door station');
		const seen = page.getByRole('table', { name: 'Phones seen here' });
		await expect(seen).toContainText('192.168.20.31:5060');
		await expect(seen).toContainText('Yealink SIP-T54W');
		const found = page.getByRole('table', { name: 'Found by plug and play' });
		await expect(found).toContainText('80:5e:c0:3a:41:07');
		await expect(found).toContainText('Yealink T46U');
		await expectNoAxeViolations(page);
	});

	test('adds a site after a wrong port is named at its field', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('button', { name: 'Add site' }).click();
		const s = dialog(page, 'Add site');
		await s.getByRole('textbox', { name: /^Name/ }).fill('Cottbus office');
		await s.getByRole('textbox', { name: /^SIP port/ }).fill('70000');
		await s.getByRole('button', { name: 'Add site' }).click();
		await expect(s.getByText('Use a port from 1 to 65535.')).toBeVisible();
		await s.getByRole('textbox', { name: /^SIP port/ }).fill('5060');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/sites$/);
		await s.getByRole('button', { name: 'Add site' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Cottbus office',
			settings: { sip_port: 5060, media_ports: '20000-20999', provisioning_port: 3377 }
		});
		await expectToast(page, 'Cottbus office is added. Pair its gateway next.');
		await expect(page.getByRole('heading', { level: 1, name: 'Cottbus office' })).toBeVisible();
		await expect(page.getByText('No gateway yet')).toBeVisible();
	});

	test('a pairing code comes with the line that installs and pairs the gateway', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('link', { name: 'Cottbus office' }).click();
		const sent = nextRequest(page, 'POST', /^\/api\/sites\/\d+\/code$/);
		await page.getByRole('button', { name: 'Pair a gateway' }).click();
		await sent;
		const d = dialog(page, 'Pair the gateway of Cottbus office');
		await expect(d.getByText(/^[A-Z0-9]{4}(-[A-Z0-9]{4}){4}$/)).toBeVisible();
		await expect(d.getByText(/install\/sbc\/install\.sh \| sudo sh -s -- --version /)).toBeVisible();
		await expect(d.getByText(/^sudo neopbx-sbc pair --server /)).toBeVisible();
		await expect(d.getByText(/Give it only to the person who sets the gateway up/)).toBeVisible();
		await expectNoAxeViolations(page);
		await d.getByRole('button', { name: 'Close' }).last().click();
		await expect(page.getByText('A new pairing code is ready. An older one no longer works.')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Pair a gateway' })).toBeVisible();
	});

	test("a change of the gateway's settings is saved", async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('link', { name: 'Cottbus office' }).click();
		await page.getByRole('button', { name: 'Edit site' }).click();
		const s = dialog(page, 'Edit site');
		await s.getByRole('textbox', { name: /^SIP port/ }).fill('5062');
		await s.getByRole('checkbox', { name: /^Answer SIP plug and play/ }).check();
		const sent = nextRequest(page, 'PATCH', /^\/api\/sites\/\d+$/);
		await s.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toMatchObject({ settings: { sip_port: 5062, pnp: true } });
		await expect(page.getByText('Saved. A connected gateway has the new settings now.')).toBeVisible();
		await expect(page.getByText('No phone has asked over plug and play here yet.')).toBeVisible();
	});

	test('chooses the devices of the site', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('link', { name: 'Cottbus office' }).click();
		await expect(page.getByText('No devices yet. Choose the desk phones of this office.')).toBeVisible();
		await page.getByRole('button', { name: 'Choose devices' }).click();
		const s = dialog(page, 'Devices of the site');
		await expect(s.getByRole('checkbox', { name: /Web caller/ })).toHaveCount(0);
		await s.getByRole('checkbox', { name: /^210 Meeting room/ }).check();
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'PUT', /^\/api\/sites\/\d+\/devices$/);
		await s.getByRole('button', { name: 'Save devices' }).click();
		const request = await sent;
		expect(bodyOf(request)).toMatchObject({ device_ids: [expect.any(String)] });
		expect((await request.response())?.ok(), 'save site devices').toBe(true);
		await expect(page.getByText('The devices are saved.')).toBeVisible();
		await expect(
			page.getByRole('table', { name: 'Devices' }).getByRole('row', { name: /210/ })
		).toBeVisible();
	});

	test.describe('a device of another site', () => {
		test.use({ allowProblems: /http 409: PUT .*\/api\/sites\/\d+\/devices$|status of 409/ });
		test('is refused with the reason in the sheet', async ({ page }) => {
			await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
			await page.getByRole('link', { name: 'Cottbus office' }).click();
			await page.getByRole('button', { name: 'Choose devices' }).click();
			const s = dialog(page, 'Devices of the site');
			// The warehouse's desk phone belongs to Potsdam
			await s.getByRole('checkbox', { name: /^212 Warehouse/ }).check();
			await s.getByRole('button', { name: 'Save devices' }).click();
			await expect(s.getByText(/another site/)).toBeVisible();
			await s.getByRole('button', { name: 'Cancel' }).click();
		});
	});

	test('deletes the site it made', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await page.getByRole('link', { name: 'Cottbus office' }).click();
		await page.getByRole('button', { name: 'Delete site…' }).click();
		await confirm(page, 'Delete site', 'Delete site');
		await expectToast(page, 'Cottbus office is deleted.');
		await expect(page.getByRole('heading', { level: 1, name: /^(Lines|Sites and links)$/ })).toBeVisible();
		await expect(page.getByRole('table', { name: 'Sites' }).locator('tbody tr:not(.spacer)')).toHaveCount(2);
	});
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });
	test('sees the sites but cannot add or change one', async ({ page }) => {
		await open(page, '/admin/lines/sites', /^(Lines|Sites and links)$/);
		await expect(
			page.getByRole('table', { name: 'Sites' }).getByRole('row', { name: /Potsdam warehouse/ })
		).toBeVisible();
		await expect(page.getByRole('button', { name: 'Add site' })).toHaveCount(0);
		await page.getByRole('link', { name: 'Potsdam warehouse' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Potsdam warehouse' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Pair a gateway' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Delete site…' })).toHaveCount(0);
	});
});

test.describe('as a user', () => {
	test.use({ role: 'user' });
	test('the page says no access', async ({ page }) => {
		await page.goto(`${UI}/sites`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});
