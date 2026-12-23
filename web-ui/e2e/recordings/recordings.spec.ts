/**
 * Recordings, recording rules and the recording settings against a
 * seeded server (.github/test-stack/up.sh): the five seeded recordings of
 * Fernhill IT (devseed's recordings step), the player and download of
 * one, a delete, who sees which recording, the seeded rules, a rule made,
 * turned off and deleted, and the settings tab. The tests change the
 * server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test recordings
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUp } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { expectToast, sheet } from './actions.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

test.use({ allowProblems: /http 40[34]: (GET|PATCH|POST|DELETE) .*\/api\/recording|status of 40[34]/ });

test.describe('Recordings', () => {
	test('redirects /supervisor/calls/recordings to recorded calls and lists the seeded recordings; axe finds nothing', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await expect(page).toHaveURL(/\/supervisor\/calls\?recorded=1$/);
		await expect(page.getByText('5 calls', { exact: true })).toBeVisible();
		const hotline = page.locator('.list-rows a.list-row', { hasText: 'Caller from Berlin' });
		await expect(hotline).toContainText('+49 30 23125 992');
		await expect(hotline).toContainText('Mira Novak');
		await expect(hotline).toContainText('00:32');
		await expect(hotline).toContainText('Recording');
		await expect(hotline).toContainText('Transcript');
		await expect(page.locator('.list-rows a.list-row', { hasText: '+49 30 23125 995' })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('filters recorded calls by direction and searches by number, kept in the address', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await expect(page).toHaveURL(/recorded=1/);
		await page.getByRole('button', { name: /^Filters/ }).click();
		await page.getByRole('combobox', { name: 'Direction' }).selectOption('outbound');
		await expect(page).toHaveURL(/direction=outbound/);
		await expect(page.getByText('1 call', { exact: true })).toBeVisible();
		await expect(page.locator('.list-rows a.list-row', { hasText: 'Spreeblick GmbH' })).toContainText(
			'Tobias Lang'
		);
		await page.getByRole('combobox', { name: 'Direction' }).selectOption('');
		await page.getByRole('searchbox', { name: 'Search caller, person or number' }).fill('23125994');
		await expect(page).toHaveURL(/q=23125994/);
		await expect(page.locator('.list-rows a.list-row', { hasText: 'Hausverwaltung Kranich' })).toBeVisible();
		await expect(page.getByText('1 call', { exact: true })).toBeVisible();
	});

	test('opens a stereo recording on Call detail with its player, speed toggle, paused span and download', async ({
		page
	}) => {
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await page.locator('.list-rows a.list-row', { hasText: 'Spreeblick GmbH' }).click();
		await expect(page).toHaveURL(/\/supervisor\/calls\/seed0102$/);
		await expect(page.getByRole('heading', { level: 1, name: 'Spreeblick GmbH' })).toBeVisible();
		const audio = page.locator('audio');
		await expect(audio).toHaveAttribute('src', /\/api\/recordings\/5eed000000000002\/audio$/);
		const speed = page.getByRole('button', { name: /Playback speed/ });
		await expect(speed).toContainText('1x');
		await speed.click();
		await expect(speed).toContainText(/1[.,]5x/);
		await speed.click();
		await expect(speed).toContainText('2x');
		await speed.click();
		await expect(speed).toContainText('1x');
		await expect(page.getByText(/^Stereo: Tobias Lang \(400\) on the left/)).toBeVisible();
		await expect(page.getByRole('list', { name: 'Paused spans' })).toContainText(
			'Paused from 0:08 to 0:14: no audio'
		);
		await expect(page.getByText('On demand, started by Tobias Lang 400')).toBeVisible();
		const download = page.getByRole('link', { name: 'Download' });
		await expect(download).toHaveAttribute('href', /\/api\/recordings\/5eed000000000002\/download$/);
		// The audio route answers ranges, as the player asks for them
		const part = await page.request.get('/api/recordings/5eed000000000002/audio', {
			headers: { Range: 'bytes=0-43' }
		});
		expect(part.status()).toBe(206);
		expect((await part.body()).subarray(0, 4).toString()).toBe('RIFF');
		await expectNoAxeViolations(page);
	});

	test('an encrypted recording plays through the server', async ({ page }) => {
		const res = await page.request.get('/api/recordings/5eed000000000004/audio', {
			headers: { Range: 'bytes=0-11' }
		});
		expect(res.status()).toBe(206);
		const head = (await res.body()).toString('latin1');
		expect(head.startsWith('RIFF') && head.endsWith('WAVE')).toBe(true);
	});

	test('deletes the failed recording from Call detail after asking', async ({ page }) => {
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await page.locator('.list-rows a.list-row', { hasText: '+49 30 23125 995' }).click();
		await expect(page).toHaveURL(/\/supervisor\/calls\/seed0105$/);
		await expect(page.getByText('Failed', { exact: true })).toBeVisible();
		const sent = nextRequest(page, 'DELETE', /^\/api\/recordings\/5eed000000000005$/);
		await page.getByRole('button', { name: 'Delete', exact: true }).click();
		await confirm(page, 'Delete this recording?', 'Delete');
		await sent;
		await expectToast(page, 'The recording is deleted.');
		await open(page, '/supervisor/calls?recorded=1', 'Calls');
		await expect(page.getByText('4 calls', { exact: true })).toBeVisible();
	});
});

test('several recordings go into one ZIP file and are deleted together after asking', async ({ page }) => {
	await open(page, '/phone/recordings', 'Recordings');
	const box = (name: RegExp) => page.getByRole('row', { name }).getByRole('checkbox');
	await box(/Spreeblick GmbH/).check();
	await box(/Hausverwaltung Kranich/).check();
	await expect(page.getByText('2 recordings selected')).toBeVisible();
	await expectNoAxeViolations(page);
	const download = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Download' }).click();
	const file = await download;
	expect(file.suggestedFilename()).toMatch(/^recordings-\d{4}-\d{2}-\d{2}\.zip$/);
	const zip = fs.readFileSync(await file.path());
	expect(zip.subarray(0, 2).toString()).toBe('PK');
	expect(zip.toString('latin1')).toContain('-5eed000000000002.wav');

	// The other tests need the recordings, so the server's answer is played here
	await page.route('**/api/recordings/delete', (route) => {
		const { ids } = route.request().postDataJSON() as { ids: string[] };
		const items = ids.map((id, i) => ({ id, result: i === 0 ? 'deleted' : 'forbidden' }));
		return route.fulfill({ json: { success: true, data: { matched: 2, deleted: 1, remaining: 0, items } } });
	});
	await page.getByRole('button', { name: 'Delete…' }).click();
	await confirm(page, 'Delete 2 recordings?', 'Delete');
	await expectToast(page, /1 recording deleted\. Not deleted: 1\./);
	await expect(page.getByText('2 recordings selected')).toHaveCount(0);
});

test.describe('as a user', () => {
	test.use({ role: 'user' });

	test('sees only the recordings of calls of their own extension, and cannot delete', async ({ page }) => {
		await open(page, '/phone/recordings', 'Recordings');
		await expect(page.getByRole('row', { name: /Ben Schulz \(301\)/ })).toBeVisible();
		// One row and no filter: no count over it
		await expect(page.getByRole('table').locator('tbody tr')).toHaveCount(1);
		await expect(page.getByText('1 recording')).toHaveCount(0);
		await page.getByRole('button', { name: /Actions for the recording Ben Schulz/ }).click();
		await expect(page.getByRole('menuitem', { name: 'Delete…' })).toHaveCount(0);
		await expect(page.getByRole('menuitem', { name: 'Open and play' })).toBeVisible();
		await page.keyboard.press('Escape');
		const other = await page.request.get('/api/recordings/5eed000000000004');
		expect(other.status()).toBe(404);
	});

	test('the link of the mail about a new recording opens it only after the sign-in, and only their own', async ({
		page,
		browser
	}) => {
		const own = (await (await page.request.get('/api/recordings')).json()).data.items[0].id as string;
		await page.goto(`/phone/recordings?id=${own}`);
		await expect(page.locator('audio')).toHaveAttribute('src', new RegExp(`/api/recordings/${own}/audio$`));
		await page.goto('/phone/recordings?id=5eed000000000004');
		await expect(page.getByRole('table')).toBeVisible();
		await expect(page.locator('audio')).toHaveCount(0);

		const away = await browser.newContext({ storageState: { cookies: [], origins: [] } });
		const signedOut = await away.newPage();
		await signedOut.goto(new URL(`/phone/recordings?id=${own}`, page.url()).href);
		await signedOut.getByLabel(/Username/).fill('e2e_user');
		await signedOut.getByLabel('Password', { exact: true }).fill(e2ePassword());
		await expect(signedOut.locator('audio')).toHaveCount(0);
		await signedOut.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expect(signedOut.locator('audio')).toHaveAttribute(
			'src',
			new RegExp(`/api/recordings/${own}/audio$`)
		);
		await away.close();
	});

	test('has no recording rules page', async ({ page }) => {
		await page.goto('/recording-rules');
		await expect(page.getByRole('button', { name: 'Add rule' })).toHaveCount(0);
	});
});

test.describe('Recording rules', () => {
	test('lists the seeded rules in the order they are tried; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/settings/recording/rules', 'Settings');
		await expect(page.locator('main tbody tr:not(.spacer)')).toHaveCount(6);
		const rows = page.getByRole('row');
		await expect(rows.nth(1)).toContainText('Works council');
		await expect(rows.nth(1)).toContainText('Protected from others');
		const hotline = page.getByRole('row', { name: /Support hotline/ });
		await expect(hotline).toContainText('A department');
		await expect(hotline).toContainText('Support');
		await expect(hotline).toContainText('External calls only');
		await expect(hotline).toContainText('Notice with objection');
		await expect(page.getByRole('row', { name: /Sales line calls/ })).toContainText('Off');
		await expectNoAxeViolations(page);
	});

	test('adds a rule for an extension, turns it off and deletes it', async ({ page }) => {
		await open(page, '/admin/settings/recording/rules', 'Settings');
		await page.getByRole('button', { name: 'Add rule' }).click();
		const s = sheet(page, 'Add a recording rule');
		await s.getByRole('textbox', { name: 'Name' }).fill('Reception desk');
		await s.getByRole('combobox', { name: 'Applies to' }).selectOption({ label: 'An extension' });
		await s.getByRole('combobox', { name: 'Extension' }).selectOption({ label: '202 Lea Brandt' });
		await s.getByRole('combobox', { name: 'Calls' }).selectOption({ label: 'Inbound calls' });
		await s.getByRole('radio', { name: /^On demand/ }).check();
		await s.getByRole('radio', { name: /^Notice with objection/ }).check();
		await s.getByRole('textbox', { name: 'Key to object' }).fill('9');
		await s.getByRole('textbox', { name: 'Keep recordings for (days)' }).fill('x');
		await s.getByRole('button', { name: 'Add rule' }).click();
		await expect(s.getByText('Enter whole days from 0 to 36500.')).toBeVisible();
		await s.getByRole('textbox', { name: 'Keep recordings for (days)' }).fill('14');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/recording-rules$/);
		await s.getByRole('button', { name: 'Add rule' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Reception desk',
			applies_to: 'extension',
			direction: 'inbound',
			mode: 'on_demand',
			announcement: 'notice_key',
			objection_key: '9',
			retention_days: 14,
			allow_control: false
		});
		// Fewer days than the server's take the password
		const added = page.locator('.toast-message', { hasText: 'The rule Reception desk is added.' });
		const asked = dialog(page, 'Confirm it is you');
		await expect(asked.or(added).first()).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expectToast(page, 'The rule Reception desk is added.');
		await rowMenu(page, 'Actions for Reception desk', 'Turn off');
		await expectToast(page, 'The rule Reception desk is off.');
		await rowMenu(page, 'Actions for Reception desk', 'Delete…');
		await confirm(page, 'Delete this rule?', 'Delete');
		await expectToast(page, 'The rule Reception desk is deleted.');
		await expect(page.getByRole('row', { name: /Reception desk/ })).toHaveCount(0);
	});

	test("picks a queue of the rule's department from a list (#419)", async ({ page }) => {
		await open(page, '/admin/settings/recording/rules', 'Settings');
		await page.getByRole('button', { name: 'Add rule' }).click();
		const s = sheet(page, 'Add a recording rule');
		await s.getByRole('textbox', { name: 'Name' }).fill('Support queue calls');
		await s.getByRole('combobox', { name: 'Applies to' }).selectOption({ label: 'A queue' });
		const department = s.getByRole('combobox', { name: 'Department' });
		const queue = s.getByRole('combobox', { name: 'Queue' });
		await department.selectOption({ label: 'Sales' });
		await expect(queue.locator('option')).toHaveText(['Pick a queue', '710 Sales']);
		await queue.selectOption({ label: '710 Sales' });
		// Another department: its own queues, and the queue is picked anew
		await department.selectOption({ label: 'Fernhill IT' });
		await expect(queue).toHaveValue('');
		await expect(queue.locator('option')).toHaveText(['Pick a queue', '700 Support line']);
		await queue.selectOption({ label: '700 Support line' });
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/recording-rules$/);
		await s.getByRole('button', { name: 'Add rule' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			applies_to: 'queue',
			target_id: expect.stringMatching(/^\d+$/)
		});
		await expectToast(page, 'The rule Support queue calls is added.');
		await expect(page.getByRole('row', { name: /Support queue calls/ })).toContainText('700 Support line');
		await rowMenu(page, 'Actions for Support queue calls', 'Delete…');
		await confirm(page, 'Delete this rule?', 'Delete');
		await expectToast(page, 'The rule Support queue calls is deleted.');
	});
});

test.describe('as a manager of Support', () => {
	test.use({ role: 'manager' });

	test('reads the rules of the whole server and changes those of Support only', async ({ page }) => {
		await open(page, '/admin/settings/recording/rules', 'Settings');
		await expect(page.getByRole('row', { name: /Emergency calls/ })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Actions for Emergency calls' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Actions for Support hotline' })).toBeVisible();
		await expect(page.getByRole('row', { name: /Sales on demand/ })).toHaveCount(0);
		await open(page, '/supervisor/calls/recordings', 'Calls');
		await expect(page).toHaveURL(/recorded=1/);
		await expect(page.locator('.list-rows a.list-row', { hasText: 'Mira Novak' }).first()).toBeVisible();
		await expect(page.locator('.list-rows a.list-row', { hasText: 'Tobias Lang' })).toHaveCount(0);
	});
});

test.describe('Settings › Recordings', () => {
	test('shows the storage and saves the retention after the password again', async ({ page }) => {
		await open(page, '/settings?tab=recordings', 'Settings');
		await openMore(page, 'More recording settings');
		await expect(page.getByText(/^\d+ recordings take .* on the server\./)).toBeVisible();
		const retention = page.getByRole('textbox', { name: 'Keep recordings for (days)' });
		await expect(retention).toHaveValue('90');
		await retention.fill('30');
		const sent = nextRequest(page, 'PATCH', /^\/api\/recordings\/settings$/);
		await page.getByRole('button', { name: /^Save/ }).click();
		expect(bodyOf(await sent)).toEqual({ retention_days: 30 });
		// A browser session proves the password before a settings change,
		// unless a step-up of an earlier test still counts
		const saved = page.locator('.toast-message', { hasText: /Saved: Keep recordings for \(days\) 30/ });
		const asked = dialog(page, 'Confirm it is you');
		await expect(asked.or(saved).first()).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		// The saved values replace the form when the save ends, so type the
		// next change only after the bar of unsaved changes is gone
		await expect(page.getByRole('region', { name: 'Unsaved changes' })).toBeHidden();
		await expect(retention).toHaveValue('30');
		await retention.fill('90');
		await page.getByRole('button', { name: /^Save/ }).click();
		await expect(retention).toHaveValue('90');
		// Rows scrolled under the sticky top bar count as covered targets for axe
		await page.evaluate(() => window.scrollTo(0, 0));
		await expectNoAxeViolations(page);
	});
});
