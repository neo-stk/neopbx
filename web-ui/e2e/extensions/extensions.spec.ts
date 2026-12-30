/**
 * The extension pages against a seeded server (Fernhill IT, cmd/devseed):
 * the list with its filters, the sheet, Add several, Import CSV, Export
 * CSV, an extension's devices with their SIP login, the number plan and
 * the extension on a person's page. The list is Devices > Rooms and doors,
 * opened with every extension (link=all). The test stack runs without
 * Asterisk, so every registration is "Not known". Each test uses numbers
 * of its own and cleans up after itself.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/extensions
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { confirm, dialog, rowMenu, stepUpIfAsked } from '../people/actions.ts';
import { UI } from '../roles.ts';
import {
	deleteNumbers,
	freshNumber,
	makeDevices,
	makeExtension,
	more,
	openExtensions,
	sheet,
	toast
} from './actions.ts';
import { pickFrom } from '../combobox.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');

test('lists the extensions, filters them in the address and opens one', async ({ page }) => {
	await openExtensions(page);
	await expect(page.getByRole('row', { name: /Clara Fernhill/ })).toBeVisible();
	await page.getByRole('combobox', { name: 'Person' }).selectOption({ label: 'Without a person' });
	// Without a person is the page's default: the address drops link=all
	await expect(page).not.toHaveURL(/link=/);
	await expect(page.getByRole('row', { name: /Clara Fernhill/ })).toHaveCount(0);
	const door = page.getByRole('row', { name: /Door phone/ });
	await expect(door.getByText('Off', { exact: true })).toBeVisible();
	await expect(door.getByText('Internal only')).toBeVisible();
	await expectNoAxeViolations(page);

	await page.getByRole('combobox', { name: 'Status' }).selectOption({ label: 'Off' });
	await expect(page).toHaveURL(/status=off/);
	await expect(page.getByRole('row', { name: /Meeting room/ })).toHaveCount(0);
	await page.getByRole('button', { name: 'Clear filters' }).click();
	// The cleared address first, or its navigation can drop the search typed during it
	await expect(page).not.toHaveURL(/status=off/);
	await page.getByRole('searchbox', { name: 'Search number or name' }).fill('Meeting');
	await expect(page).toHaveURL(/q=Meeting/);
	await expect(page.getByRole('row', { name: /Door phone/ })).toHaveCount(0);
	await page.getByRole('button', { name: /^210/ }).click();
	await expect(page.getByRole('heading', { level: 1, name: '210 Meeting room' })).toBeVisible();
	await expect(page.getByText('This server runs without Asterisk, so no device can register.')).toBeVisible();
	await expect(page.getByRole('row', { name: /Conference phone/ }).getByText('Not known')).toBeVisible();
	await expectNoAxeViolations(page);
});

test('adds an extension with the next free number, a DID and its caller ID, then deletes it', async ({
	page,
	baseURL
}) => {
	await deleteNumbers(baseURL!, ['260']);
	await openExtensions(page);
	await page.getByRole('button', { name: 'Add extension' }).click();
	const s = sheet(page, 'Add extension');
	const number = s.getByRole('textbox', { name: /^Number/ });
	await expect(number).toHaveValue(/^[1-9]\d+$/);
	await number.fill('260');
	await s.getByRole('textbox', { name: /^Name/ }).fill('Training room');
	await s.getByRole('checkbox', { name: /\+493023125005/ }).check();
	await s.getByLabel('Outbound caller ID').selectOption('+493023125005');
	await s.getByLabel('Outside calls', { exact: true }).selectOption({ label: 'Own country only' });
	await expectNoAxeViolations(page);
	await s.getByRole('button', { name: 'Add extension' }).click();
	await expect(toast(page, 'Extension 260 added.')).toBeVisible();

	const row = page.getByRole('row', { name: /Training room/ });
	await expect(row.getByText('+493023125005')).toBeVisible();
	await expect(row.getByText('Own country only')).toBeVisible();
	await row.getByRole('button', { name: /^260/ }).click();
	await expect(page.getByRole('heading', { level: 1, name: '260 Training room' })).toBeVisible();
	await expect(page.getByRole('table', { name: 'DIDs' }).getByText('+493023125005')).toBeVisible();

	await page.getByRole('button', { name: 'Delete…' }).click();
	await confirm(page, 'Delete this extension?', 'Delete extension');
	await expect(page.getByRole('heading', { level: 1, name: 'Rooms and doors' })).toBeVisible();
	await expect(toast(page, 'Extension 260 deleted.')).toBeVisible();
});

test.describe('a taken number', () => {
	test.use({ allowProblems: /409/ });

	test('is refused at the number field', async ({ page }) => {
		await openExtensions(page);
		await page.getByRole('button', { name: 'Add extension' }).click();
		const s = sheet(page, 'Add extension');
		await s.getByRole('textbox', { name: /^Number/ }).fill('200');
		await s.getByRole('textbox', { name: /^Name/ }).fill('Twin');
		await s.getByRole('button', { name: 'Add extension' }).click();
		await expect(s.getByText('This internal number belongs to something else already.')).toBeVisible();
	});
});

test.describe('devices', () => {
	// Add device, New password and Show password ask for the password first: the server
	// answers 403 step_up_required (#372). A manager of Support, whose step-up no other spec
	// looks at.
	test.use({ role: 'manager', allowProblems: /403.*\/api\/devices|status of 403/ });

	test('adds a device and shows its SIP login once, again after a step-up, and a new one', async ({
		page,
		baseURL,
		alone
	}) => {
		// phones.spec.ts counts the desk phones
		await alone('desk phones');
		await deleteNumbers(baseURL!, ['261']);
		const id = await makeExtension(baseURL!, '261', 'Device test', 'Support');
		await page.goto(`${UI}/extensions/${id}`);
		await expect(page.getByRole('heading', { level: 1, name: '261 Device test' })).toBeVisible();
		await expect(page.locator('#devices').getByText('This extension has no devices yet.')).toBeVisible();

		await page.getByRole('button', { name: 'Add device' }).click();
		const add = dialog(page, 'Add a device');
		await add.getByLabel('Kind').selectOption({ label: 'Other SIP device' });
		await expect(add.getByLabel(/^Device/)).toHaveValue('Other SIP device');
		await add.getByLabel('Transport').selectOption({ label: 'TCP' });
		await add.getByRole('button', { name: 'Add device' }).click();

		// A new device hands out a SIP login: the step-up dialog comes unless this session
		// proved its password in the last minutes.
		let login = dialog(page, 'SIP login of Other SIP device');
		await stepUpIfAsked(page, login);
		await expect(login.getByText(/Copy the password now/)).toBeVisible();
		const first = (await login.getByText(/^[0-9a-f]{40}$/).textContent()) ?? '';
		expect(first).toMatch(/^[0-9a-f]{40}$/);
		await expect(login.getByText(/:5060$/)).toBeVisible();
		await expect(login.getByRole('img', { name: /QR code with the SIP login/ })).toBeVisible();
		await expectNoAxeViolations(page);
		await login.getByRole('button', { name: 'Done' }).click();

		const row = page.getByRole('row', { name: /Other SIP device/ });
		await expect(row.getByText('TCP')).toBeVisible();
		await expect(row.getByText('Not known')).toBeVisible();

		await rowMenu(page, 'Actions for Other SIP device', 'Show password…');
		login = dialog(page, 'SIP login of Other SIP device');
		await stepUpIfAsked(page, login.getByText(first));
		await expect(login.getByText(/Copy the password now/)).toHaveCount(0);
		await login.getByRole('button', { name: 'Done' }).click();

		await rowMenu(page, 'Actions for Other SIP device', 'New password…');
		await confirm(page, 'Make a new SIP password?', 'Make a new password');
		login = dialog(page, 'SIP login of Other SIP device');
		await stepUpIfAsked(page, login);
		const second = (await login.getByText(/^[0-9a-f]{40}$/).textContent()) ?? '';
		expect(second).toMatch(/^[0-9a-f]{40}$/);
		expect(second).not.toBe(first);
		await login.getByRole('button', { name: 'Done' }).click();

		await rowMenu(page, 'Actions for Other SIP device', 'Delete…');
		await confirm(page, 'Delete this device?', 'Delete device');
		await expect(page.locator('#devices').getByText('This extension has no devices yet.')).toBeVisible();
		await deleteNumbers(baseURL!, ['261']);
	});

	test('makes new SIP passwords for the devices of the selected extensions and shows each once', async ({
		page,
		baseURL,
		alone
	}) => {
		// phones.spec.ts counts the desk phones
		await alone('desk phones');
		await deleteNumbers(baseURL!, ['263', '264']);
		const ana = await makeExtension(baseURL!, '263', 'Passwords one', 'Support');
		const ben = await makeExtension(baseURL!, '264', 'Passwords two', 'Support');
		await makeDevices(baseURL!, [
			{ extensionId: ana, name: 'Desk 263', kind: 'desk_phone' },
			{ extensionId: ben, name: 'Fax 264', kind: 'adapter' },
			{ extensionId: ben, name: 'Browser 264', kind: 'web' }
		]);
		await openExtensions(page, '?q=Passwords');
		await page.getByRole('checkbox', { name: 'Select 263' }).check();
		await page.getByRole('checkbox', { name: 'Select 264' }).check();
		await expect(page.getByText('2 extensions selected')).toBeVisible();
		await page.getByRole('button', { name: 'New SIP passwords' }).click();
		await confirm(page, 'Make new SIP passwords?', 'Make new passwords');

		const logins = dialog(page, 'New SIP logins');
		await stepUpIfAsked(page, logins);
		await expect(logins.getByText(/Copy the passwords now/)).toBeVisible();
		// The desk phone and the adapter; the web caller keeps its short-lived credentials
		await expect(logins.getByRole('row', { name: /Desk 263/ }).getByText(/^[0-9a-f]{40}$/)).toBeVisible();
		await expect(logins.getByRole('row', { name: /Fax 264/ }).getByText(/^[0-9a-f]{40}$/)).toBeVisible();
		await expect(logins.getByRole('row', { name: /Browser 264/ })).toHaveCount(0);
		await expectNoAxeViolations(page);
		await logins.getByRole('button', { name: 'Done' }).click();
		await expect(page.getByText('2 extensions selected')).toHaveCount(0);
		await deleteNumbers(baseURL!, ['263', '264']);
	});
});

test('changes the selected extensions together, and none when one cannot take it', async ({
	page,
	baseURL,
	problems
}) => {
	// The refused request, for an extension that went meanwhile
	problems.allow.push(/404/);
	await deleteNumbers(baseURL!, ['287', '288']);
	await makeExtension(baseURL!, '287', 'Together one');
	await makeExtension(baseURL!, '288', 'Together two');
	await openExtensions(page, '?q=Together');
	await page.getByRole('checkbox', { name: 'Select all on this page' }).check();
	await page.getByRole('button', { name: 'Change…' }).click();
	const s = sheet(page, 'Change 2 extensions');
	await expect(s.getByRole('button', { name: 'Change', exact: true })).toBeDisabled();
	await s.getByRole('combobox', { name: /^Outside calls/ }).selectOption({ label: 'Internal only' });
	await s.getByRole('combobox', { name: 'Status', exact: true }).selectOption({ label: 'Off' });
	await expectNoAxeViolations(page);

	// One of them goes meanwhile: nothing changes
	await deleteNumbers(baseURL!, ['288']);
	await s.getByRole('button', { name: 'Change', exact: true }).click();
	await expect(s.getByText('This extension does not exist.')).toBeVisible();
	await s.getByRole('button', { name: 'Cancel' }).click();
	await makeExtension(baseURL!, '288', 'Together two');
	await page.reload();
	await expect(page.getByRole('row', { name: /Together one/ }).getByText('All numbers')).toBeVisible();

	await page.getByRole('checkbox', { name: 'Select all on this page' }).check();
	await page.getByRole('button', { name: 'Change…' }).click();
	await s.getByRole('combobox', { name: /^Outside calls/ }).selectOption({ label: 'Internal only' });
	await s.getByRole('button', { name: 'Change', exact: true }).click();
	await expect(toast(page, '2 extensions changed.')).toBeVisible();
	for (const name of ['one', 'two'])
		await expect(
			page.getByRole('row', { name: new RegExp(`Together ${name}`) }).getByText('Internal only')
		).toBeVisible();
	await deleteNumbers(baseURL!, ['287', '288']);
});

test('changes where the selected extensions forward calls and their greeting', async ({ page, baseURL }) => {
	await deleteNumbers(baseURL!, ['285', '286']);
	await makeExtension(baseURL!, '285', 'Forward one');
	await makeExtension(baseURL!, '286', 'Forward two');
	await openExtensions(page, '?q=Forward');
	await page.getByRole('checkbox', { name: 'Select all on this page' }).check();
	await page.getByRole('button', { name: 'Change…' }).click();
	const s = sheet(page, 'Change 2 extensions');
	await s.getByRole('combobox', { name: 'Forwarding of the status' }).selectOption({ label: 'Away' });
	// A status alone changes nothing
	await expect(s.getByRole('button', { name: 'Change', exact: true })).toBeDisabled();
	await s
		.getByRole('group', { name: 'When nobody answers' })
		.getByRole('combobox')
		.selectOption({ label: 'Voicemail' });
	const busy = s.getByRole('group', { name: 'When busy' });
	await busy.getByRole('combobox', { name: /^Where calls go for/ }).selectOption({ label: 'Queue' });
	const queue = busy.getByRole('combobox', { name: /^Destination for/ });
	await pickFrom(queue, '700');
	const place = { kind: 'queue', id: expect.stringMatching(/^\d+$/) as unknown };
	await s.getByRole('combobox', { name: 'Voicemail greeting' }).selectOption({ label: 'Default prompt' });
	await expectNoAxeViolations(page);
	const saved = page.waitForRequest((r) => r.url().endsWith('/api/extensions/bulk/update'));
	await s.getByRole('button', { name: 'Change', exact: true }).click();
	const own = { kind: 'voicemail', id: '' };
	expect((await saved).postDataJSON()).toMatchObject({
		forwarding: {
			status: 'away',
			forward: { no_answer: { internal: own, external: own }, busy: { internal: place, external: place } }
		},
		greeting: { kind: 'unavailable', from_extension_id: '' }
	});
	await expect(toast(page, '2 extensions changed.')).toBeVisible();
	await deleteNumbers(baseURL!, ['285', '286']);
});

test('Add several checks first, leaves out a taken number and adds the rest', async ({ page, baseURL }) => {
	await deleteNumbers(baseURL!, ['270', '271', '272']);
	await makeExtension(baseURL!, '271', 'Already here');
	await openExtensions(page);
	await more(page, 'Add several…');
	const s = sheet(page, 'Add several extensions');
	await s.getByRole('textbox', { name: /^First number/ }).fill('270');
	await s.getByRole('textbox', { name: /^How many/ }).fill('3');
	await s.getByRole('textbox', { name: /^Name/ }).fill('Desk {number}');
	await s.getByRole('button', { name: 'Check' }).click();
	await expect(s.getByText('1 row is left out. Extensions to add: 2.')).toBeVisible();
	const twin = s.getByRole('row', { name: /Desk 271/ });
	await expect(twin.getByText('Left out')).toBeVisible();
	await expect(twin.getByText('This internal number belongs to something else already.')).toBeVisible();
	await expectNoAxeViolations(page);
	await s.getByRole('button', { name: 'Add 2 extensions' }).click();
	await expect(toast(page, '2 extensions added.')).toBeVisible();
	await expect(page.getByRole('row', { name: /Desk 272/ })).toBeVisible();
	await deleteNumbers(baseURL!, ['270', '271', '272']);
});

test('imports a CSV in 3CX layout after a preview of every row', async ({ page, baseURL }) => {
	await deleteNumbers(baseURL!, ['280', '281']);
	const free = '+493023125281';
	await freshNumber(baseURL!, free);
	const csv = [
		'Number,FirstName,LastName,EmailAddress,DID,Department,MAC',
		'280,Import,One,,,Support,000b82000001',
		// The support queue's number, which stays there, and one that leads nowhere
		'281,Import,Two,,+49 30 23125006:+49 30 23125281,,',
		'200,Taken,Row,,,,',
		',No,Number,,,,'
	].join('\r\n');
	await openExtensions(page);
	await more(page, 'Import CSV…');
	const s = sheet(page, 'Import extensions');
	await s
		.getByLabel('CSV file')
		.setInputFiles({ name: 'users.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });
	await expect(s.getByText('Columns not read: MAC.')).toBeVisible();
	await expect(s.getByText('2 rows are left out. Rows to import: 2.')).toBeVisible();
	await expect(s.getByRole('row', { name: /Import One/ }).getByText('Support')).toBeVisible();
	const two = s.getByRole('row', { name: /Import Two/ });
	await expect(two.getByText('+493023125006 already leads somewhere')).toBeVisible();
	await expect(two.getByText(free, { exact: true })).toBeVisible();
	await expect(s.getByText('Number: This cell is empty.')).toBeVisible();
	await expectNoAxeViolations(page);
	await s.getByRole('button', { name: 'Import 2 rows' }).click();
	await expect(toast(page, '2 rows imported.')).toBeVisible();

	await page.getByRole('searchbox', { name: 'Search number or name' }).fill('Import Two');
	await expect(page).toHaveURL(/q=Import/);
	await expect(page.getByRole('row', { name: /Import One/ })).toHaveCount(0);
	await page
		.getByRole('row', { name: /Import Two/ })
		.getByRole('button', { name: /^281/ })
		.click();
	await expect(page.getByRole('heading', { level: 1, name: '281 Import Two' })).toBeVisible();
	const dids = page.getByRole('table', { name: 'DIDs' });
	await expect(dids.getByText(free)).toBeVisible();
	await expect(dids.getByText('+493023125006')).toHaveCount(0);
	await deleteNumbers(baseURL!, ['280', '281']);
	await freshNumber(baseURL!, free, false);
});

test('exports the filtered list as CSV in 3CX layout', async ({ page }) => {
	await openExtensions(page, '?link=none');
	await expect(page.getByRole('row', { name: /Meeting room/ })).toBeVisible();
	const download = page.waitForEvent('download');
	await more(page, 'Export CSV');
	const file = await download;
	expect(file.suggestedFilename()).toMatch(/^extensions-.*\.csv$/);
	const text = fs.readFileSync((await file.path())!, 'utf8');
	const lines = text.trim().split('\r\n');
	expect(lines[0]).toBe(
		'Number,FirstName,LastName,EmailAddress,OutboundCallerID,DID,Department,Disabled,OutboundCalls,EmergencyCallerID,RingSeconds,ShowNumber,HideInPhonebook'
	);
	expect(lines).toContain('210,Meeting,room,,,,Fernhill IT,0,national,,0,department,0');
	expect(lines).toContain('211,Door,phone,,,,Fernhill IT,1,internal,,0,department,0');
	expect(text).not.toContain('Clara');
});

test('the number plan shows the space, the free runs and what owns each number', async ({ page }) => {
	await page.goto(`${UI}/extensions/plan`);
	await expect(page.getByRole('heading', { level: 1, name: 'Number plan' })).toBeVisible();
	await expect(page.getByText('Numbers 100 to 999, the default space.')).toBeVisible();
	const free = page.getByRole('table', { name: 'Free numbers' });
	await expect(free.getByRole('row', { name: '100 109 10' })).toBeVisible();
	await expect(free.getByRole('row', { name: '111 111 1' })).toBeVisible();
	await expectNoAxeViolations(page);
	await page.getByRole('searchbox', { name: 'Search numbers and names' }).fill('Lea');
	await expect(page).toHaveURL(/q=Lea/);
	const taken = page.getByRole('table', { name: 'Taken numbers' });
	await expect(taken.getByRole('row')).toHaveCount(2);
	await taken.getByRole('link', { name: 'Lea Brandt' }).click();
	await expect(page.getByRole('heading', { level: 1, name: '202 Lea Brandt' })).toBeVisible();
});

test("a person's page shows their extension and devices", async ({ page }) => {
	await page.goto(`${UI}/admin/people?q=e2e_receptionist`);
	await page.getByRole('link', { name: /Lea Brandt/ }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Lea Brandt' })).toBeVisible();
	await expect(page.getByText('Extension 202')).toBeVisible();
	await expect(page.getByRole('list', { name: 'Devices' }).getByRole('listitem')).toHaveCount(3);
	await page.getByRole('link', { name: 'Extension page' }).click();
	await expect(page.getByRole('heading', { level: 1, name: '202 Lea Brandt' })).toBeVisible();
});

test.describe('a group admin of Sales', () => {
	test.use({ role: 'group_admin' });

	test("sees only Sales's extensions", async ({ page }) => {
		await openExtensions(page);
		await expect(page.getByRole('row', { name: /Tobias Lang/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /Clara Fernhill/ })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add extension' })).toBeVisible();
	});
});

test.describe('a user', () => {
	test.use({ role: 'user' });

	test('may not open the extensions', async ({ page }) => {
		await page.goto(`${UI}/extensions`);
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
	});
});
