/**
 * Office hours against a seeded server (.github/test-stack/up.sh): the
 * list with the state and the week of each schedule, Fernhill IT's office hours with
 * their week, holidays and what follows them, changing the week, closing
 * by hand and opening again, adding office hours with a holiday and
 * deleting them, a number sent by office hours, and what a receptionist
 * and a user may do. The tests change the seeded office hours, so they
 * run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test officehours
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const SEEDED = 'Fernhill IT office hours';

async function openSeeded(page: import('@playwright/test').Page) {
	await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
	await page.getByRole('link', { name: new RegExp(SEEDED) }).click();
	await expect(page.getByRole('heading', { level: 1, name: SEEDED })).toBeVisible();
}

test.describe('Office hours as the owner', () => {
	test('lists the seeded office hours with their state, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		const row = page.getByRole('link', { name: new RegExp(SEEDED) });
		await expect(row).toContainText(/Open|Closed|On a break|Holiday/);
		await expect(page.getByRole('link', { name: /Support hotline/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a schedule shows its week, the holidays of a year and what follows it', async ({ page }) => {
		await openSeeded(page);
		await expect(page.getByLabel('Monday, open from')).toHaveValue('08:00');
		await expect(page.getByLabel('Friday, open until')).toHaveValue('15:00');
		await expect(page.getByRole('checkbox', { name: 'Germany, Berlin' })).toBeChecked();
		await page.getByRole('combobox', { name: 'Year' }).selectOption('2027');
		const calendar = page.getByRole('table', { name: 'Holidays in 2027' });
		await expect(calendar.getByRole('row', { name: /Company outing/ })).toBeVisible();
		await expect(calendar.getByRole('row', { name: /International Women's Day/ })).toBeVisible();
		const uses = page.getByRole('table', { name: 'Calls that follow these office hours' });
		await expect(uses.getByRole('row', { name: /Menu Main menu/ })).toBeVisible();
		await expect(uses.getByRole('row', { name: /Number/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('on a phone the week grid scrolls on its own and the page does not', async ({ page }) => {
		await page.setViewportSize({ width: 390, height: 844 });
		await openSeeded(page);
		await expect(page.getByLabel('Monday, open from')).toHaveValue('08:00');
		const width = await page.evaluate(() => document.documentElement.scrollWidth);
		expect(width).toBeLessThanOrEqual(390);
	});

	test('the week grid takes a break on Saturday and saves it with the holidays', async ({ page }) => {
		await openSeeded(page);
		// Firefox runs after Chromium on the same server: start from a closed Saturday
		// that is saved, since the page sends only what changed
		const saturday = page.getByRole('switch', { name: 'Saturday open' });
		if ((await saturday.getAttribute('aria-checked')) === 'true') {
			await saturday.click();
			const closed = page.waitForResponse(
				(r) => r.request().method() === 'PATCH' && /\/api\/schedules\/\d+$/.test(r.url())
			);
			await page.getByRole('button', { name: 'Save', exact: true }).click();
			expect((await closed).ok()).toBe(true);
			await page.reload();
			await expect(saturday).toHaveAttribute('aria-checked', 'false');
		}
		await saturday.click();
		await page.getByLabel('Saturday, open from').fill('10:00');
		await page.getByLabel('Saturday, open until').fill('09:00');
		await expect(page.getByRole('row', { name: /Saturday/ }).getByRole('alert')).toHaveText(
			'The end comes after the start.'
		);
		await page.getByLabel('Saturday, open until').fill('14:00');
		await page.getByRole('button', { name: 'Add break on Saturday' }).click();
		const sent = nextRequest(page, 'PATCH', /^\/api\/schedules\/\d+$/);
		const answered = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && /\/api\/schedules\/\d+$/.test(r.url())
		);
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		const body = bodyOf(await sent);
		expect(body.hours).toContainEqual({ day: 'saturday', start: '10:00', end: '14:00' });
		expect(body.breaks).toContainEqual({ day: 'saturday', start: '12:00', end: '12:30' });
		expect((await answered).ok()).toBe(true);
		await page.reload();
		await expect(page.getByLabel('Saturday, open until')).toHaveValue('14:00');
	});

	test('closing by hand for an hour shows it, and the schedule takes over again', async ({ page }) => {
		await openSeeded(page);
		await page.getByRole('button', { name: 'Close now…' }).click();
		const d = dialog(page, 'Close now');
		await d.getByRole('combobox', { name: 'For how long' }).selectOption('hour');
		const sent = nextRequest(page, 'PUT', /^\/api\/schedules\/\d+\/override$/);
		await d.getByRole('button', { name: 'Close now', exact: true }).click();
		expect(bodyOf(await sent)).toMatchObject({ state: 'closed' });
		await expect(page.getByText('Closed now.')).toBeVisible();
		const now = page.getByRole('region', { name: 'Now' });
		await expect(now.getByText('set by hand', { exact: false })).toBeVisible();
		await page.getByRole('button', { name: 'Follow the schedule again' }).click();
		await expect(page.getByText('The office hours follow their schedule again.')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Close now…' })).toBeVisible();
	});

	test('new office hours get a holiday of their own and are deleted again', async ({ page }) => {
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		await page.getByRole('button', { name: 'Add office hours' }).click();
		const sheet = dialog(page, 'Add office hours');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Warehouse');
		await sheet.getByRole('button', { name: 'Add office hours' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Warehouse' })).toBeVisible();
		await expect(page.getByLabel('Monday, open from')).toHaveValue('08:00');
		await page.getByRole('button', { name: 'Add holiday' }).click();
		const d = dialog(page, 'Add a holiday');
		await d.getByRole('textbox', { name: 'Name' }).fill('Stocktaking');
		await d.getByLabel('First day').fill('2027-01-04');
		await d.getByLabel('Last day').fill('2027-01-05');
		await d.getByRole('button', { name: 'Add holiday' }).click();
		const sent = nextRequest(page, 'PATCH', /^\/api\/schedules\/\d+$/);
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		expect(bodyOf(await sent).holidays).toEqual([
			{ name: 'Stocktaking', date: '2027-01-04', end_date: '2027-01-05', yearly: false, prompt: '' }
		]);
		await page.getByRole('combobox', { name: 'Year' }).selectOption('2027');
		await expect(
			page.getByRole('table', { name: 'Holidays in 2027' }).getByRole('row', { name: /Stocktaking/ })
		).toHaveCount(2);
		await page.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete office hours?', 'Delete office hours');
		await expect(page.getByRole('heading', { level: 1, name: 'Office hours' })).toBeVisible();
		await expect(page.getByRole('link', { name: /Warehouse/ })).toHaveCount(0);
	});

	test('an open day takes the place of a holiday, and two on one date are refused', async ({
		page,
		problems
	}) => {
		problems.allow.push(/http 400: PATCH .*\/api\/schedules\/\d+$|status of 400/);
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		await page.getByRole('button', { name: 'Add office hours' }).click();
		const sheet = dialog(page, 'Add office hours');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Shop');
		await sheet.getByRole('button', { name: 'Add office hours' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Shop' })).toBeVisible();
		const calendar = page.getByRole('table', { name: 'Holidays in 2027' });
		await page.getByRole('combobox', { name: 'Year' }).selectOption('2027');
		await expect(calendar.getByRole('row', { name: /Christmas Day/ })).toBeVisible();

		await page.getByRole('button', { name: 'Add open day' }).click();
		const d = dialog(page, 'Add an open day');
		// It starts with a Saturday and the hours of a normal weekday
		const first = await d.getByLabel('First day').inputValue();
		expect(new Date(`${first}T00:00:00Z`).getUTCDay()).toBe(6);
		await expect(d.getByLabel('Open from')).toHaveValue('08:00');
		await expect(d.getByLabel('Open until')).toHaveValue('17:00');
		await d.getByRole('textbox', { name: 'Name' }).fill('Christmas market');
		await d.getByLabel('First day').fill('2027-12-25');
		await d.getByLabel('Open from').fill('09:00');
		await d.getByLabel('Open until').fill('14:00');
		await d.getByRole('button', { name: 'Add hours' }).click();
		await d.getByLabel('Open until').nth(1).fill('00:00');
		await expectNoAxeViolations(page);
		await d.getByRole('button', { name: 'Add open day' }).click();
		const sent = nextRequest(page, 'PATCH', /^\/api\/schedules\/\d+$/);
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		expect(bodyOf(await sent).open_days).toEqual([
			{
				name: 'Christmas market',
				date: '2027-12-25',
				end_date: '',
				yearly: false,
				hours: [
					{ start: '09:00', end: '14:00' },
					{ start: '15:00', end: '24:00' }
				]
			}
		]);
		const list = page.getByRole('list', { name: 'Holidays and open days' });
		await expect(list.getByRole('listitem')).toContainText(['Open 09:00 to 14:00, 15:00 to 00:00']);
		await expect(calendar.getByRole('row', { name: /Christmas Day/ })).toHaveCount(0);

		await page.getByRole('button', { name: 'Add open day' }).click();
		await d.getByRole('textbox', { name: 'Name' }).fill('Late shift');
		await d.getByLabel('First day').fill('2027-12-24');
		await d.getByLabel('Last day').fill('2027-12-26');
		await d.getByRole('button', { name: 'Add open day' }).click();
		await page.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(page.getByText(/"(Late shift|Christmas market)" and .* are both on/)).toBeVisible();
		await page.getByRole('button', { name: 'Remove Late shift' }).click();
		await expect(list.getByRole('listitem')).toHaveCount(1);

		await page.reload();
		await expect(list.getByRole('listitem')).toHaveCount(1);
		await page.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete office hours?', 'Delete office hours');
		await expect(page.getByRole('link', { name: /Shop/ })).toHaveCount(0);
	});

	test('a number is sent by the office hours to a menu while they are closed', async ({ page }) => {
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		await page.getByRole('link', { name: /Support hotline/ }).click();
		await page.getByRole('button', { name: 'Send a number by these hours…' }).click();
		const d = dialog(page, 'Send a number by these hours');
		await d
			.getByRole('combobox', { name: 'Number or inbound rule' })
			.selectOption({ label: 'Number +49 30 23125 004, Line of 301' });
		await d.getByRole('combobox', { name: 'While closed' }).selectOption({ label: 'Menu 802, After hours' });
		const sent = nextRequest(page, 'PATCH', /^\/api\/dids\/\d+$/);
		await d.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			closed_destination: { kind: 'ivr_menu' },
			break_destination: null
		});
		await expect(
			page
				.getByRole('table', { name: 'Calls that follow these office hours' })
				.getByRole('row', { name: /Line of 301/ })
		).toBeVisible();
	});

	test('a number is taken off the office hours again', async ({ page }) => {
		await open(page, '/admin/incoming-calls/office-hours', 'Office hours');
		await page.getByRole('link', { name: /Support hotline/ }).click();
		const row = page
			.getByRole('table', { name: 'Calls that follow these office hours' })
			.getByRole('row', { name: /Line of 301/ });
		await row.getByRole('button', { name: /^Actions for/ }).click();
		await page.getByRole('menuitem', { name: 'Stop following…' }).click();
		const sent = nextRequest(page, 'PATCH', /^\/api\/dids\/\d+$/);
		await confirm(page, 'Stop following these office hours?', 'Stop following');
		expect(bodyOf(await sent)).toMatchObject({ schedule_id: '', closed_destination: null });
		await expect(row).toHaveCount(0);
	});

	test('an idle schedule page does not ask the server again and again', async ({ page }) => {
		const idle = new Map<string, number>();
		let watching = false;
		page.on('request', (r) => {
			if (!watching) return;
			const p = new URL(r.url()).pathname;
			if (p.startsWith('/api/') && p !== '/api/events' && p !== '/api/auth/verify')
				idle.set(p, (idle.get(p) ?? 0) + 1);
		});
		await openSeeded(page);
		await expect(page.getByLabel('Monday, open from')).toHaveValue('08:00');
		watching = true;
		await page.waitForTimeout(4000);
		watching = false;
		expect([...idle.entries()]).toEqual([]);
	});
});

test.describe('Office hours as a receptionist', () => {
	test.use({ role: 'receptionist' });

	test('may close and open by hand, but not change the week', async ({ page }) => {
		await openSeeded(page);
		await expect(page.getByRole('button', { name: 'Close now…' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
		await expect(page.getByLabel('Monday, open from')).toBeDisabled();
		await expectNoAxeViolations(page);
	});
});

test.describe('Office hours as a user', () => {
	test.use({ role: 'user' });

	test('the page is closed to a user', async ({ page }) => {
		await page.goto(`${UI}/office-hours`);
		await expect(page.getByRole('heading', { level: 1, name: 'Office hours' })).toHaveCount(0);
	});
});
