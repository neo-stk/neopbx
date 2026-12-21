/**
 * Ring groups and paging groups against a seeded server
 * (.github/test-stack/up.sh): the seeded groups of Fernhill IT, a ring
 * group made with members ordered by keyboard and by drag, its
 * no-answer destination, its deletion, a paging group with listed
 * senders, the intercom settings, and what a manager and a receptionist
 * see. The tests change the server's data, so they run in order.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test ringgroups
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, open, rowMenu } from '../people/actions.ts';
import {
	addMember,
	dragMember,
	expectToast,
	memberEditor,
	memberList,
	memberNames,
	moveWithKeys,
	noAnswerTo,
	sheet
} from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

/** The refusals the tests ask for are no failures */
test.use({
	allowProblems:
		/http 4(03|09): (PATCH|POST) .*\/api\/(ring-groups|paging-groups|intercom)|status of 4(03|09)/
});

test.describe('Ring groups', () => {
	test('lists the seeded ring groups with strategy, members and destination; axe finds nothing', async ({
		page
	}) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		const support = page.getByRole('row', { name: /^600 Support line/ });
		await expect(support).toContainText('Ring all');
		await expect(support).toContainText('3 members');
		await expect(support).toContainText('202 Lea Brandt');
		await expect(page.getByRole('row', { name: /^601 Front desk/ })).toContainText('600 Support line');
		await expectNoAxeViolations(page);
	});

	test('adds a ring group: members ordered with the keyboard, a no-answer destination', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		await page.getByRole('button', { name: 'Add ring group' }).click();
		const s = sheet(page, 'Add a ring group');
		await s.getByRole('textbox', { name: 'Name' }).fill('Workshop');
		await s.getByRole('textbox', { name: /^Number/ }).fill('610');
		await s.getByRole('radio', { name: /Prioritised hunt/ }).check();
		await s.getByRole('textbox', { name: 'Ring time in seconds' }).fill('12');
		const editor = memberEditor(s, 'rg-members');
		await addMember(editor, 'Choose an extension', '200 Clara Fernhill');
		await addMember(editor, 'Choose an extension', '203 Lukas Meyer');
		const list = memberList(s);
		await moveWithKeys(list, /203 Lukas Meyer/, 'ArrowUp');
		expect(await memberNames(list)).toEqual(['203 Lukas Meyer, 1 of 2', '200 Clara Fernhill, 2 of 2']);
		await expect(list.getByRole('button', { name: /^203 Lukas Meyer/ })).toBeFocused();
		await noAnswerTo(s, 'Extension', '202 Lea Brandt');
		await expectNoAxeViolations(page);
		const sent = nextRequest(page, 'POST', /^\/api\/ring-groups$/);
		await s.getByRole('button', { name: 'Add ring group' }).click();
		const body = bodyOf(await sent);
		expect(body).toMatchObject({
			name: 'Workshop',
			number: '610',
			strategy: 'prioritised_hunt',
			ring_seconds: 12,
			no_answer_destination: { kind: 'extension' }
		});
		expect((body.member_ids as string[]).length).toBe(2);
		await expectToast(page, 'Workshop was added.');
		await expect(page.getByRole('row', { name: /Workshop/ })).toContainText('Lukas Meyer, Clara Fernhill');
	});

	test('a member dragged by its handle changes the order that is saved', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		await page
			.getByRole('row', { name: /Workshop/ })
			.getByText('Workshop')
			.click();
		const s = sheet(page, 'Change Workshop');
		const list = memberList(s);
		await dragMember(page, list, /203 Lukas Meyer/, /200 Clara Fernhill/);
		expect(await memberNames(list)).toEqual(['200 Clara Fernhill, 1 of 2', '203 Lukas Meyer, 2 of 2']);
		const sent = nextRequest(page, 'PATCH', /^\/api\/ring-groups\/\d+$/);
		await s.getByRole('button', { name: 'Save' }).click();
		const body = bodyOf(await sent);
		expect(Object.keys(body)).toEqual(['member_ids']);
		await expectToast(page, 'Workshop was saved.');
		await expect(page.getByRole('row', { name: /Workshop/ })).toContainText('Clara Fernhill, Lukas Meyer');
	});

	test('calls nobody answers go to a mailbox', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		const row = page.getByRole('row', { name: /Workshop/ });
		await row.getByText('Workshop').click();
		const s = sheet(page, 'Change Workshop');
		await noAnswerTo(s, 'Voicemail', '200 Clara Fernhill');
		const sent = nextRequest(page, 'PATCH', /^\/api\/ring-groups\/\d+$/);
		await s.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toMatchObject({ no_answer_destination: { kind: 'voicemail' } });
		await expectToast(page, 'Workshop was saved.');
		await expect(row).toContainText('Voicemail 200 Clara Fernhill');
	});

	test('a number that is taken is refused where the sheet says why', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		await page.getByRole('button', { name: 'Add ring group' }).click();
		const s = sheet(page, 'Add a ring group');
		await s.getByRole('textbox', { name: 'Name' }).fill('Clash');
		await s.getByRole('textbox', { name: /^Number/ }).fill('200');
		await s.getByRole('button', { name: 'Add ring group' }).click();
		await expect(s.getByText('This internal number belongs to something else already.')).toBeVisible();
		await s.getByRole('button', { name: 'Cancel' }).click();
	});

	test('deletes a ring group after asking', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		await rowMenu(page, 'Actions for Workshop', 'Delete…');
		const removed = nextRequest(page, 'DELETE', /^\/api\/ring-groups\/\d+$/);
		await confirm(page, 'Delete ring group', 'Delete');
		await removed;
		await expectToast(page, 'Workshop was deleted.');
		await expect(page.getByRole('row', { name: /Workshop/ })).toHaveCount(0);
	});
});

test.describe('Paging groups and intercom', () => {
	test('lists the seeded paging group and the intercom code; axe finds nothing', async ({ page }) => {
		await open(page, '/admin/devices/paging', /^(Devices|Paging)$/);
		const row = page.getByRole('row', { name: /Workshop speakers/ });
		await expect(row).toContainText('Only the people listed');
		await expect(row).toContainText('Lea Brandt');
		await expect(page.getByText(/Dial \*90 and an extension's number/)).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('adds a paging group that only listed people may page', async ({ page }) => {
		await open(page, '/admin/devices/paging', /^(Devices|Paging)$/);
		await page.getByRole('button', { name: 'Add paging group' }).click();
		const s = sheet(page, 'Add a paging group');
		await s.getByRole('textbox', { name: 'Name' }).fill('Car park');
		await s.getByRole('textbox', { name: /^Number/ }).fill('651');
		await addMember(memberEditor(s, 'pg-members'), 'Choose an extension', '201 Jonas Weber');
		await s.getByRole('radio', { name: /Only the people listed/ }).check();
		const sent = nextRequest(page, 'POST', /^\/api\/paging-groups$/);
		await s.getByRole('button', { name: 'Add paging group' }).click();
		await expect(s.getByText('List at least one extension that may page.')).toBeVisible();
		await addMember(memberEditor(s, 'pg-sender-list'), 'Choose an extension that may page', '202 Lea Brandt');
		await s.getByRole('checkbox', { name: 'Page phones that are in a call' }).check();
		await s.getByRole('button', { name: 'Add paging group' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Car park',
			senders: 'listed',
			include_busy: true,
			max_seconds: 300
		});
		await expectToast(page, 'Car park was added.');
		await rowMenu(page, 'Actions for Car park', 'Delete…');
		await confirm(page, 'Delete paging group', 'Delete');
		await expectToast(page, 'Car park was deleted.');
	});

	test('changes the intercom code and who may call whom, then back', async ({ page }) => {
		await open(page, '/admin/devices/paging', /^(Devices|Paging)$/);
		await page.getByRole('button', { name: 'Change intercom…' }).click();
		const d = dialog(page, 'Intercom');
		await d.getByRole('textbox', { name: 'Intercom code' }).fill('9');
		await d.getByRole('button', { name: 'Save' }).click();
		await expect(d.getByText('The intercom code is * or # and one to three digits, like *90.')).toBeVisible();
		await d.getByRole('textbox', { name: 'Intercom code' }).fill('#7');
		await d.getByRole('combobox', { name: 'Who may call whom' }).selectOption({ label: 'Everyone' });
		const sent = nextRequest(page, 'PATCH', /^\/api\/intercom\/settings$/);
		await d.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await sent)).toEqual({ code: '#7', scope: 'everyone' });
		await expectToast(page, 'The intercom settings were saved.');
		await expect(page.getByText(/Dial #7 and an extension's number/)).toBeVisible();
		await expect(page.getByText('Who may call whom: Everyone')).toBeVisible();
		await page.getByRole('button', { name: 'Change intercom…' }).click();
		await d.getByRole('textbox', { name: 'Intercom code' }).fill('*90');
		await d
			.getByRole('combobox', { name: 'Who may call whom' })
			.selectOption({ label: 'Within a department' });
		await d.getByRole('button', { name: 'Save' }).click();
		await expect(page.getByText(/Dial \*90 and an extension's number/)).toBeVisible();
	});
});

test.describe('as a manager of Support', () => {
	test.use({ role: 'manager' });

	test('sees and changes the groups of Support only, and not the intercom settings', async ({ page }) => {
		await open(page, '/admin/incoming-calls/ring-groups', /^(Incoming calls|Ring groups)$/);
		await expect(page.getByRole('row', { name: /^600 Support line/ })).toBeVisible();
		await expect(page.getByRole('row', { name: /^601 Front desk/ })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add ring group' })).toBeVisible();
		await open(page, '/admin/devices/paging', /^(Devices|Paging)$/);
		await expect(page.getByRole('main').getByText('No paging groups yet.')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Change intercom…' })).toHaveCount(0);
	});
});

test.describe('as a receptionist', () => {
	test.use({ role: 'receptionist' });

	test('has no ring group pages', async ({ page }) => {
		await page.goto('/ring-groups');
		await expect(page.getByRole('heading', { level: 1, name: 'Ring groups' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Add ring group' })).toHaveCount(0);
	});
});
