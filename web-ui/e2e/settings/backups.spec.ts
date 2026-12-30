/**
 * Settings › Backups against a seeded server (.github/test-stack/up.sh),
 * as its owner: the two seeded backups, the schedule and the folder target
 * Fernhill NAS; a backup made now with a passphrase; a download after a
 * step-up; the schedule saved and put back; a target added, confirmed on the
 * server's own disk, tested and removed; a restore refused for a wrong passphrase; a system admin without
 * uploads, restores and downloads of backups with keys (backup.restore is
 * the owner's); the tab closed to a manager. Nothing restores for real: that restarts the server, which the
 * Go tests of the main package cover. The tests share the server's
 * backups, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test settings/backups
 */
import { rmSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import {
	answerStepUps,
	askForPassword,
	confirm,
	dialog,
	nextRequest,
	open,
	rowMenu,
	stepUpIfAsked
} from '../people/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The step-up's first refusal is no failure */
test.use({
	allowProblems:
		/http (403|409|422): (GET|POST) .*\/api\/backup(s|-targets)|status of (403|409|422)|http 403: POST .*\/auth\/step-up/
});

async function openTab(page: Page) {
	await open(page, '/settings?tab=backups', 'Settings');
	await expect(page.getByRole('heading', { name: 'Backup and updates', level: 2 })).toBeVisible();
}

const OWN_DISK = "Is this folder meant to be on the server's own disk?";

const list = (page: Page) => page.getByRole('list', { name: 'Backups' });

test.beforeEach(({ page }) => answerStepUps(page));

test('shows the seeded backups, the schedule and the target, in light and dark, and axe finds nothing', async ({
	page
}) => {
	await openTab(page);
	await expect(list(page)).toContainText('Before the phone rollout');
	await expect(list(page).getByText('Encrypted, with keys')).toBeVisible();
	await expect(list(page).getByText('By the schedule')).toBeVisible();
	await expect(page.getByRole('checkbox', { name: 'Make backups by schedule' })).toBeChecked();
	await expect(page.getByRole('list', { name: 'Targets' })).toContainText('Fernhill NAS');
	await expectNoAxeViolations(page);
	await page.emulateMedia({ colorScheme: 'dark' });
	await expectNoAxeViolations(page);
});

test('makes a backup with a passphrase and says when it is ready', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Back up now' }).click();
	const sheet = dialog(page, 'Back up now');
	await sheet.getByLabel('Name', { exact: true }).fill('After the e2e run');
	await sheet
		.locator('input')
		.and(sheet.getByLabel('Passphrase', { exact: true }))
		.fill('fernhill passphrase');
	await sheet.getByLabel('Passphrase again').fill('fernhill passphrase');
	const sent = nextRequest(page, 'POST', /^\/api\/backups$/);
	await sheet.getByRole('button', { name: 'Start backup' }).click();
	expect((await sent).postDataJSON()).toMatchObject({
		name: 'After the e2e run',
		passphrase: 'fernhill passphrase'
	});
	await expect(page.getByText('The backup is ready.').first()).toBeVisible({ timeout: 20_000 });
	await expect(list(page)).toContainText('After the e2e run');
});

test('downloads a backup after a step-up', async ({ page }) => {
	await openTab(page);
	const download = page.waitForEvent('download');
	await rowMenu(page, 'Actions for After the e2e run', 'Download');
	await stepUpIfAsked(page, download);
	expect((await download).suggestedFilename()).toMatch(/^neopbx-\d{8}-\d{6}-manual-[0-9a-f]{6}\.tar$/);
});

test('a restore with a wrong passphrase is refused and changes nothing', async ({ page }) => {
	await openTab(page);
	await rowMenu(page, 'Actions for After the e2e run', 'Restore…');
	const d = dialog(page, 'Restore backup');
	await expect(d.getByText(/Everything on this server is replaced/)).toBeVisible();
	await d.getByLabel('Passphrase').fill('not the passphrase');
	// The dialog stays under the question for the password, and says why (#2994)
	await askForPassword(page, '**/api/backups/*/restore', 1);
	await d.getByRole('button', { name: 'Restore' }).click();
	await expect(d.getByText('The passphrase does not open this backup.')).toBeVisible({ timeout: 20_000 });
	await expect(d.getByLabel('Passphrase')).toHaveValue('not the passphrase');
	await d.getByRole('button', { name: 'Cancel' }).click();
	await expect(list(page)).toContainText('Before the phone rollout');
});

test('finds a backup on a target and refuses a wrong passphrase before it is fetched', async ({ page }) => {
	// /tmp may be a disk of its own, in memory
	const folder = '/var/tmp/neopbx-e2e-offsite';
	try {
		await openTab(page);
		await page.getByRole('button', { name: 'Add target' }).click();
		const target = dialog(page, 'Add target');
		await target.getByLabel('Name', { exact: true }).fill('Offsite');
		await target.getByLabel('Path on the server').fill(folder);
		await target.getByRole('button', { name: 'Add target' }).click();
		await confirm(page, OWN_DISK, 'Use this disk');
		await expect(page.getByText('The target Offsite is saved.').first()).toBeVisible();
		// After a failed restore the page offers it twice
		await page.locator('#backups-list').getByRole('button', { name: 'Back up now' }).click();
		const sheet = dialog(page, 'Back up now');
		await sheet.getByLabel('Name', { exact: true }).fill('Kept offsite');
		await sheet
			.locator('input')
			.and(sheet.getByLabel('Passphrase', { exact: true }))
			.fill('fernhill passphrase');
		await sheet.getByLabel('Passphrase again').fill('fernhill passphrase');
		await sheet.getByRole('checkbox', { name: 'Offsite' }).check();
		await sheet.getByRole('button', { name: 'Start backup' }).click();
		await expect(list(page)).toContainText('Kept offsite', { timeout: 20_000 });

		await rowMenu(page, 'Actions for Offsite', 'Restore from here…');
		const found = dialog(page, 'Backups on Offsite');
		const row = found.getByRole('listitem').filter({ hasText: 'Kept offsite' });
		await expect(row).toContainText('Opens with its passphrase');
		await expectNoAxeViolations(page);
		await row.getByRole('button').click();
		const d = dialog(page, 'Restore backup');
		await expect(d.getByText(/Everything on this server is replaced/)).toBeVisible();
		await d.getByLabel('Passphrase').fill('not the passphrase');
		await d.getByRole('button', { name: 'Restore' }).click();
		await stepUpIfAsked(page, d.getByText('The passphrase does not open this backup.'));
		await expect(d.getByText('The passphrase does not open this backup.')).toBeVisible();
		await d.getByRole('button', { name: 'Cancel' }).click();
		await rowMenu(page, 'Actions for Offsite', 'Remove…');
		await confirm(page, 'Remove target', 'Remove');
		await expect(page.getByText('The target Offsite is removed.').first()).toBeVisible();
	} finally {
		rmSync(folder, { recursive: true, force: true });
	}
});

test('saves the schedule and puts it back', async ({ page }) => {
	await openTab(page);
	const keep = page.getByLabel('Backups to keep');
	await keep.fill('14');
	const sent = nextRequest(page, 'PUT', /^\/api\/backups\/schedule$/);
	await page.getByRole('button', { name: 'Save changes' }).click();
	expect((await sent).postDataJSON()).toMatchObject({ keep_count: 14, frequency: 'daily', time: '02:30' });
	await expect(page.getByText(/Saved: Backups to keep 14/).first()).toBeVisible();
	await page.reload();
	await expect(page.getByLabel('Backups to keep')).toHaveValue('14');
	await page.getByLabel('Backups to keep').fill('7');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await stepUpIfAsked(page, page.getByText(/Saved: Backups to keep 7/).first());
	await expect(page.getByText(/Saved: Backups to keep 7/).first()).toBeVisible();
});

test('a network share and an FTP server ask for what they need', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Add target' }).click();
	const sheet = dialog(page, 'Add target');
	await sheet.getByLabel('Name', { exact: true }).fill('File server');
	await sheet.getByLabel('Kind').selectOption('Network share (SMB)');
	await sheet.getByRole('button', { name: 'Add target' }).click();
	for (const missing of [
		"Enter the server's name or address.",
		'Enter the name of the share.',
		'Enter a user name.',
		'Enter the password.'
	])
		await expect(sheet.getByText(missing)).toBeVisible();
	await expectNoAxeViolations(page);
	await sheet.getByLabel('Kind').selectOption('FTP');
	await expect(sheet.getByLabel('Port')).toHaveAttribute('placeholder', '21');
	await sheet.getByLabel('Encryption').selectOption('Not encrypted');
	await expect(
		sheet.getByText(/^The password and the backups go over the network in the clear\./)
	).toBeVisible();
	await expect(sheet.getByLabel('Trusted certificate')).toHaveCount(0);
	await sheet.getByRole('button', { name: 'Add target' }).click();
	await expect(
		sheet.getByText("Without encryption, enter the server's private network below.")
	).toBeVisible();
	await expectNoAxeViolations(page);
	// And it says what that means before anything is stored
	await sheet.getByLabel('Host').fill('nas.fernhill.example');
	await sheet.getByLabel('User name').fill('pbx');
	await sheet.getByLabel('Password').fill('test-only');
	await sheet.getByRole('button', { name: 'Add network' }).click();
	await sheet.getByRole('textbox', { name: 'Network 1' }).fill('192.168.10.0/24');
	await sheet.getByRole('button', { name: 'Add target' }).click();
	await confirm(page, 'Copy without encryption?', 'Cancel');
	await expect(sheet.getByText('Not saved. Choose TLS, or save again.').first()).toBeVisible();
	await sheet.getByRole('button', { name: 'Cancel' }).click();
});

test('adds a folder target, tests it and removes it', async ({ page }) => {
	await openTab(page);
	await page.getByRole('button', { name: 'Add target' }).click();
	const sheet = dialog(page, 'Add target');
	await sheet.getByLabel('Name', { exact: true }).fill('Second copy');
	await sheet.getByLabel('Path on the server').fill('relative/path');
	await sheet.getByRole('button', { name: 'Add target' }).click();
	await expect(sheet.getByText('Enter a path that starts with /.')).toBeVisible();
	await sheet.getByLabel('Path on the server').fill('/var/tmp/neopbx-e2e-second-copy');
	await sheet.getByRole('button', { name: 'Add target' }).click();
	// Its folder is on the server's own disk: nothing is saved until somebody confirms
	await confirm(page, OWN_DISK, 'Cancel');
	await expect(sheet.getByText('Not saved. Mount the drive, then save again.').first()).toBeVisible();
	await sheet.getByRole('button', { name: 'Add target' }).click();
	await confirm(page, OWN_DISK, 'Use this disk');
	await expect(page.getByText('The target Second copy is saved.').first()).toBeVisible();
	const targets = page.getByRole('list', { name: 'Targets' });
	await expect(targets).toContainText('/var/tmp/neopbx-e2e-second-copy');
	await rowMenu(page, 'Actions for Second copy', 'Test');
	await expect(page.getByText(/Second copy answers and holds 0 backups/).first()).toBeVisible();
	await rowMenu(page, 'Actions for Second copy', 'Remove…');
	await confirm(page, 'Remove target', 'Remove');
	await expect(page.getByText('The target Second copy is removed.').first()).toBeVisible();
	await expect(targets).not.toContainText('Second copy');
});

test.describe('as a system admin', () => {
	test.use({ role: 'system_admin' });

	test('backs up but neither uploads, restores nor downloads a backup with keys', async ({ page }) => {
		await openTab(page);
		await expect(page.locator('#backups-list').getByRole('button', { name: 'Back up now' })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Upload backup…' })).toBeHidden();
		await page.getByRole('button', { name: 'Actions for Before the phone rollout' }).click();
		await expect(page.getByRole('menuitem', { name: 'Delete…' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Download' })).toBeHidden();
		await expect(page.getByRole('menuitem', { name: /Restore/ })).toBeHidden();
		await page.keyboard.press('Escape');
		const scheduled = list(page).getByRole('listitem').filter({ hasText: 'By the schedule' });
		await scheduled.getByRole('button', { name: /^Actions for/ }).click();
		await expect(page.getByRole('menuitem', { name: 'Download' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: /Restore/ })).toBeHidden();
	});
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });

	test('the tab is not offered', async ({ page }) => {
		await page.goto('/settings?tab=backups');
		await expect(page.getByRole('heading', { name: 'Backup and updates', level: 2 })).toBeHidden();
		await expect(page.getByRole('link', { name: 'Backup and updates' })).toBeHidden();
	});
});
