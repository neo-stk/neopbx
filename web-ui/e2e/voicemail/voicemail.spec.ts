/**
 * Voicemail against a seeded server (.github/test-stack/up.sh): the
 * owner's messages with the player, marking, forwarding and deleting; the
 * greetings and the box's settings with its PIN; the list of mailboxes
 * with a shared mailbox made and deleted; the server's settings; and what
 * a user sees. The seed leaves four messages in Clara's box (200), two in
 * Ben's (301) and two in the shared box 690 of Support, which Ben and
 * Mira listen to. The tests change the server's data, so they run in
 * order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test voicemail
 */
import { expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu, stepUp } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { expectToast, sheet } from '../ringgroups/actions.ts';
import { test } from './box.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The refusals the tests ask for are no failures */
test.use({ allowProblems: /http 4(00|03|09): (PUT|PATCH|POST) .*\/api\/voicemail|status of 4(00|03|09)/ });

/** Half a second of a 440 Hz tone as a 16-bit 8 kHz WAV file */
function toneWAV(): Buffer {
	const rate = 8000;
	const n = rate / 2;
	const b = Buffer.alloc(44 + n * 2);
	b.write('RIFF', 0);
	b.writeUInt32LE(36 + n * 2, 4);
	b.write('WAVEfmt ', 8);
	b.writeUInt32LE(16, 16);
	b.writeUInt16LE(1, 20);
	b.writeUInt16LE(1, 22);
	b.writeUInt32LE(rate, 24);
	b.writeUInt32LE(rate * 2, 28);
	b.writeUInt16LE(2, 32);
	b.writeUInt16LE(16, 34);
	b.write('data', 36);
	b.writeUInt32LE(n * 2, 40);
	for (let i = 0; i < n; i++)
		b.writeInt16LE(Math.round(9000 * Math.sin((2 * Math.PI * 440 * i) / rate)), 44 + i * 2);
	return b;
}

test.describe('My voicemail', () => {
	test("lists Clara's messages with new and heard; axe finds nothing", async ({ page }) => {
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		const lena = page.getByRole('row', { name: /Lena Brandt/ });
		await expect(lena).toContainText('New');
		await expect(lena).toContainText('0:14');
		await expect(page.getByRole('row', { name: /Malte Ostermann/ })).toContainText('Heard');
		await expect(page.getByRole('row', { name: /Unknown caller/ })).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a message opens with its player; playing it marks it heard', async ({ page }) => {
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		await page.getByRole('row', { name: /Lena Brandt/ }).click();
		const s = sheet(page, 'Lena Brandt');
		await expect(s.getByRole('group', { name: 'Message from Lena Brandt' })).toBeVisible();
		// Play is a large round key, easy to hit
		const play = await s.getByRole('button', { name: 'Play recording' }).boundingBox();
		expect(play?.width).toBeGreaterThanOrEqual(48);
		const player = s.locator('audio');
		const src = await player.getAttribute('src');
		const audio = await page.request.get(src!);
		expect(audio.status()).toBe(200);
		expect(audio.headers()['content-type']).toBe('audio/wav');
		expect((await audio.body()).subarray(0, 4).toString()).toBe('RIFF');
		const marked = nextRequest(page, 'PATCH', /^\/api\/voicemail\/messages\/\d+$/);
		await player.dispatchEvent('play');
		expect(bodyOf(await marked)).toEqual({ heard: true });
		await s.getByRole('button', { name: 'Close' }).first().click();
		await expect(page.getByRole('row', { name: /Lena Brandt/ })).toContainText('Heard');
		await expectNoAxeViolations(page);
	});

	test('the new filter, mark as new, and forwarding a copy to the shared mailbox', async ({ page }) => {
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		await rowMenu(page, 'Actions for the message from Lena Brandt', 'Mark as new');
		await expectToast(page, 'Marked as new.');
		await page.getByRole('group', { name: 'Show' }).getByRole('button', { name: 'New' }).click();
		await expect(page.getByRole('row', { name: /Malte Ostermann/ })).toHaveCount(0);
		await expect(page.getByRole('row', { name: /Lena Brandt/ })).toBeVisible();
		await rowMenu(page, 'Actions for the message from Lena Brandt', 'Forward…');
		const d = dialog(page, 'Forward the message');
		await d.getByRole('combobox', { name: /To the mailbox/ }).selectOption({ label: '690 Support mailbox' });
		const sent = nextRequest(page, 'POST', /^\/api\/voicemail\/messages\/\d+\/forward$/);
		await d.getByRole('button', { name: 'Forward' }).click();
		expect(bodyOf(await sent).box_id).toBeTruthy();
		await expectToast(page, 'A copy went to 690 Support mailbox.');
	});

	test('deletes a message after asking', async ({ page }) => {
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		await rowMenu(page, /Actions for the message from Unknown caller/, 'Delete…');
		await confirm(page, 'Delete this message?', 'Delete message');
		await expectToast(page, 'The message was deleted.');
		await expect(page.getByRole('row', { name: /Unknown caller/ })).toHaveCount(0);
	});

	test('uploads a busy greeting, then deletes it; the default plays again', async ({ page, ownBox }) => {
		await open(page, `/phone/voicemail/manage?tab=greetings&box=${ownBox}`, 'Voicemail settings');
		const busy = page.getByRole('row', { name: /On a call/ });
		await expect(busy).toContainText('Default prompt');
		await rowMenu(page, 'Actions for On a call', 'Upload…');
		const d = dialog(page, 'Upload the greeting On a call');
		await d
			.locator('input[type=file]')
			.setInputFiles({ name: 'busy.wav', mimeType: 'audio/wav', buffer: toneWAV() });
		await d.getByRole('button', { name: 'Upload' }).click();
		await expectToast(page, 'The greeting On a call was saved.');
		await expect(busy).toContainText('Uploaded');
		await expectNoAxeViolations(page);
		await rowMenu(page, 'Actions for On a call', 'Delete…');
		await confirm(page, 'Delete this greeting?', 'Delete greeting');
		await expect(busy).toContainText('Default prompt');
	});

	test('changes the mail and refuses a trivial PIN before it takes a good one', async ({ page }) => {
		await open(page, '/phone/voicemail/manage?tab=settings', 'Voicemail settings');
		await page.getByRole('combobox', { name: 'Mail about new messages' }).selectOption('attach');
		const saved = nextRequest(page, 'PATCH', /^\/api\/voicemail\/boxes\/\d+$/);
		await page.getByRole('button', { name: /Save/ }).first().click();
		expect(bodyOf(await saved)).toEqual({ delivery: 'attach' });
		await page.getByRole('button', { name: 'Change PIN…' }).click();
		const d = dialog(page, 'Change PIN…');
		await d.getByLabel('New PIN').fill('1111');
		await d.getByLabel('The same PIN again').fill('1111');
		await d.getByRole('button', { name: 'Save PIN' }).click();
		await expect(d.getByText(/too easy to guess/)).toBeVisible();
		await d.getByLabel('New PIN').fill('48261');
		await d.getByLabel('The same PIN again').fill('48261');
		await d.getByRole('button', { name: 'Save PIN' }).click();
		await expectToast(page, 'The PIN was saved.');
		await expectNoAxeViolations(page);
	});
});

test.describe('Mailboxes', () => {
	test('lists the boxes, adds a shared mailbox with a member and deletes it', async ({ page }) => {
		await open(page, '/admin/incoming-calls/voicemail', /^(Incoming calls|Shared voicemail)$/);
		await expect(page.getByRole('row', { name: /^690 Support mailbox/ })).toContainText('Shared mailbox');
		await expect(page.getByRole('row', { name: /^200 Clara Fernhill/ })).not.toContainText('mailbox');
		await expectNoAxeViolations(page);
		await page.getByRole('button', { name: 'Add shared mailbox' }).click();
		const s = sheet(page, 'Add a shared mailbox');
		await s.getByRole('textbox', { name: 'Name' }).fill('Accounting mailbox');
		await s.getByRole('textbox', { name: /^Number/ }).fill('691');
		const sent = nextRequest(page, 'POST', /^\/api\/voicemail\/boxes$/);
		await s.getByRole('button', { name: 'Add shared mailbox' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Accounting mailbox',
			number: '691',
			delivery: 'notify'
		});
		await expectToast(page, 'Accounting mailbox was added.');
		await rowMenu(page, 'Actions for 691 Accounting mailbox', 'Delete…');
		await confirm(page, 'Delete this mailbox?', 'Delete mailbox');
		await expectToast(page, '691 Accounting mailbox was deleted.');
	});

	test('the settings tab saves how long messages stay', async ({ page }) => {
		await open(page, '/admin/incoming-calls/voicemail?tab=settings', /^(Incoming calls|Shared voicemail)$/);
		const field = page.getByRole('spinbutton', { name: 'Keep messages for days' });
		await expect(field).toHaveValue('365');
		await field.fill('90');
		const saved = page.waitForResponse(
			(r) => r.request().method() === 'PATCH' && r.url().endsWith('/api/voicemail/settings') && r.ok()
		);
		await page.getByRole('button', { name: /Save/ }).first().click();
		// A save needs the password again, unless the owner's session stepped
		// up in the last five minutes
		const ask = dialog(page, 'Confirm it is you');
		await Promise.race([saved, ask.waitFor()]);
		if (await ask.isVisible()) await stepUp(page, e2ePassword());
		expect(bodyOf((await saved).request())).toEqual({ retention_days: 90 });
		await expect(field).toHaveValue('90');
		await expectNoAxeViolations(page);
	});
});

test.describe('As a user', () => {
	test.use({ role: 'user' });

	test('Ben sees his own box and the shared box he listens to, and no list of all boxes', async ({
		page
	}) => {
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		const picker = page.getByRole('group', { name: 'Mailbox' });
		await expect(picker.getByRole('button', { name: /^301/ })).toHaveAttribute('aria-pressed', 'true');
		await expect(page.getByRole('row', { name: /Ines Kowalski/ })).toBeVisible();
		await picker.getByRole('button', { name: /^690 Support mailbox/ }).click();
		await expect(page.getByRole('row', { name: /Tobias Reuter/ })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Settings' })).toHaveCount(0);
		await page.goto('/admin/incoming-calls/voicemail');
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('Ben forwards a message to Mira outside his personal mailbox list', async ({ page }) => {
		const listed = nextRequest(page, 'GET', /^\/api\/voicemail\/boxes\/\d+\/messages$/);
		await open(page, '/phone/voicemail/manage', 'Voicemail settings');
		const source = new URL((await listed).url()).pathname.split('/').at(-2);
		const targets = nextRequest(page, 'GET', /^\/api\/voicemail\/forward-targets$/);
		await rowMenu(page, 'Actions for the message from Ines Kowalski', 'Forward…');
		const picker = dialog(page, 'Forward the message');
		await picker.getByRole('combobox', { name: /To the mailbox/ }).selectOption({ label: '300 Mira Novak' });
		expect(new URL((await targets).url()).searchParams.get('source_box_id')).toBe(source);
		await picker.getByRole('button', { name: 'Forward' }).click();
		await expectToast(page, 'A copy went to 300 Mira Novak.');
	});

	test('Ben forwards calls nobody answers to the shared mailbox, and back', async ({ page }) => {
		await open(page, '/phone/status', 'Status and forwarding');
		const rules = page.locator('.forwarding-form');
		await rules.getByRole('checkbox', { name: 'Same for all callers' }).first().check();
		const noAnswer = rules.getByRole('combobox', {
			name: 'Where calls go for When nobody answers: all callers'
		});
		await noAnswer.selectOption('voicemail');
		const box = rules.getByRole('combobox', { name: 'Mailbox for When nobody answers: all callers' });
		await expect(box.locator('option')).toContainText([
			'Choose a mailbox',
			'301 Ben Schulz',
			'690 Support mailbox'
		]);
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('A rule of Available misses its extension or number.')).toBeVisible();
		await box.selectOption({ label: '690 Support mailbox' });
		const saved = nextRequest(page, 'PATCH', /\/forwarding$/);
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		expect(JSON.stringify(bodyOf(await saved))).toContain('"kind":"voicemail"');
		await expect(page.getByText('Forwarding saved.')).toBeVisible();

		await page.reload();
		await expect(noAnswer).toHaveValue('voicemail');
		await expect(box.locator('option:checked')).toHaveText('690 Support mailbox');
		await expectNoAxeViolations(page);

		await noAnswer.selectOption('');
		await page.getByRole('button', { name: 'Save forwarding' }).click();
		await expect(page.getByText('Forwarding saved.')).toBeVisible();
	});
});
