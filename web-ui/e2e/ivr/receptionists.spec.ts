/**
 * Digital receptionists against a seeded server (.github/test-stack/up.sh):
 * the list, the seeded main menu with its key table, a key added and
 * saved, a greeting recording uploaded, listened to and removed, a new
 * menu added and deleted, and the page closed to a user. The tests change
 * the seeded menus, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test ivr
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open } from '../people/actions.ts';
import { more } from '../callflows/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** Half a second of a 16-bit mono tone at 16 kHz, as a WAV file */
function wav(): Buffer {
	const n = 8000;
	const b = Buffer.alloc(44 + 2 * n);
	b.write('RIFF', 0);
	b.writeUInt32LE(36 + 2 * n, 4);
	b.write('WAVEfmt ', 8);
	b.writeUInt32LE(16, 16);
	b.writeUInt16LE(1, 20);
	b.writeUInt16LE(1, 22);
	b.writeUInt32LE(16000, 24);
	b.writeUInt32LE(32000, 28);
	b.writeUInt16LE(2, 32);
	b.writeUInt16LE(16, 34);
	b.write('data', 36);
	b.writeUInt32LE(2 * n, 40);
	for (let i = 0; i < n; i++)
		b.writeInt16LE(Math.round(Math.sin((2 * Math.PI * 440 * i) / 16000) * 8000), 44 + 2 * i);
	return b;
}

async function openMain(page: import('@playwright/test').Page) {
	await open(page, '/admin/incoming-calls/menus', /^(Incoming calls|Menus)$/);
	await page.getByRole('row', { name: /Main menu/ }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Main menu' })).toBeVisible();
}

test.describe('IVR menus as the owner', () => {
	test('lists the seeded menus by number, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls/menus', /^(Incoming calls|Menus)$/);
		await expect(page.getByRole('row', { name: /800.*Main menu/ })).toContainText('5 keys');
		await expect(page.getByRole('row', { name: /801.*Support menu/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /802.*After hours/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('the main menu shows its keys, greetings, behaviour and office hours', async ({ page }) => {
		await openMain(page);
		await expect(page.getByRole('combobox', { name: 'Where key 2 sends the call' })).toHaveValue(
			/^ivr_menu:/
		);
		await expect(page.getByRole('combobox', { name: 'What key 9 does' })).toHaveValue('language');
		await expect(
			page.getByRole('checkbox', { name: 'Callers may dial an extension during the menu' })
		).toBeChecked();
		await expect(page.getByRole('combobox', { name: 'Office hours', exact: true })).toHaveValue(/\d+/);
		await expect(page.getByRole('combobox', { name: 'While closed' })).toHaveValue(/^ivr_menu:/);
		await expectNoAxeViolations(page);
	});

	test('a new key goes to the support menu and is saved', async ({ page }) => {
		await openMain(page);
		await page.getByRole('button', { name: 'Add key' }).click();
		const destination = page.getByRole('combobox', { name: 'Where key 2 sends the call' });
		await expect(destination).toHaveCount(1);
		const keySelects = page.getByRole('combobox', { name: /^Key of row/ });
		const last = keySelects.last();
		await expect(last).toHaveValue('3');
		await page
			.getByRole('combobox', { name: 'Where key 3 sends the call' })
			.selectOption({ label: 'Menu 801, Support menu' });
		await page
			.getByRole('combobox', { name: 'What the menu says for key 3' })
			.selectOption({ label: 'For technical support, press the key' });
		const sent = nextRequest(page, 'PATCH', /^\/api\/ivr-menus\/\d+$/);
		const answered = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && /\/api\/ivr-menus\/\d+$/.test(r.url())
		);
		await page.getByRole('button', { name: 'Save the menu' }).click();
		const options = bodyOf(await sent).options as {
			key: string;
			destination: { kind: string } | null;
			prompt: string;
		}[];
		expect(options.find((o) => o.key === '3')).toMatchObject({
			destination: { kind: 'ivr_menu' },
			prompt: 'ivr.option_support'
		});
		expect((await answered).ok()).toBe(true);
		await page.reload();
		await expect(page.getByRole('combobox', { name: 'Where key 3 sends the call' })).toHaveValue(
			/^ivr_menu:/
		);
	});

	test('a key may send callers to a mailbox', async ({ page }) => {
		await openMain(page);
		const target = page.getByRole('combobox', { name: 'Where key 3 sends the call' });
		await target.selectOption({ label: 'Voicemail 200, Clara Fernhill' });
		const answered = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && /\/api\/ivr-menus\/\d+$/.test(r.url())
		);
		await page.getByRole('button', { name: 'Save the menu' }).click();
		expect((await answered).ok()).toBe(true);
		await page.reload();
		await expect(target).toHaveValue(/^voicemail:/);
	});

	test('a greeting recording is uploaded, plays and is removed', async ({ page }) => {
		await openMain(page);
		const greeting = page.locator('li.greeting[data-language="default"]');
		await greeting
			.getByLabel('Recording')
			.setInputFiles({ name: 'greeting.wav', mimeType: 'audio/wav', buffer: wav() });
		const sent = nextRequest(page, 'PUT', /^\/api\/ivr-menus\/\d+\/greetings\/default\/recording$/);
		await greeting.getByRole('button', { name: 'Upload' }).click();
		await sent;
		await expect(page.getByText('The recording plays from now on.')).toBeVisible();
		const audio = greeting.locator('audio');
		await expect(audio).toBeVisible();
		const src = await audio.getAttribute('src');
		const answer = await page.request.get(new URL(src ?? '', page.url()).toString());
		expect(answer.headers()['content-type']).toBe('audio/wav');
		await greeting.getByRole('button', { name: 'Remove recording…' }).click();
		await confirm(page, 'Remove the recording?', 'Remove recording');
		await expect(page.getByText('The recording was removed.')).toBeVisible();
		await expect(greeting.locator('audio')).toHaveCount(0);
	});

	test('a failed menu preview explains why conversion cannot start', async ({ page, problems }) => {
		problems.allow.push(/http 503: POST .*\/api\/call-flows\/from-menu$|status of 503/);
		await openMain(page);
		await page.route('**/api/call-flows/from-menu', (route) =>
			route.fulfill({ status: 503, json: { success: false } })
		);
		await page.getByRole('button', { name: 'Turn into a call flow' }).click();
		const sheet = dialog(page, 'Turn into a call flow');
		await expect(sheet.getByText(/The menu preview could not be loaded/)).toBeVisible();
		await expect(sheet.getByRole('button', { name: 'Turn into a call flow' })).toBeDisabled();
	});

	test('the main menu turns into a call flow on a number of its own and the menu stays', async ({ page }) => {
		await openMain(page);
		const menuUrl = page.url();
		await page.getByRole('button', { name: 'Turn into a call flow' }).click();
		const sheet = dialog(page, 'Turn into a call flow');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('811');
		// What the flow leaves out shows before anything moves, and moving
		// the numbers starts unticked then (P100); the seeded numbers stay
		// with the menu for the other tests
		await expect(sheet.getByText(/Left out: .*dialling an extension during the menu/)).toBeVisible();
		const move = sheet.getByRole('checkbox', { name: "Send the menu's numbers to the call flow" });
		await expect(move).toBeEnabled();
		await expect(move).not.toBeChecked();
		const req = nextRequest(page, 'POST', /\/api\/call-flows\/from-menu$/);
		await sheet.getByRole('button', { name: 'Turn into a call flow' }).click();
		expect(bodyOf(await req)).toMatchObject({ number: '811', move_numbers: false, accept_left: [] });
		await expect(page.getByText(/The call flow is published\./).first()).toBeVisible();
		await expect(page.getByText(/Left out: .*dialling an extension during the menu/).first()).toBeVisible();
		await expect(page.getByRole('list', { name: 'The flow, step by step' })).toBeVisible();
		await expect(page.getByRole('heading', { level: 1, name: /811/ })).toBeVisible();
		await more(page, 'Delete call flow…');
		await confirm(page, 'Delete Main menu?', 'Delete');
		await page.goto(menuUrl);
		await expect(page.getByRole('button', { name: 'Turn into a call flow' })).toBeVisible();
	});

	test('a new menu takes a free number and is deleted again', async ({ page }) => {
		await open(page, '/admin/incoming-calls/menus', /^(Incoming calls|Menus)$/);
		await page.getByRole('button', { name: 'Add menu' }).click();
		const sheet = dialog(page, 'Add an IVR menu');
		await sheet.getByRole('textbox', { name: 'Name' }).fill('Night line');
		await sheet.getByRole('textbox', { name: 'Number' }).fill('810');
		await sheet.getByRole('button', { name: 'Add menu' }).click();
		await expect(page.getByRole('heading', { level: 1, name: 'Night line' })).toBeVisible();
		await expect(page.getByText(/Callers who dial 810/)).toBeVisible();
		await page.getByRole('button', { name: 'Delete…' }).click();
		await confirm(page, 'Delete the menu?', 'Delete menu');
		await expect(page.getByRole('heading', { level: 1, name: /^(Incoming calls|Menus)$/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /Night line/ })).toHaveCount(0);
	});
});

test.describe('IVR menus as a user', () => {
	test.use({ role: 'user' });

	test('the page is closed to a user', async ({ page }) => {
		await page.goto(`${UI}/receptionists`);
		await expect(page.getByRole('heading', { level: 1, name: 'Digital receptionists' })).toHaveCount(0);
	});
});
