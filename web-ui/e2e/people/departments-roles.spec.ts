/**
 * Departments and Roles, as an owner, against the fixture server's sample
 * data (tests/fixtures/accounts). Steps in actions.ts.
 */
import fs from 'node:fs';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import {
	addDepartment,
	bodyOf,
	confirm,
	dialog,
	nextRequest,
	open,
	rowMenu,
	saveChanges,
	togglePermission
} from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES !== '1', 'the sample data is the fixture server’s');

test.describe('Departments', () => {
	test('lists the departments with their range and members, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/people/departments', 'Departments');
		await expect(page.getByRole('row', { name: /Support/ })).toContainText('300 to 399');
		await expect(page.getByText('One company: departments share the directory.')).toBeVisible();
		await expectNoAxeViolations(page);
	});

	test('a range with one end is refused before it is sent; a whole one is sent', async ({ page }) => {
		await open(page, '/admin/people/departments', 'Departments');
		await addDepartment(page, { name: 'Lager', rangeStart: '500' });
		const sheet = dialog(page, 'Add department');
		await expect(sheet.getByText('Enter both ends of the range, or neither.')).toBeVisible();
		const sent = nextRequest(page, 'POST', /^\/api\/departments$/);
		await sheet.getByLabel('To', { exact: true }).fill('599');
		await sheet.getByRole('button', { name: 'Add department' }).click();
		expect(bodyOf(await sent)).toMatchObject({
			name: 'Lager',
			number_range_start: '500',
			number_range_end: '599'
		});
		await expect(page.getByText(/added\.$/).first()).toBeVisible();
	});

	test('a department page: members, change a role in place, remove a member', async ({ page }) => {
		await open(page, '/departments/3', 'Support');
		const role = page.getByRole('combobox', { name: 'Role of Mia Wagner' });
		await expect(role).toHaveValue('user');
		const sent = nextRequest(page, 'PUT', /^\/api\/departments\/3\/members\/\d+$/);
		await role.selectOption('receptionist');
		expect(bodyOf(await sent)).toEqual({ role: 'receptionist' });
		await expect(page.getByText('Mia Wagner is now Receptionist.')).toBeVisible();

		await rowMenu(page, 'Actions for Paul Richter', 'Remove from department…');
		const removed = nextRequest(page, 'DELETE', /^\/api\/departments\/3\/members\/\d+$/);
		await confirm(page, 'Remove this member?', 'Remove');
		await removed;
		await expect(page.getByText('Paul Richter removed.')).toBeVisible();
	});

	test('a department with members cannot be deleted from its page', async ({ page }) => {
		await open(page, '/departments/3', 'Support');
		await expect(
			page.getByText('Remove every member first. Only an empty department can be deleted.')
		).toBeVisible();
		await expect(page.getByRole('button', { name: 'Delete…' })).toBeDisabled();
	});
});

test.describe('Roles', () => {
	test('lists built-in and custom roles, and axe finds nothing', async ({ page }) => {
		await open(page, '/admin/people/roles', 'Roles');
		await expect(page.getByRole('row', { name: /Night shift/ })).toContainText('Custom');
		await expect(page.getByRole('row', { name: /^Owner/ })).toContainText('System role');
		await expectNoAxeViolations(page);
	});

	test('a built-in role: a permission off, saved with its whole list, said in a toast', async ({ page }) => {
		await open(page, '/roles/manager', 'Manager');
		await togglePermission(page, 'Delete recordings');
		await expect(page.getByText('1 unsaved change')).toBeVisible();
		const sent = nextRequest(page, 'PUT', /^\/api\/roles\/manager\/permissions$/);
		await saveChanges(page);
		const list = bodyOf(await sent).permissions as string[];
		expect(list).not.toContain('recording.delete');
		expect(list).toContain('recording.view');
		expect(list).toContain('lookup.search');
		await expect(page.getByText(/^Saved: Delete recordings off\./)).toBeVisible();
	});

	test('the owner role is fixed: its permissions show, none can be changed', async ({ page }) => {
		const role = JSON.parse(fs.readFileSync('tests/fixtures/accounts/role.json', 'utf8')) as {
			data: Record<string, unknown>;
		};
		await page.route('**/api/roles/owner', (route) =>
			route.fulfill({
				json: { ...role, data: { ...role.data, key: 'owner', name: 'Owner', scope: 'system', rank: 100 } }
			})
		);
		await open(page, '/roles/owner', 'Owner');
		await expect(page.getByText('The owner holds every permission. This cannot be changed.')).toBeVisible();
		await expect(page.getByRole('checkbox', { name: 'See accounts', exact: true })).toBeDisabled();
		await expect(page.getByRole('button', { name: 'Rename' })).toHaveCount(0);
	});

	test('panel access of a role: a level chosen and saved', async ({ page }) => {
		await open(page, '/roles/manager?tab=access', 'Manager');
		await expect(page.getByRole('tab', { name: 'Panel access', selected: true })).toBeVisible();
		await page.getByRole('combobox', { name: 'Level for Recordings' }).selectOption('read');
		const sent = nextRequest(page, 'PUT', /^\/api\/roles\/manager\/panel-access$/);
		await page.getByRole('button', { name: 'Save panel access' }).click();
		expect(bodyOf(await sent)).toEqual({ sections: { recordings: 'read' } });
		await expect(page.getByText('Panel access saved.')).toBeVisible();
	});

	test('a new role from a base role takes its permissions and opens its page', async ({ page }) => {
		await open(page, '/admin/people/roles', 'Roles');
		await page.getByRole('button', { name: 'New role' }).click();
		const d = dialog(page, 'New role');
		await d.getByLabel(/^Name/).fill('Night shift lead');
		await d.getByLabel('Based on').selectOption({ label: 'Receptionist' });
		const sent = nextRequest(page, 'POST', /^\/api\/roles$/);
		await d.getByRole('button', { name: 'Create' }).click();
		const body = bodyOf(await sent);
		expect(body).toMatchObject({
			key: 'night_shift_lead',
			name: 'Night shift lead',
			base_role: 'receptionist'
		});
		expect((body.permissions as string[]).length).toBeGreaterThan(0);
		await expect(page).toHaveURL(/\/roles\/night_shift$/);
	});
});
