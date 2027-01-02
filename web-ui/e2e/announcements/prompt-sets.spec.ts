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
import { queueMenu } from '../queues/actions.ts';
import { UI, authFile, e2ePassword } from '../roles.ts';
import { keptSession, signInApi, uniqueName, write } from '../stack.ts';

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
const openList = (page: Page) => open(page, '/admin/incoming-calls/announcements', 'Announcements');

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

test('cancel ends the call that rings', async ({ page }) => {
	const now = { success: true, data: { id: 'a1', call_id: 'c1', state: 'ringing' } };
	await page.route(/\/api\/prompts\/phone-recording$/, (r) =>
		r.fulfill({ status: r.request().method() === 'POST' ? 202 : 200, json: now })
	);
	const sheet = await openPrompt(page);
	await sheet.getByRole('button', { name: 'Record', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Record by phone' }).click();
	const d = dialog(page, 'Record');
	await expect(d.getByRole('status').first()).toContainText('Your phone rings.');
	const cancelled = nextRequest(page, 'DELETE', /^\/api\/prompts\/phone-recording$/);
	await d.getByRole('button', { name: 'Cancel' }).click();
	await cancelled;
	await expect(d).toBeHidden();
});

test('a department speaks with it until it is deleted', async ({ page }) => {
	await open(page, '/admin/people/departments', 'Departments');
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

/**
 * Who edits departments, extensions, queues and menus without seeing the
 * prompt set they name: the sheets open and save as before, without asking
 * for the sets or with the choice they cannot read, and the set stays.
 */
test.describe('Sheets that name a prompt set the person does not see', () => {
	test.use({ role: 'anonymous' });
	for (const sees of [false, true])
		test(
			sees ? 'keep a set of another department' : 'load without the choice',
			async ({ page, context, baseURL }) => {
				test.slow();
				const owner = await keptSession(baseURL!, authFile('owner'));
				const id = uniqueName(sees ? 'far' : 'blind');
				const undo: string[] = [];
				const make = async (path: string, body: unknown) => {
					const made = await write<{ id: string }>(owner, 'POST', path, body);
					undo.unshift(`${path}/${made.id}`);
					return made.id;
				};
				try {
					const set = await make('/api/prompts/sets', { name: `Set ${id}` });
					const department = await make('/api/departments', { name: `Dept ${id}`, prompt_set_id: set });
					const free = await owner.ctx.get(`/api/numbers/free?department_id=${department}&limit=3`);
					const numbers = ((await free.json()) as { data: { numbers: string[] } }).data.numbers;
					const own = { department_id: department, prompt_set_id: set };
					const extension = await make('/api/extensions', { ...own, number: numbers[0], name: `Ext ${id}` });
					const queue = await make('/api/queues', { ...own, number: numbers[1], name: `Queue ${id}` });
					const menu = await make('/api/ivr-menus', { ...own, number: numbers[2], name: `Menu ${id}` });

					const role = id.toLowerCase();
					await write(owner, 'POST', '/api/roles', {
						key: role,
						name: `Role ${id}`,
						base_role: 'group_admin',
						permissions: [
							...['department', 'extension', 'queue', 'ivr'].flatMap((x) => [`${x}.view`, `${x}.edit`]),
							'device.view',
							...(sees ? ['prompt.view'] : [])
						]
					});
					undo.push(`/api/roles/${role}`);
					const made = await write<{ user: { id: string } }>(owner, 'POST', '/api/users', {
						username: id,
						password: e2ePassword(),
						department_id: department,
						role
					});
					undo.unshift(`/api/users/${made.user.id}`);
					const session = await signInApi(baseURL!, id, e2ePassword());
					await context.addCookies((await session.ctx.storageState()).cookies);
					await session.ctx.dispose();

					const asked: string[] = [];
					page.on('request', (r) => {
						if (new URL(r.url()).pathname === '/api/prompts/sets') asked.push(r.url());
					});
					/** The choice as this person gets it, then a save of the new name, which keeps the set */
					const check = async (record: string, name: string, save: string) => {
						const choice = page.getByRole('combobox', { name: 'Prompt set' });
						const field = page.getByRole('textbox', { name: /^Name/ });
						await expect(field).toHaveValue(name);
						if (sees) {
							await expect(choice).toHaveValue(set);
							await expect(choice.locator('option:checked')).toHaveText('Something in another department');
						} else await expect(choice).toHaveCount(0);
						await field.fill(`${name} B`);
						const sent = page.waitForResponse(
							(r) => r.request().method() === 'PATCH' && new URL(r.url()).pathname === record
						);
						await page.getByRole('button', { name: save, exact: true }).click();
						expect((await sent).status()).toBe(200);
						const now = (await (await owner.ctx.get(record)).json()) as {
							data: { name: string; prompt_set_id: string };
						};
						expect(now.data).toMatchObject({ name: `${name} B`, prompt_set_id: set });
					};

					await page.goto(`${UI}/admin/people/departments/${department}`);
					await page.getByRole('button', { name: /^Edit/ }).first().click();
					await check(`/api/departments/${department}`, `Dept ${id}`, 'Save');

					await page.goto(`${UI}/admin/devices/rooms/${extension}`);
					await page.getByRole('button', { name: /^Edit/ }).first().click();
					await check(`/api/extensions/${extension}`, `Ext ${id}`, 'Save');

					await page.goto(`${UI}/admin/incoming-calls/queues`);
					await queueMenu(page, `Queue ${id}`, 'Edit');
					await check(`/api/queues/${queue}`, `Queue ${id}`, 'Save');

					await page.goto(`${UI}/admin/incoming-calls/menus/${menu}`);
					await check(`/api/ivr-menus/${menu}`, `Menu ${id}`, 'Save the menu');

					expect(asked.length > 0).toBe(sees);
					// The page goes before its account does: its live connection would be refused
					await page.goto('about:blank');
				} finally {
					for (const path of undo) await write(owner, 'DELETE', path).catch(() => undefined);
					await owner.ctx.dispose();
				}
			}
		);
});
