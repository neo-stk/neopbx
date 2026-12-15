/**
 * Music on hold against a seeded server (.github/test-stack/up.sh): the
 * seeded classes of Fernhill IT and what plays them, a class made with
 * its order of play, a file uploaded into it, its order changed, the
 * file removed and the class deleted, a department's class, and what a
 * manager and a user see. The tests change the server's data, so they
 * run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test music
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';
import { expectToast } from '../ringgroups/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** A second of a soft tone as a 16-bit 8 kHz WAV file */
function tone(hz: number): Buffer {
	const rate = 8000;
	const pcm = Buffer.alloc(rate * 2);
	for (let i = 0; i < rate; i++) {
		pcm.writeInt16LE(Math.round(Math.sin((2 * Math.PI * hz * i) / rate) * 0.3 * 32767), i * 2);
	}
	const head = Buffer.alloc(44);
	head.write('RIFF', 0);
	head.writeUInt32LE(36 + pcm.length, 4);
	head.write('WAVEfmt ', 8);
	head.writeUInt32LE(16, 16);
	head.writeUInt16LE(1, 20);
	head.writeUInt16LE(1, 22);
	head.writeUInt32LE(rate, 24);
	head.writeUInt32LE(rate * 2, 28);
	head.writeUInt16LE(2, 32);
	head.writeUInt16LE(16, 34);
	head.write('data', 36);
	head.writeUInt32LE(pcm.length, 40);
	return Buffer.concat([head, pcm]);
}

/** A row of the classes table, which a department's row would match too */
const classRow = (page: import('@playwright/test').Page, name: string) =>
	page.getByRole('table', { name: 'Classes' }).getByRole('row', { name: new RegExp(`^${name}`) });

test.describe('Music on hold', () => {
	test('lists the seeded classes and what plays them; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);
		const lobby = classRow(page, 'fernhill-lobby');
		await expect(lobby).toContainText('Your files');
		await expect(lobby).toContainText('In order');
		await expect(lobby).toContainText('2 files');
		const sales = classRow(page, 'fernhill-sales');
		await expect(sales).toContainText('Shuffled');
		await expect(sales).toContainText('Department Sales');
		await expect(page.getByRole('combobox', { name: 'Class for Sales' })).toHaveValue('fernhill-sales');
		await expectNoAxeViolations(page);
	});

	test('a class made with its order of play takes an uploaded file', async ({ page }) => {
		await open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);
		await page.getByRole('button', { name: 'Add class' }).click();
		const d = dialog(page, 'Add class');
		await d.getByRole('textbox', { name: /^Name/ }).fill('Lobby Two');
		await d.getByRole('button', { name: 'Add class' }).click();
		await expect(d.getByText('Use lowercase letters, digits, - and _, up to 40.')).toBeVisible();
		await d.getByRole('textbox', { name: /^Name/ }).fill('e2e-hold');
		await d.getByRole('radio', { name: /In order/ }).check();
		const created = nextRequest(page, 'POST', /^\/api\/music\/classes$/);
		await d.getByRole('button', { name: 'Add class' }).click();
		expect(bodyOf(await created)).toEqual({ name: 'e2e-hold', sort: 'alpha' });

		const s = dialog(page, 'e2e-hold');
		await expect(s.getByText(/This class has no files yet/)).toBeVisible();
		await s.getByLabel('File', { exact: true }).setInputFiles({
			name: 'e2e-first.wav',
			mimeType: 'audio/wav',
			buffer: tone(440)
		});
		await s.getByRole('button', { name: 'Upload' }).click();
		const status = s.getByRole('status');
		await expect(status).toHaveText('e2e-first.wav was added.');
		await s.getByLabel('File', { exact: true }).setInputFiles({
			name: 'e2e-second.wav',
			mimeType: 'audio/wav',
			buffer: tone(523)
		});
		await s.getByRole('button', { name: 'Upload' }).click();
		await expect(status).toHaveText('e2e-second.wav was added.');
		const files = s.getByRole('list', { name: 'Files' });
		await expect(files.getByRole('listitem')).toHaveCount(2);
		await expect(s.getByLabel('Listen to e2e-first.wav')).toBeVisible();
		await expectNoAxeViolations(page);

		const ordered = nextRequest(page, 'PUT', /^\/api\/music\/classes\/e2e-hold\/order$/);
		await s.getByRole('button', { name: 'Move e2e-second.wav up' }).click();
		expect((bodyOf(await ordered).file_ids as string[]).length).toBe(2);
		await expect(files.getByRole('listitem').first()).toContainText('1. e2e-second.wav');

		const sorted = nextRequest(page, 'PATCH', /^\/api\/music\/classes\/e2e-hold$/);
		await s.getByRole('radio', { name: /Shuffled/ }).check();
		expect(bodyOf(await sorted)).toEqual({ sort: 'random' });
		await expect(status).toHaveText('The class plays shuffled now.');
		await s.getByRole('button', { name: 'Done' }).click();
		await expect(classRow(page, 'e2e-hold')).toContainText('2 files');
	});

	test('a department plays a class of its own and the default again', async ({ page }) => {
		await open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);
		const pick = page.getByRole('combobox', { name: 'Class for Accounting' });
		const set = nextRequest(page, 'PUT', /^\/api\/music\/departments\/\d+$/);
		await pick.selectOption('e2e-hold');
		expect(bodyOf(await set)).toEqual({ class: 'e2e-hold' });
		await expectToast(page, 'Accounting plays e2e-hold now.');
		await expect(classRow(page, 'e2e-hold')).toContainText('Department Accounting');
		await pick.selectOption('');
		await expectToast(page, 'Accounting plays the default class again.');
	});

	test('removes a file and deletes the class', async ({ page }) => {
		await open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);
		await rowMenu(page, 'Actions for e2e-hold', 'Open');
		const s = dialog(page, 'e2e-hold');
		await s
			.getByRole('listitem')
			.filter({ hasText: 'e2e-first.wav' })
			.getByRole('button', { name: 'Remove…' })
			.click();
		await confirm(page, 'Remove file', 'Remove');
		await expectToast(page, 'e2e-first.wav was removed.');
		await expect(s.getByRole('list', { name: 'Files' }).getByRole('listitem')).toHaveCount(1);
		await s.getByRole('button', { name: 'Done' }).click();
		await rowMenu(page, 'Actions for e2e-hold', 'Delete…');
		await confirm(page, 'Delete class', 'Delete');
		await expectToast(page, 'e2e-hold was deleted.');
		await expect(classRow(page, 'e2e-hold')).toHaveCount(0);
	});
});

test.describe('as a manager', () => {
	test.use({ role: 'manager' });
	test('sees the classes and opens one, and picks the class of its own department only', async ({ page }) => {
		await open(page, '/admin/incoming-calls/announcements', /^(Incoming calls|Announcements)$/);
		await expect(classRow(page, 'fernhill-lobby')).toBeVisible();
		const departments = page.getByRole('table', { name: 'Departments' });
		await expect(departments.getByRole('row', { name: /^Support/ })).toBeVisible();
		await expect(departments.getByRole('row', { name: /^Sales/ })).toHaveCount(0);
		await expect(page.getByRole('combobox', { name: 'Class for Support' })).toHaveValue('');
		await classRow(page, 'fernhill-lobby').click();
		const s = dialog(page, 'fernhill-lobby');
		await expect(s.getByRole('list', { name: 'Files' }).getByRole('listitem')).toHaveCount(2);
	});
});

test.describe('as a user', () => {
	test.use({ role: 'user' });
	test('the page says no access', async ({ page }) => {
		await page.goto(`${UI}/music-on-hold`);
		await expect(page.getByRole('heading', { level: 1, name: /permission|access/i })).toBeVisible();
	});
});
