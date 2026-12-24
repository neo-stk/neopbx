/**
 * Settings › System against the seeded server (docs/system.md,
 * docs/updates.md, docs/failover.md): the running version and the check
 * for updates, the disks and what each kind of data takes, the system
 * notifications with a test mail into the stack's mail folder, the texts
 * of the mails with a preview, a save and a take-back, the advanced
 * settings with search, and the standby server. Every change is put
 * back, so the seeded server stays as it was.
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { authFile, e2ePassword } from '../roles.ts';
import { confirm, dialog, open, stepUp } from '../people/actions.ts';
import { ownerSteppedUp } from '../settings/actions.ts';
import { keptSession, mailDir, waitForMail, write } from '../stack.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1' || !mailDir(), 'needs a seeded server with its mail folder');
test.use({
	role: 'owner',
	// A change is answered step_up_required until the password is given again
	allowProblems:
		/http 403: (PUT|DELETE) .*\/api\/(mail-templates\/[a-z_]+(\?lang=en)?|settings\/alerts)$|status of 403/
});

/** Opens a section of Backup and updates via the legacy System address */
async function openTab(page: Page, tab: string, _name: string): Promise<void> {
	await open(
		page,
		tab === 'updates' ? '/admin/settings/backup/system' : `/admin/settings/backup/system?tab=${tab}`,
		'Settings'
	);
	await expect(page.getByRole('heading', { level: 2, name: 'Backup and updates' })).toBeVisible();
	if (tab === 'mail' || tab === 'standby' || tab === 'advanced') {
		const more = page.locator('details#system-more');
		if ((await more.getAttribute('open')) === null) {
			await more.locator('> summary').click();
		}
	}
}

/** Clicks a button whose request may first ask for the owner's password */
async function steppedUp(page: Page, click: () => Promise<void>, done: Promise<unknown>): Promise<void> {
	await click();
	const ask = dialog(page, 'Confirm it is you');
	await Promise.race([done, ask.waitFor()]);
	if (await ask.isVisible()) await stepUp(page, e2ePassword());
	await done;
}

test('the updates tab finds no newer version in the local release list', async ({ page }) => {
	await openTab(page, 'updates', 'Updates');
	await expect(page.getByText('Running version')).toBeVisible();
	await expect(page.getByText(/This build has no release key/)).toHaveCount(0);
	await page.getByRole('button', { name: 'Look for updates' }).click();
	await expect(page.getByText('This is the newest release.', { exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: /^Install / })).toHaveCount(0);
	await expect(page.getByLabel('Channel')).toHaveValue('stable');
	await expectNoAxeViolations(page);
});

test('the storage tab lists the disks and each kind of data with its retention', async ({ page }) => {
	await openTab(page, 'storage', 'Storage');
	await expect(page.getByRole('heading', { level: 3, name: 'Disks' })).toBeVisible();
	await expect(page.getByText(/ free of /).first()).toBeVisible();
	const areas = page.getByRole('table', { name: 'What the data takes' });
	await expect(areas.getByRole('row', { name: /Recordings/ })).toBeVisible();
	await expect(areas.getByRole('row', { name: /^Database/ })).toContainText('No retention setting');
	await expectNoAxeViolations(page);
	await page.getByRole('button', { name: 'Measure now' }).click();
	await expect(page.getByText('Measured.')).toBeVisible();
	// A full limit above the low one is refused on the page
	await page.getByLabel(/^Almost full below/).fill('20');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText(/The second limit must be from 1 to 49/).first()).toBeVisible();
});

test('the system settings say what the clock check found', async ({ page }) => {
	await openTab(page, 'standby', 'Standby');
	// The test stack checks no clock
	await expect(page.locator('#system-clock').getByText('Not checked')).toBeVisible();
});

test('a test notification goes to the seeded extra address', async ({ page }) => {
	await openTab(page, 'alerts', 'Notifications');
	await expect(page.getByLabel('More addresses')).toHaveValue('it-alerts@fernhill.example');
	await expectNoAxeViolations(page);
	const since = Date.now();
	await page.getByRole('button', { name: 'Send a test notification' }).click();
	await expect(page.getByText(/Test mails on their way: \d+\.|One test mail is on its way\./)).toBeVisible();
	const m = await waitForMail(
		(x) =>
			x.kind === 'system_alert' &&
			x.to === 'it-alerts@fernhill.example' &&
			Date.parse(x.sent_at) >= since - 1000,
		30_000
	);
	expect(m.subject).toBe('NeoPBX: This is a test notification.');
	expect(m.text).toContain('The system notifications work.');
});

// The two tests that save the notification settings run one after the other
test.describe.serial('the notification settings', () => {
	test('a topic switched on is saved and shows after a reload', async ({ page, baseURL }) => {
		await openTab(page, 'alerts', 'Notifications');
		const topic = page.getByRole('checkbox', { name: 'A trunk goes down' });
		await expect(topic).not.toBeChecked();
		await topic.check();
		try {
			await steppedUp(
				page,
				() => page.getByRole('button', { name: 'Save changes' }).click(),
				page.waitForResponse(
					(r) => r.request().method() === 'PUT' && r.url().endsWith('/api/settings/alerts') && r.ok()
				)
			);
			await expect(page.getByRole('region', { name: 'Unsaved changes' })).toBeHidden();
			await page.reload();
			await expect(page.getByRole('checkbox', { name: 'A trunk goes down' })).toBeChecked();
		} finally {
			await ownerSteppedUp(baseURL!);
			const s = await keptSession(baseURL!, authFile('owner'));
			await write(s, 'PUT', '/api/settings/alerts', { topics: { trunk_down: false } });
			await s.ctx.dispose();
		}
	});

	test('a bad extra address is refused before anything is saved', async ({ page }) => {
		await openTab(page, 'alerts', 'Notifications');
		await page.getByLabel('More addresses').fill('it-alerts@fernhill.example\nnot an address');
		let sent = false;
		page.on('request', (r) => {
			if (r.method() === 'PUT' && r.url().endsWith('/api/settings/alerts')) sent = true;
		});
		await page.getByRole('button', { name: 'Save changes' }).click();
		await expect(page.getByText('Each line must be one mail address.').first()).toBeVisible();
		expect(sent).toBe(false);
	});
});

test('a changed mail text shows in the preview, is saved and taken back', async ({ page, baseURL }) => {
	// A step-up and three round trips on a shared machine
	test.setTimeout(90_000);
	await openTab(page, 'mail', 'Mail texts');
	const list = page.getByRole('list', { name: 'Texts of the mails' });
	const quota = list.getByRole('listitem').filter({ hasText: 'Voicemail is 82% full' });
	await expect(quota).toContainText('Default texts');
	await expectNoAxeViolations(page);

	// The seeded German change counts in the German list only
	await page.getByLabel('Language').selectOption('de');
	await expect(list.getByRole('listitem').filter({ hasText: 'NeoPBX: The trunk' })).toContainText(
		/1 of \d+ changed/
	);
	await page.getByLabel('Language').selectOption('en');
	await expect(list.getByRole('listitem').filter({ hasText: 'NeoPBX: The trunk' })).toContainText(
		'Default texts'
	);

	await quota.getByRole('button').click();
	const sheet = dialog(page, 'Voicemail is 82% full');
	await expect(sheet).toBeVisible();
	const subject = sheet.getByLabel('Subject', { exact: true });
	await expect(subject).toHaveValue('Voicemail is {percent}% full');
	// A variable the default does not have is refused on the spot
	await subject.fill('Mailbox nearly full for {name}');
	await expect(sheet.getByText('Not a variable of this text: {name}')).toBeVisible();
	await expect(sheet.getByRole('button', { name: 'Save' })).toBeDisabled();
	await subject.fill('Fernhill voicemail at {percent}%');
	await sheet.getByRole('button', { name: 'Preview' }).click();
	await expect(sheet.getByText('Fernhill voicemail at 82%', { exact: true })).toBeVisible();

	try {
		await steppedUp(
			page,
			() => sheet.getByRole('button', { name: 'Save' }).click(),
			page.waitForResponse(
				(r) =>
					r.request().method() === 'PUT' && r.url().endsWith('/api/mail-templates/voicemail_quota') && r.ok()
			)
		);
		await expect(sheet.getByText('Saved.')).toBeVisible();
		await sheet.getByRole('button', { name: 'Take back all changes…' }).click();
		// The step-up of the save can have run out by now
		const back = sheet.getByText('The texts are back to their defaults.');
		await steppedUp(page, () => confirm(page, 'Take back all changes?', 'Take back'), back.waitFor());
		await expect(subject).toHaveValue('Voicemail is {percent}% full');
	} finally {
		await ownerSteppedUp(baseURL!);
		const s = await keptSession(baseURL!, authFile('owner'));
		await s.ctx.fetch('/api/mail-templates/voicemail_quota?lang=en', {
			method: 'DELETE',
			headers: { 'X-CSRF-Token': s.csrf }
		});
		await s.ctx.dispose();
	}
});

test('the advanced settings find a setting and say where its value comes from', async ({ page }) => {
	await openTab(page, 'advanced', 'Advanced');
	const table = page.getByRole('list', { name: 'Advanced settings' });
	await expect(table.getByText('NEOPBX_DATA_DIR')).toBeVisible();
	// The jump leaves rows under the sticky top bar, which axe counts as covered targets
	await page.evaluate(() => window.scrollTo(0, 0));
	await expectNoAxeViolations(page);
	await page.getByRole('searchbox', { name: 'Search settings' }).fill('NEOPBX_SECRET');
	const row = table
		.getByRole('listitem')
		.filter({ hasText: /NEOPBX_SECRET\b/ })
		.first();
	await expect(row).toContainText(/Set, hidden|Not set/);
	await expect(row).toContainText('After a restart');
	await expect(table.getByText('NEOPBX_DATA_DIR')).toHaveCount(0);
	await page.getByRole('searchbox', { name: 'Search settings' }).fill('nothing-is-called-this');
	await expect(page.getByText('No setting matches the search.')).toBeVisible();
});

test('the standby tab says this server is active and checks the standby settings', async ({ page }) => {
	await openTab(page, 'standby', 'Standby server');
	await expect(page.getByText('This server is the active server.')).toBeVisible();
	await expectNoAxeViolations(page);
	await page.getByLabel('Role').selectOption('standby');
	await page.getByLabel('Address of the active server').fill('pbx.fernhill.example');
	let sent = false;
	page.on('request', (r) => {
		if (r.method() === 'PUT' && r.url().endsWith('/api/system/standby')) sent = true;
	});
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(
		page.getByText('Enter an address that starts with https:// or http://.').first()
	).toBeVisible();
	expect(sent).toBe(false);
	await page.reload();
	await expect(page.getByLabel('Role')).toHaveValue('active');
});

test.describe('a system admin', () => {
	test.use({ role: 'system_admin' });

	test('sees the standby settings but may not change them', async ({ page }) => {
		await openTab(page, 'standby', 'Standby server');
		await expect(
			page.locator('#system-standby').getByText('You can view this page but not change it.')
		).toBeVisible();
		await expect(page.getByLabel('Role')).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
	});
});

test.describe('a user', () => {
	test.use({ role: 'user', allowProblems: /status of 403/ });

	test('has no System page, and the server refuses its routes', async ({ page, baseURL }) => {
		await page.goto('/system');
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		const s = await keptSession(baseURL!, authFile('user'));
		expect((await s.ctx.get('/api/system/storage')).status()).toBe(403);
		await s.ctx.dispose();
	});
});
