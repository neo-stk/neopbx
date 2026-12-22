/**
 * The event log and the retention of the logs against the seeded server:
 * the seed writes server starts, a trunk that went down and up, a failed
 * backup and a lost link to Asterisk (cmd/devseed, step reports).
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/reports/logs
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { main, open, rows } from '../call-pages/actions.ts';
import { stepUp } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

test('the event log filters by level and source and searches the values', async ({ page }) => {
	await open(page, '/admin/settings/logs?log=events', 'Settings');
	await expect(rows(page).first()).toBeVisible();
	await expectNoAxeViolations(page);

	await page.getByRole('combobox', { name: 'Level' }).selectOption({ label: 'Error' });
	await expect(page).toHaveURL(/level=error/);
	await expect(rows(page).filter({ hasText: 'A backup failed' })).toBeVisible();
	await expect(rows(page).filter({ hasText: 'The server started' })).toHaveCount(0);

	await page.getByRole('combobox', { name: 'Level' }).selectOption({ label: 'All levels' });
	await page.getByRole('combobox', { name: 'Source' }).selectOption({ label: 'Trunks' });
	await expect(rows(page).filter({ hasText: 'Main line is down' })).toBeVisible();
	await page.getByRole('button', { name: 'Clear filters' }).click();
	await expect(page).toHaveURL(/\/admin\/settings\/logs\?log=events$/);

	// Part of a value only the seeded failed backup has (backup_upload_failed;
	// the search takes no underscore): a version number would also match the
	// running server's own start (0.0.60 is part of 0.0.605)
	await page.getByRole('searchbox', { name: 'Search the events' }).fill('upload');
	await expect(page).toHaveURL(/search=upload/);
	await expect(rows(page)).toHaveCount(1);
});

test.describe('the retention', () => {
	/** The step-up's first refusal is no failure */
	test.use({ allowProblems: /http 403: PUT .*\/api\/settings\/logs|status of 403/ });

	test('is saved after the password is confirmed', async ({ page }) => {
		await open(page, '/admin/settings/logs?log=events#logs-more', 'Settings');
		const days = page.getByLabel('Event log, in days');
		await expect(days).toHaveValue(/\d+/);
		await expectNoAxeViolations(page);
		await days.fill('0');
		await expect(
			main(page)
				.getByText(/Enter a whole number from 1 to 3650\./)
				.first()
		).toBeVisible();
		await days.fill('120');
		await page.getByRole('button', { name: 'Save' }).click();
		// The session asks for the password unless it proved it in the last minutes
		const asked = page.getByRole('dialog', { name: 'Confirm it is you' });
		await expect(asked.or(main(page).getByText('Saved.'))).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(main(page).getByText('Saved.')).toBeVisible();
		await page.reload();
		await expect(page.getByLabel('Event log, in days')).toHaveValue('120');
	});
});

test.describe('the manager of Support', () => {
	test.use({ role: 'manager' });

	test('gets no event log', async ({ page }) => {
		const asked: string[] = [];
		page.on('request', (r) => {
			if (new URL(r.url()).pathname.startsWith('/api/event-log')) asked.push(r.url());
		});
		await page.goto('/admin/settings/logs?log=events');
		// The audit log of the department shows; the event log does not
		await expect(page.getByRole('heading', { level: 3, name: 'Audit log' })).toBeVisible();
		await expect(page.locator('#event-log')).toHaveCount(0);
		expect(asked).toEqual([]);
	});
});

test.describe('the call record output', () => {
	/** The step-up's first refusal is no failure */
	test.use({ allowProblems: /http 403: (PATCH|POST) .*\/api\/settings\/call-records|status of 403/ });

	test('is set up, tested and saved after the password is confirmed', async ({ page }) => {
		await open(page, '/admin/settings/logs#call-records', 'Settings');
		const part = page.getByRole('region', { name: 'Call record output' }).last();
		const on = part.getByRole('checkbox', { name: 'Write a record of every call that ends' });
		await expect(on).not.toBeChecked();
		await expectNoAxeViolations(page);

		// Nothing listens on port 1 of the server itself
		await part.getByRole('combobox', { name: 'Where to' }).selectOption({ label: 'A TCP address' });
		await part.getByRole('textbox', { name: 'Host' }).fill('127.0.0.1');
		await part.getByRole('spinbutton', { name: 'Port' }).fill('1');
		await part.getByRole('button', { name: 'Test' }).click();
		const asked = page.getByRole('dialog', { name: 'Confirm it is you' });
		const answer = part.getByText('Nothing answers at this address.');
		await expect(asked.or(answer)).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(answer).toBeVisible();

		await part.getByRole('combobox', { name: 'Where to' }).selectOption({ label: 'One file' });
		const names = part.getByRole('group', { name: 'Fields' }).getByRole('listitem');
		await expect(names.first()).toContainText('id');
		await part.getByRole('button', { name: 'Move started_at up' }).click();
		await expect(names.first()).toContainText('started_at');
		await part.getByRole('combobox', { name: 'Add a field' }).selectOption('cause');
		await expect(names.last()).toContainText('cause');
		await part.getByRole('button', { name: 'Save' }).click();
		await expect(part.getByRole('status').filter({ hasText: /saved/i })).toBeVisible();
		await page.reload();
		await expect(names.first()).toContainText('started_at');
		await expect(names.last()).toContainText('cause');
	});
});
