/**
 * A voicemail greeting recorded in the browser, against a seeded server:
 * Chromium's fake microphone beeps, the dialog records it, plays it back
 * and saves it through the upload route. And what an administrator finds
 * in the voicemail settings of a person and of the server.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test voicemail/record
 */
import { expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { test } from './box.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
test.use({
	permissions: ['microphone'],
	launchOptions: { args: ['--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream'] }
});

test('records a greeting with the microphone, listens to it and saves it', async ({ page, ownBox }) => {
	await open(page, `/phone/voicemail/manage?tab=greetings&box=${ownBox}`, 'Voicemail settings');
	const row = page.getByRole('row', { name: /For a while/ });
	await expect(row).toContainText('Default prompt');
	await rowMenu(page, 'Actions for For a while', 'Record with the microphone…');
	const d = dialog(page, 'Record For a while');
	await expectNoAxeViolations(page);
	await d.getByRole('button', { name: 'Start recording' }).click();
	const clock = d.getByRole('timer', { name: 'Length of the recording' });
	await expect(clock).toContainText('0:02');
	// The fake microphone beeps once a second, so looking once a second, as
	// poll does after a while, can miss every beep
	await expect
		.poll(async () => Number(await d.getByRole('meter').getAttribute('aria-valuenow')), { intervals: [50] })
		.toBeGreaterThan(0);
	await d.getByRole('button', { name: 'Stop' }).click();
	// The page may play what the browser holds
	const length = await d.locator('audio').evaluate(
		(a: HTMLAudioElement) =>
			new Promise<number>((resolve, reject) => {
				a.onerror = () => reject(new Error(a.error?.message ?? 'does not play'));
				a.onloadedmetadata = () => resolve(a.duration);
				a.load();
			})
	);
	expect(length).toBeGreaterThan(1);
	await expectNoAxeViolations(page);
	const sent = nextRequest(page, 'PUT', /^\/api\/voicemail\/boxes\/\d+\/greetings\/temporary$/);
	await d.getByRole('button', { name: 'Save' }).click();
	await sent;
	await expectToast(page, 'The greeting For a while was saved.');
	await expect(row).toContainText('Recorded');
	const box = new URL((await sent).url()).pathname;
	const audio = await page.request.get(`${box}/audio`);
	expect(audio.status()).toBe(200);
	expect((await audio.body()).length).toBeGreaterThan(20_000);

	await rowMenu(page, 'Actions for For a while', 'Delete…');
	await confirm(page, 'Delete this greeting?', 'Delete greeting');
	await expect(row).toContainText('Default prompt');
});

test('closing the dialog lets go of the microphone and sends nothing', async ({ page }) => {
	const uploads: string[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT') uploads.push(r.url());
	});
	await open(page, '/phone/voicemail/manage?tab=greetings', 'Voicemail settings');
	await page.evaluate(() => {
		const get = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices);
		navigator.mediaDevices.getUserMedia = async (c) => {
			const s = await get(c);
			(window as unknown as { mic: MediaStream }).mic = s;
			return s;
		};
	});
	await rowMenu(page, 'Actions for On a call', 'Record with the microphone…');
	const d = dialog(page, 'Record On a call');
	await d.getByRole('button', { name: 'Start recording' }).click();
	await expect(d.getByRole('button', { name: 'Stop' })).toBeVisible();
	await d.getByRole('button', { name: 'Cancel' }).click();
	await expect(d).toHaveCount(0);
	expect(
		await page.evaluate(() =>
			(window as unknown as { mic: MediaStream }).mic.getTracks().every((t) => t.readyState === 'ended')
		)
	).toBe(true);
	expect(uploads).toEqual([]);
});

test('an administrator lets the menu of a mailbox call out', async ({ page }) => {
	await open(page, '/phone/voicemail/manage?tab=settings', 'Voicemail settings');
	const dialOut = page.getByRole('checkbox', { name: 'Call any number from the dial-in menu' });
	await expect(dialOut).not.toBeChecked();
	await dialOut.click();
	const saved = nextRequest(page, 'PATCH', /^\/api\/voicemail\/boxes\/\d+$/);
	await page.getByRole('button', { name: /Save/ }).first().click();
	const sent = await saved;
	expect(bodyOf(sent)).toEqual({ dial_out: true });
	// The reload must not overtake the save
	expect((await sent.response())?.ok()).toBe(true);
	await page.reload();
	await expect(dialOut).toBeChecked();
	await dialOut.click();
	await page.getByRole('button', { name: /Save/ }).first().click();
	await expect(dialOut).not.toBeChecked();
});

test('deleting all messages asks twice, and the archive needs a backup target', async ({ page }) => {
	const purges: string[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/voicemail/purge')) purges.push(r.url());
	});
	await open(page, '/admin/incoming-calls/voicemail', /^(Incoming calls|Shared voicemail)$/);
	await page.getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Delete all messages…' }).click();
	const d = page
		.getByRole('alertdialog', { name: 'Delete all voicemail messages?' })
		.or(dialog(page, 'Delete all voicemail messages?'));
	const go = d.getByRole('button', { name: 'Delete all messages' });
	await expect(go).toBeDisabled();
	await d.getByRole('checkbox', { name: 'Delete them for good' }).check();
	await expect(go).toBeEnabled();
	await expectNoAxeViolations(page);
	await d.getByRole('button', { name: 'Cancel' }).click();
	expect(purges).toEqual([]);
	await open(page, '/admin/incoming-calls/voicemail?tab=settings', /^(Incoming calls|Shared voicemail)$/);
	await expect(page.getByRole('button', { name: 'Delete all messages…' })).toHaveCount(0);
	await expect(page.getByRole('combobox', { name: 'Archive to' })).toHaveValue('');
	await expect(page.getByRole('spinbutton', { name: 'Archive after (days)' })).toHaveCount(0);
});

test.describe('As a user', () => {
	test.use({ role: 'user' });

	test('Ben finds no switch for calling out of his own mailbox', async ({ page }) => {
		await open(page, '/phone/voicemail/manage?tab=settings', 'Voicemail settings');
		await expect(page.getByRole('checkbox', { name: 'No PIN from my own phones' })).toBeVisible();
		await expect(page.getByRole('checkbox', { name: 'Call any number from the dial-in menu' })).toHaveCount(
			0
		);
	});
});
