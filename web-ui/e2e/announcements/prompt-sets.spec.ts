/**
 * Prompt sets against a seeded server: one is added, a prompt of it is
 * uploaded, recorded with the microphone and recorded by phone (the call
 * itself is answered here: the test stack has no Asterisk), a department
 * chooses it, and deleting it gives the word back. The tests change the
 * server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test prompt-sets
 */
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });
test.use({
	permissions: ['microphone'],
	launchOptions: { args: ['--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream'] }
});

/** A second of a 440 Hz tone as a 16-bit 8 kHz WAV file */
function tone(): Buffer {
	const rate = 8000;
	const b = Buffer.alloc(44 + 2 * rate);
	b.write('RIFF', 0);
	b.writeUInt32LE(36 + 2 * rate, 4);
	b.write('WAVEfmt ', 8);
	b.writeUInt32LE(16, 16);
	b.writeUInt16LE(1, 20);
	b.writeUInt16LE(1, 22);
	b.writeUInt32LE(rate, 24);
	b.writeUInt32LE(rate * 2, 28);
	b.writeUInt16LE(2, 32);
	b.writeUInt16LE(16, 34);
	b.write('data', 36);
	b.writeUInt32LE(2 * rate, 40);
	for (let i = 0; i < rate; i++)
		b.writeInt16LE(Math.round(Math.sin((2 * Math.PI * 440 * i) / rate) * 8000), 44 + 2 * i);
	return b;
}

const sets = (page: Page) => page.getByRole('table', { name: 'Prompt sets' });
const openList = (page: Page) =>
	open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);

/** The sheet of the prompt a full queue plays, in the set Evening */
async function openPrompt(page: Page) {
	await openList(page);
	await sets(page)
		.getByRole('row', { name: /^Evening/ })
		.click();
	await expect(page.getByRole('heading', { level: 1, name: 'Evening' })).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search prompts' }).fill('queue.full');
	const row = page.getByRole('table', { name: 'Prompts' }).locator('tbody tr');
	await expect(row).toHaveCount(1);
	await row.click();
	const sheet = page.locator('.prompt-sheet');
	await expect(sheet).toBeVisible();
	return sheet;
}

test('a set is added and gets a recording from a file', async ({ page }) => {
	await openList(page);
	await expect(sets(page).getByRole('row', { name: /^Standard/ })).toContainText(
		'Everything without a prompt set of its own'
	);
	await page.getByRole('button', { name: 'Add prompt set' }).click();
	const add = dialog(page, 'Add prompt set');
	await expectNoAxeViolations(page);
	await add.getByRole('textbox', { name: 'Name' }).fill('Evening');
	await add.getByRole('button', { name: 'Add prompt set' }).click();
	await expect(page.getByRole('heading', { level: 1, name: 'Evening' })).toBeVisible();

	const sheet = await openPrompt(page);
	await sheet
		.getByLabel('Recording', { exact: true })
		.setInputFiles({ name: 'full.wav', mimeType: 'audio/wav', buffer: tone() });
	await expect(sheet.getByText('The recording plays from now on.')).toBeVisible();
	const src = await sheet.locator('audio').getAttribute('src');
	const answer = await page.request.get(new URL(src ?? '', page.url()).toString());
	expect(answer.headers()['content-type']).toBe('audio/wav');
	await expectNoAxeViolations(page);
});

test('it is recorded with the microphone, reading the words', async ({ page }) => {
	const sheet = await openPrompt(page);
	await sheet.getByRole('button', { name: 'Record', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Record with the microphone…' }).click();
	const d = dialog(page, 'Record');
	await expect(d.locator('.say')).not.toBeEmpty();
	await d.getByRole('button', { name: 'Start recording' }).click();
	await expect(d.getByRole('timer', { name: 'Length of the recording' })).toContainText('0:02');
	await d.getByRole('button', { name: 'Stop' }).click();
	const sent = nextRequest(page, 'PUT', /^\/api\/prompts\/sets\/\d+\/sounds\/queue\.full$/);
	await d.getByRole('button', { name: 'Save' }).click();
	expect(new URL((await sent).url()).searchParams.get('language')).toBe('en');
	await expect(d).toBeHidden();
	await expect(sheet.getByText('The recording plays from now on.')).toBeVisible();
});

test('it is recorded by phone, and changes only when it is saved', async ({ page }) => {
	const states = ['ringing', 'recording', 'ready'];
	const now = (state: string) => ({ success: true, data: { id: 'a1', call_id: 'c1', state } });
	await page.route(/\/api\/prompts\/phone-recording$/, (r) =>
		r.request().method() === 'POST'
			? r.fulfill({ status: 202, json: now('ringing') })
			: r.fulfill({ json: now(states.length > 1 ? (states.shift() ?? '') : 'ready') })
	);
	await page.route(/\/api\/prompts\/phone-recording\/audio$/, (r) =>
		r.fulfill({ contentType: 'audio/wav', body: tone() })
	);
	const uploads: string[] = [];
	page.on('request', (r) => {
		if (r.method() === 'PUT') uploads.push(r.url());
	});
	const sheet = await openPrompt(page);
	await sheet.getByRole('button', { name: 'Record', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Record by phone' }).click();
	const d = dialog(page, 'Record');
	await expect(d.getByRole('status').first()).toContainText('Your phone rings.');
	await expect(d.getByText('Recording. Press # or hang up when you are done.')).toBeVisible();
	await expect(d.getByRole('button', { name: 'Save' })).toBeVisible();
	await expectNoAxeViolations(page);
	expect(uploads).toEqual([]);
	await d.getByRole('button', { name: 'Save' }).click();
	await expect(d).toBeHidden();
	expect(uploads).toHaveLength(1);
	await sheet.getByRole('button', { name: 'Remove recording…' }).click();
	await confirm(page, 'Remove the recording?', 'Remove recording');
	await expect(sheet.getByText('The recording was removed.')).toBeVisible();
});

test('a department speaks with it until it is deleted', async ({ page }) => {
	await open(page, '/admin/people/departments', /^(People|Departments)$/);
	const row = page.getByRole('row', { name: /^Support/ });
	await row.click();
	await page.getByRole('button', { name: /^Edit/ }).first().click();
	const sheet = page.locator('.department-sheet');
	await sheet.getByRole('combobox', { name: 'Prompt set' }).selectOption({ label: 'Evening' });
	const sent = nextRequest(page, 'PATCH', /^\/api\/departments\/\d+$/);
	await sheet.getByRole('button', { name: 'Save' }).click();
	expect(bodyOf(await sent)).toEqual({ prompt_set_id: expect.stringMatching(/^\d+$/) as unknown as string });
	await expect(sheet).toBeHidden();

	await openList(page);
	await expect(sets(page).getByRole('row', { name: /^Evening/ })).toContainText('Department Support');
	await rowMenu(page, 'Actions for Evening', 'Delete…');
	await expect(dialog(page, 'Delete prompt set')).toContainText('In use: Department Support.');
	await confirm(page, 'Delete prompt set', 'Delete');
	await expectToast(page, 'Evening was deleted.');
	await expect(sets(page).getByRole('row', { name: /^Evening/ })).toHaveCount(0);
});

test.describe('Prompt sets as a user', () => {
	test.use({ role: 'user' });
	test('are closed', async ({ page }) => {
		await page.goto(`${UI}/admin/incoming-calls/announcements/sets/1`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});
