/**
 * The reports and the scheduled reports against the seeded server: the
 * week before the seed holds calls through the support queue (700), ring
 * group 600 and menu 800, agent states, and two scheduled reports with
 * runs (cmd/devseed, step reports). The manager of Support sees her
 * department only; a user without report.view gets no page.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/reports
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { main, open, rows } from '../call-pages/actions.ts';
import { confirm } from '../people/actions.ts';
import { uniqueName } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

test('a report shows its rows with the totals and follows its period and filters', async ({ page }) => {
	await open(page, '/reports?report=queue_performance', 'Reports');
	await expect(main(page).getByRole('heading', { level: 2, name: 'Queue performance' })).toBeVisible();
	const support = rows(page).filter({ hasText: 'Support line' });
	await expect(support).toContainText('48');
	await expect(rows(page).last()).toContainText('Total');
	await expectNoAxeViolations(page);

	await page.getByRole('combobox', { name: 'Period' }).selectOption({ label: 'Today' });
	await expect(page).toHaveURL(/from=\d{4}-\d{2}-\d{2}&to=/);
	await expect(rows(page).filter({ hasText: 'Support line' })).toContainText('0');

	await page.getByRole('combobox', { name: 'Report' }).selectOption({ label: 'SLA' });
	await expect(page).toHaveURL(/report=queue_sla/);
	await expect(main(page).getByRole('heading', { level: 2, name: 'SLA' })).toBeVisible();
	await page.getByRole('combobox', { name: 'Period' }).selectOption({ label: 'Last 7 days' });
	await page.getByLabel('SLA time (s)').fill('20');
	await page.getByLabel('SLA time (s)').press('Enter');
	await expect(page).toHaveURL(/sla_seconds=20/);
	await expect(rows(page).filter({ hasText: 'Support line' })).toBeVisible();
});

test('a report of calls by hour has every hour of the day', async ({ page }) => {
	await open(page, '/reports?report=calls_by_hour', 'Reports');
	await expect(rows(page)).toHaveCount(25);
	await expect(rows(page).last()).toContainText('Total');
});

test('the call quality report groups the measured calls, and the worst calls are a list', async ({
	page
}) => {
	await open(page, '/reports?report=call_quality&group_by=extension', 'Reports');
	const first = rows(page).first();
	await expect(first).toContainText(/\d+[.,]\d\s?%/);
	await expectNoAxeViolations(page);
	await page.getByRole('combobox', { name: 'Group by' }).selectOption({ label: 'Why' });
	await expect(page).toHaveURL(/group_by=reason/);
	await expect(rows(page).filter({ hasText: 'None' })).toBeVisible();
	await page.getByRole('combobox', { name: 'Report' }).selectOption({ label: 'Worst calls by quality' });
	await expect(rows(page).first()).toContainText(/Poor|Fair/);
});

test('inbound calls are grouped and filtered by the rule they took', async ({ page }) => {
	await open(page, '/reports?report=calls_by_did', 'Reports');
	const table = main(page).getByRole('table');
	await expect(rows(page).last()).toContainText('Total');
	await expect(table.getByRole('columnheader', { name: 'Rule' })).toHaveCount(0);
	await page.getByRole('combobox', { name: 'Group by' }).selectOption({ label: 'Rule' });
	await expect(table.getByRole('columnheader', { name: 'Rule' })).toBeVisible();
	const rule = page.getByRole('combobox', { name: 'Inbound rule' });
	await rule.selectOption({ index: 1 });
	await expect(page).toHaveURL(/inbound_rule_id=\d+/);
});

test('a report goes out every hour, without an hour to pick', async ({ page }) => {
	const name = uniqueName('Hourly calls');
	await open(page, '/reports?report=calls_by_direction', 'Reports');
	await page.getByRole('button', { name: 'Schedule', exact: true }).click();
	const sheet = page.getByRole('dialog', { name: 'Schedule a report' });
	await sheet.getByRole('textbox', { name: 'Name' }).fill(name);
	await sheet.getByRole('combobox', { name: 'How often' }).selectOption({ label: 'Every hour' });
	await expect(sheet.getByRole('combobox', { name: 'At', exact: true })).toHaveCount(0);
	await expect(
		sheet.getByText('Each mail covers the hour before and counts the calls that ended in it.')
	).toBeVisible();
	await sheet.getByRole('button', { name: 'Schedule a report' }).click();
	await expect(sheet).toHaveCount(0);
	await open(page, '/reports?tab=scheduled', 'Reports');
	const row = rows(page).filter({ hasText: name });
	await expect(row).toContainText('Every hour');
	await row.getByRole('button').first().click();
	await page.getByRole('dialog', { name }).getByRole('button', { name: 'Delete schedule…' }).click();
	await confirm(page, 'Delete this scheduled report?', 'Delete');
	await expect(row).toHaveCount(0);
});

test('the export downloads the report as a CSV file with the column names', async ({ page }) => {
	await open(page, '/reports?report=queue_performance', 'Reports');
	await expect(rows(page).first()).toBeVisible();
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Export CSV' }).click();
	const file = await download;
	expect(file.suggestedFilename()).toMatch(/^report-queue-performance-.*\.csv$/);
	const text = fs.readFileSync(await file.path(), 'utf8').replace(/^\uFEFF/, '');
	const lines = text.trim().split('\r\n');
	expect(lines[0]).toContain('Received');
	expect(lines.at(-1)).toMatch(/^Total,/);
	await expect(main(page).getByText('The CSV file is being downloaded.')).toBeVisible();

	const pdf = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Export PDF' }).click();
	expect((await pdf).suggestedFilename()).toMatch(/\.pdf$/);
});

test('a scheduled report shows its runs, goes out now and is made and deleted', async ({ page }) => {
	await open(page, '/reports?tab=scheduled', 'Reports');
	const seeded = rows(page).filter({ hasText: 'Support queue, weekly' });
	await expect(seeded).toBeVisible();
	await expectNoAxeViolations(page);
	await seeded.getByRole('button').first().click();
	let sheet = page.getByRole('dialog', { name: 'Support queue, weekly' });
	await expect(sheet).toBeVisible();
	// The seed's two runs went out (a run of an earlier test may add to them)
	await expect(sheet.getByRole('table', { name: 'Runs' }).getByText('Sent').nth(1)).toBeVisible();
	await sheet.getByRole('button', { name: 'Send now' }).click();
	await expect(sheet.getByText(/Queued for 2 recipients\./)).toBeVisible();
	await expectNoAxeViolations(page);
	await sheet.getByRole('button', { name: 'Cancel' }).click();
	await expect(sheet).toBeHidden();

	const name = uniqueName('Weekly calls');
	await page.getByRole('button', { name: 'Schedule a report' }).click();
	sheet = page.getByRole('dialog', { name: 'Schedule a report' });
	await sheet.getByLabel('Name').fill(name);
	await sheet.getByRole('combobox', { name: 'Report' }).selectOption({ label: 'Calls by extension' });
	await sheet.getByRole('combobox', { name: 'How often' }).selectOption({ label: 'Daily' });
	await sheet.getByRole('radio', { name: /CSV/ }).check();
	await sheet.getByRole('button', { name: 'Schedule a report' }).click();
	await expect(sheet).toBeHidden();
	const made = rows(page).filter({ hasText: name });
	await expect(made).toContainText('Every day at');

	await made.getByRole('button').first().click();
	sheet = page.getByRole('dialog', { name });
	await sheet.getByRole('button', { name: 'Delete schedule…' }).click();
	await confirm(page, 'Delete this scheduled report?', 'Delete');
	await expect(rows(page).filter({ hasText: name })).toHaveCount(0);
});

test.describe('the manager of Support', () => {
	test.use({ role: 'manager' });

	test('sees the extensions of her department only', async ({ page }) => {
		await open(page, '/reports?report=calls_by_extension', 'Reports');
		await expect(rows(page).filter({ hasText: 'Mira Novak' })).toBeVisible();
		await expect(rows(page).filter({ hasText: 'Clara Fernhill' })).toHaveCount(0);
		await expect(page.getByRole('combobox', { name: /^Department: all$/ })).toHaveCount(0);
	});
});

test.describe('a user without report.view', () => {
	test.use({ role: 'user' });

	test('gets no reports page', async ({ page }) => {
		await page.goto('/reports');
		await expect(page.getByRole('heading', { level: 1, name: 'Reports' })).toHaveCount(0);
		await expect(
			main(page)
				.getByText(/permission|access/i)
				.first()
		).toBeVisible();
	});
});
