/**
 * The call log and the overview against the seeded server (Asterisk off):
 * the journal holds a week of sample calls of every kind (cmd/devseed,
 * step call-log). Filters in the address, a call's details with its
 * timeline, the CSV export, what a person without call.view sees, and the
 * overview's sentences when the server runs without Asterisk.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/call-pages/calllog
 */
import fs from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { main, open, rows } from './actions.ts';
import { sitIdle } from '../idle.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

/** Supervisor Calls rows (two-line Rail links to /supervisor/calls/[id]) */
const callRows = (page: Page) => main(page).locator('.list-rows a.list-row');

test('the call log filters by chips, advanced filters and search, and opens a call detail page', async ({
	page
}) => {
	await open(page, '/supervisor/calls', 'Call log');
	await expect(callRows(page).first()).toBeVisible();
	// The count shows only while a filter narrows the list; the pages say how many there are
	await expect(main(page).getByText(/^\d+ calls$/)).toHaveCount(0);
	// Call log, Faxes and Fax boxes are the side list of Supervisor > Calls
	const tabs = page.getByRole('navigation', { name: 'Calls', exact: true });
	await expect(tabs.getByRole('link', { name: 'Call log' })).toBeVisible();
	await expect(tabs.getByRole('link', { name: 'Faxes', exact: true })).toBeVisible();
	await expect(tabs.getByRole('link', { name: 'Fax boxes' })).toBeVisible();
	await expect(tabs.getByRole('link', { name: 'Recordings' })).toHaveCount(0);
	await expect(tabs.getByRole('link', { name: 'Transcripts' })).toHaveCount(0);
	await expectNoAxeViolations(page);

	// Quick filter chips: Missed & Recorded
	await page.getByRole('button', { name: 'Missed', exact: true }).click();
	await expect(page).toHaveURL(/missed=1/);
	await expect(callRows(page).first()).toBeVisible();
	await expect(main(page).getByText(/^\d+ calls?$/)).toBeVisible();
	await expect(callRows(page).first().locator('.dir-ic.is-missed')).toBeVisible();

	await page.getByRole('button', { name: 'All', exact: true }).click();
	await expect(page).toHaveURL(/\/supervisor\/calls$/);

	await page.getByRole('button', { name: 'Recorded', exact: true }).click();
	await expect(page).toHaveURL(/recorded=1/);
	await expect(callRows(page).first()).toContainText('Recording');

	await page.getByRole('button', { name: 'All', exact: true }).click();
	await expect(page).toHaveURL(/\/supervisor\/calls$/);

	// Advanced filters disclosure + search
	await page.getByRole('button', { name: /^Filters/ }).click();
	await page.getByRole('combobox', { name: 'Direction' }).selectOption({ label: 'Inbound' });
	await expect(page).toHaveURL(/direction=inbound/);
	await page.getByRole('combobox', { name: 'How it ended' }).selectOption({ label: 'Answered' });
	await expect(page).toHaveURL(/outcome=answered/);

	await page.getByRole('searchbox', { name: 'Search caller, person or number' }).fill('23125010');
	await expect(page).toHaveURL(/q=23125010/);
	await expect(callRows(page).first()).toContainText('+49 30 23125 010');

	// Clicking a row navigates to the dedicated Call detail page
	await callRows(page).first().click();
	await expect(page).toHaveURL(/\/supervisor\/calls\/[^/?]+$/);
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Call back' })).toHaveAttribute('href', /\/phone\?dial=/);
	const path = page.getByRole('list', { name: 'Call path' });
	await expect(path).toBeVisible();
	await expect(path.getByText('Call ended')).toBeVisible();

	// Collapsible technical details hold Talk time, Call ID and Legs
	await page.locator('details.tech-details summary').click();
	await expect(main(page).getByText('Talk time')).toBeVisible();
	await expect(main(page).getByText('Call ID')).toBeVisible();
	await expect(main(page).locator('.tech-legs').getByText('Caller')).toBeVisible();
	await expectNoAxeViolations(page);

	// Back link returns to the Calls list
	await page.getByRole('link', { name: 'Calls', exact: true }).first().click();
	await expect(page).toHaveURL(/\/supervisor\/calls$/);

	// Clear filters returns to unfiltered list
	await open(page, '/supervisor/calls?direction=inbound&outcome=answered', 'Call log');
	await page.getByRole('button', { name: 'Clear filters' }).first().click();
	await expect(page).toHaveURL(/\/supervisor\/calls$/);
});

test("a web caller's call shows the Call quality strip and worst 10 seconds", async ({ page }) => {
	// Extension 302 calls only from its web caller; the seed put quality
	// summaries on the newest web caller legs (cmd/devseed, step call-quality),
	// the newest one fair for packet loss.
	await open(page, '/supervisor/calls', 'Call log');
	const filters = (await (await page.request.get('/api/calls/filters')).json()) as {
		data: { extensions: { id: string; number: string }[] };
	};
	const ext = filters.data.extensions.find((x) => x.number === '302');
	expect(ext, 'extension 302 of the seed').toBeTruthy();
	await open(page, `/supervisor/calls?extension=${ext!.id}&outcome=answered`, 'Call log');
	await callRows(page).first().click();
	await expect(page).toHaveURL(/\/supervisor\/calls\/[^/?]+$/);
	await expect(main(page).getByRole('heading', { name: 'Call quality' })).toBeVisible();
	await expect(main(page).getByTestId('leg-quality')).toHaveAttribute('data-level', 'fair');
	await expect(main(page).getByText('Fair connection: high packet loss')).toBeVisible();
	await expect(main(page).getByText(/Worst 10 seconds/)).toBeVisible();
	await expectNoAxeViolations(page);
});

test('a call says why it went where it went', async ({ page }) => {
	await open(page, '/supervisor/calls/seed0002', /./);
	await page.locator('details.tech-details summary').click();
	const why = page.getByRole('list', { name: 'Why it went there' }).getByRole('listitem');
	await expect(why).toHaveText([
		/^0:00\s+Called number\s+Outbound$/,
		/^0:00\s+Outbound rule\s+\S.*used$/,
		/^0:00\s+Trunk\s+\S.*tried$/,
		/^0:01\s+Trunk\s+\S.*not reachable$/,
		/^0:01\s+Trunk\s+\S.*tried$/
	]);
	await expectNoAxeViolations(page);
});

test('a number finds its calls and a day without calls says so', async ({ page }) => {
	await open(page, '/supervisor/calls?number=23125991', 'Call log');
	await expect(callRows(page)).toHaveCount(1);
	await expect(callRows(page).first()).toContainText('+49 30 23125 991');
	await open(page, '/supervisor/calls?q=%2B49+30+23125+991', 'Call log');
	await expect(callRows(page)).toHaveCount(1);
	await open(page, '/supervisor/calls?from=2020-01-01&to=2020-01-01', 'Call log');
	await expect(main(page).getByText('No calls match these filters.')).toBeVisible();
});

test('the export writes the filtered calls into a CSV file and says how many', async ({ page }) => {
	await open(page, '/supervisor/calls?direction=outbound', 'Call log');
	await expect(callRows(page).first()).toBeVisible();
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Export CSV' }).click();
	const file = await download;
	expect(file.suggestedFilename()).toMatch(/^calls.*\.csv$/);
	const text = fs.readFileSync(await file.path(), 'utf8');
	const lines = text
		.replace(/^\uFEFF/, '')
		.trim()
		.split('\r\n');
	expect(lines[0]).toContain('started_at');
	expect(lines.slice(1).every((l) => l.includes(',outbound,'))).toBe(true);
	await expect(main(page).getByText(`Exported ${lines.length - 1} calls into a CSV file.`)).toBeVisible();
});

test('idle Calls and Call detail pages do not poll the server', async ({ page }) => {
	await page.clock.install();
	await open(page, '/supervisor/calls', 'Call log');
	await expect(callRows(page).first()).toBeVisible();
	await page.waitForTimeout(500);

	const apiCalls: string[] = [];
	const listener = (req: { url: () => string }) => {
		const url = req.url();
		if (url.includes('/api/')) apiCalls.push(url);
	};
	page.on('request', listener);
	await sitIdle(page, 15_000);
	expect(apiCalls, 'Calls list must not poll while idle').toEqual([]);

	page.off('request', listener);
	await open(page, '/supervisor/calls/seed0101', 'Caller from Berlin');
	await expect(main(page).getByRole('heading', { name: 'Transcript' })).toBeVisible();
	await page.waitForTimeout(500);

	apiCalls.length = 0;
	page.on('request', listener);
	await sitIdle(page, 15_000);
	page.off('request', listener);
	expect(apiCalls, 'Call detail must not poll while idle').toEqual([]);
});

async function checkResponsiveAxeAndOverflow(page: Page, path: string, heading: string): Promise<void> {
	const checkNoOverflow = async (label: string) => {
		const overflow = await page.evaluate(
			() => document.documentElement.scrollWidth - document.documentElement.clientWidth
		);
		expect(overflow, `${label} must not overflow horizontally`).toBeLessThanOrEqual(1);
	};

	await page.setViewportSize({ width: 1440, height: 900 });
	await page.emulateMedia({ colorScheme: 'light' });
	await open(page, path, heading);
	// Colours fade on a theme switch; axe must read the end colours
	await page.addStyleTag({ content: '*, *::before, *::after { transition: none !important; }' });
	await expectNoAxeViolations(page);
	await checkNoOverflow(`${path} desktop light`);

	await page.emulateMedia({ colorScheme: 'dark' });
	await expectNoAxeViolations(page);
	await checkNoOverflow(`${path} desktop dark`);

	await page.setViewportSize({ width: 390, height: 844 });
	await page.emulateMedia({ colorScheme: 'light' });
	await expectNoAxeViolations(page);
	await checkNoOverflow(`${path} phone light`);

	await page.emulateMedia({ colorScheme: 'dark' });
	await expectNoAxeViolations(page);
	await checkNoOverflow(`${path} phone dark`);
}

test('Calls list passes axe with no horizontal overflow in light, dark and phone views', async ({ page }) => {
	test.slow();
	await checkResponsiveAxeAndOverflow(page, '/supervisor/calls', 'Call log');
});

test('Call detail passes axe with no horizontal overflow in light, dark and phone views', async ({
	page
}) => {
	test.slow();
	await checkResponsiveAxeAndOverflow(page, '/supervisor/calls/seed0101', 'Caller from Berlin');
});

test.describe('a user without call.view', () => {
	test.use({
		role: 'user',
		allowProblems:
			/\/ws\/sip|WebSocket connection|can.?t establish a connection to the server at ws:\/\/.*\/ws\/(sip|console-events)/
	});

	test('sees only the calls of their own extension', async ({ page }) => {
		await open(page, '/phone/calls', 'Call log');
		await expect(rows(page).first()).toBeVisible();
		const texts = await rows(page).allTextContents();
		expect(texts.length).toBeGreaterThan(0);
		expect(texts.every((r) => r.includes('Ben Schulz') || r.includes('301'))).toBe(true);
		await expect(page.getByRole('combobox', { name: 'Department' })).toHaveCount(0);
	});

	test('lands on Phone and cannot open Admin Home', async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem('neopbx_caller_first_run', 'done'));
		await page.goto('/');
		await expect(page).toHaveURL(/\/phone$/);
		await expect(page.locator('.np-app')).toBeVisible();
		await page.goto('/admin');
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
	});
});

test('Admin Home says that the phone engine is switched off without Asterisk', async ({ page }) => {
	await open(page, '/admin', 'Home');
	await expect(main(page).getByText('Phone engine is switched off')).toBeVisible();
	await expect(
		main(page).getByText('This server runs without Asterisk, so it cannot place or receive calls.')
	).toBeVisible();
	await expect(main(page).getByRole('link', { name: 'Open phone engine' })).toHaveAttribute(
		'href',
		/\/admin\/settings\/network#phone-engine$/
	);
	const summary = main(page).getByRole('navigation', { name: 'System summary' });
	// Without the engine nobody's reach is known (the People page's rule): no figure
	await expect(summary.getByText('People reachable')).toHaveCount(0);
	await expect(summary.getByText('Lines registered')).toBeVisible();
	await expect(summary.getByText('Live calls now')).toBeVisible();
	await expect(summary.getByRole('link', { name: /Live calls now/ })).toHaveAttribute(
		'href',
		/\/supervisor\/live$/
	);
	await expect(main(page).locator('table')).toHaveCount(0);
	await expectNoAxeViolations(page);
});
