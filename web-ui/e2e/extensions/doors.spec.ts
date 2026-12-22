/**
 * A door station against a seeded server (Fernhill IT, cmd/devseed): the
 * door phone 211 with its people and camera, and an extension made a door
 * station, changed and made an ordinary one again. The code is typed and
 * never shown. The test stack runs without Asterisk: opening a door from a
 * call is proven in calls/door_test.go.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/extensions/doors
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { bodyOf, confirm, dialog, nextRequest, stepUp } from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { write } from '../stack.ts';
import { deleteNumbers, makeExtension, ownerApi, sheet, toast } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// A browser session proves the password before a door changes
test.use({ allowProblems: /http 403: (PUT|DELETE) .*\/api\/doors\/\d+$|status of 403/ });

test('an extension becomes a door station, changes, and becomes an ordinary one again', async ({
	page,
	baseURL
}) => {
	await deleteNumbers(baseURL!, ['268']);
	const id = await makeExtension(baseURL!, '268', 'Yard gate');
	const asked = dialog(page, 'Confirm it is you');
	const section = page.getByRole('region', { name: 'Door', exact: true });
	try {
		await page.goto(`/admin/devices/rooms/${id}`);
		await section.getByRole('button', { name: 'Make this a door station' }).click();
		const s = sheet(page, 'Yard gate as a door station');
		await expect(s.getByRole('checkbox', { name: /^200 / })).toBeVisible();
		await expectNoAxeViolations(page);

		// A code is needed, and a camera's address without a login in it
		await s.getByLabel(/^Address of the picture/).fill('http://viewer:pw@192.168.1.20/snap.jpg');
		await s.getByRole('button', { name: 'Save' }).click();
		await expect(s.getByText('Enter 1 to 8 digits, * or #.')).toBeVisible();
		await expect(s.getByText(/without a login in it/)).toBeVisible();

		await s.getByLabel(/^Code that opens the door/).fill('4711');
		await s.getByLabel(/^Address of the picture/).fill('http://192.168.1.20/snap.jpg');
		await s.getByRole('searchbox', { name: 'Find a person' }).fill('Jonas');
		await s.getByRole('checkbox', { name: /^201 / }).check();
		const put = nextRequest(page, 'PUT', new RegExp(`^/api/doors/${id}$`));
		await s.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await put)).toMatchObject({
			code: '4711',
			open_key: '#',
			tones: 'rfc4733',
			outside: false
		});
		const done = toast(page, 'The door of Yard gate was saved.');
		await expect(asked.or(done).first()).toBeVisible();
		if (await asked.isVisible()) await stepUp(page, e2ePassword());
		await expect(done).toBeVisible();
		await expect(section).toContainText('201 Jonas');
		await expect(page.locator('main')).not.toContainText('4711');
		await expectNoAxeViolations(page);

		// A change without the code keeps it
		await section.getByRole('button', { name: 'Edit' }).click();
		const e = sheet(page, 'Door of Yard gate');
		await expect(e.getByLabel(/^Code that opens the door/)).toHaveValue('');
		await e.getByRole('combobox', { name: 'Key to press in the call' }).selectOption('5');
		const again = nextRequest(page, 'PUT', new RegExp(`^/api/doors/${id}$`));
		await e.getByRole('button', { name: 'Save' }).click();
		expect(bodyOf(await again)).not.toHaveProperty('code');
		await expect(e).toBeHidden();
		await expect(section).toContainText('5');

		await section.getByRole('button', { name: 'Remove door' }).click();
		await confirm(page, 'Remove this door?', 'Remove door');
		await expect(section.getByRole('button', { name: 'Make this a door station' })).toBeVisible();
	} finally {
		await deleteNumbers(baseURL!, ['268']);
	}
});

test.describe("as the department's admin", () => {
	test.use({ role: 'group_admin' });

	test('sees the door, and nothing to change it with', async ({ page, baseURL }) => {
		await deleteNumbers(baseURL!, ['468']);
		const id = await makeExtension(baseURL!, '468', 'Sales gate', 'Sales');
		const s = await ownerApi(baseURL!);
		const token = await write<{ item: { id: string }; token: string }>(s, 'POST', '/api/tokens', {
			name: 'e2e door',
			permissions: ['extension.view', 'door.edit']
		});
		try {
			const made = await s.ctx.put(`/api/doors/${id}`, {
				headers: { Authorization: `Bearer ${token.token}` },
				data: { code: '4711', open_key: '5' }
			});
			expect(made.ok(), 'the door is set up').toBe(true);
			await page.goto(`/admin/devices/rooms/${id}`);
			const section = page.getByRole('region', { name: 'Door', exact: true });
			await expect(section).toContainText('Key to press in the call');
			await expect(section.getByRole('button')).toHaveCount(0);
			// The extension itself they may change
			await expect(page.getByRole('button', { name: 'Edit', exact: true })).toBeVisible();
		} finally {
			await write(s, 'DELETE', `/api/tokens/${token.item.id}`);
			await s.ctx.dispose();
			await deleteNumbers(baseURL!, ['468']);
		}
	});
});
