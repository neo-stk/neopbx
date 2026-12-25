/**
 * Settings › Mail against the seeded server, whose mails go into the
 * test stack's folder (readMails in stack.ts): the seeded settings and
 * outbox, a test mail that arrives, a save that asks for the password
 * again, and the welcome mail of a new account with its password link.
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { addPerson, dialog, open, stepUpIfAsked } from '../people/actions.ts';
import { linkIn, mailDir, uniqueName, waitForMail } from '../stack.ts';
import { openMore } from '../settings/actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1' || !mailDir(), 'needs a seeded server with its mail folder');
test.use({
	role: 'owner',
	// A save is answered step_up_required until the password is given again
	allowProblems: /http 403: PUT .*\/api\/settings\/mail$|status of 403/
});

test('shows the seeded mail server and outbox, and a test mail arrives', async ({ page }) => {
	await open(page, '/settings?tab=mail', 'Settings');
	await expect(page.getByLabel('Host name')).toHaveValue('smtp.fernhill.example');
	await expect(
		page.getByText('This server writes its mails into a test folder and sends none.')
	).toBeVisible();
	await openMore(page, 'More mail settings');
	const outbox = page.getByRole('table', { name: 'Outbox' });
	// The seeded mails are the oldest, and the mails of other tests push them to a later page
	await expect(outbox.getByRole('row').nth(1)).toBeVisible();
	const seeded = async (address: RegExp) => {
		const row = outbox.getByRole('row', { name: address });
		const later = page.getByRole('button', { name: 'Next page' });
		while (!(await row.isVisible()) && (await later.isVisible()) && (await later.isEnabled())) {
			const listed = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/settings/mail/outbox');
			const first = await outbox.getByRole('row').nth(1).textContent();
			await later.click();
			await listed;
			await expect(outbox.getByRole('row').nth(1)).not.toHaveText(first ?? '');
		}
		return row;
	};
	// The newer one first: the list goes from new to old
	await expect(await seeded(/it-alt@fernhill\.example/)).toContainText('Recipient address rejected');
	await expect(await seeded(/lukas\.meyer@fernhill\.example/)).toContainText('Sent');
	await expectNoAxeViolations(page);

	const to = `${uniqueName('it')}@fernhill.example`;
	await page.getByLabel(/^Send to/).fill(to);
	await page.getByRole('button', { name: 'Send test mail' }).click();
	await expect(page.getByText(`The test mail went to ${to}.`)).toBeVisible();
	const m = await waitForMail((x) => x.kind === 'test' && x.to === to);
	expect(m.subject).toBe('Test mail from NeoPBX');
	expect(m.text).toContain('e2e_owner sent this test mail');
	expect(m.html).toContain('cid:logo@neopbx');
});

test('saving the sender asks for the password again', async ({ page }) => {
	await open(page, '/settings?tab=mail', 'Settings');
	const name = page.getByLabel('Sender name');
	await expect(name).toHaveValue('Fernhill IT');
	await name.fill('Fernhill IT Telefonanlage');
	const saved = page.waitForResponse(
		(r) => r.request().method() === 'PUT' && r.url().endsWith('/api/settings/mail') && r.ok()
	);
	await page.getByRole('button', { name: /^Save/ }).click();
	// The owner's session may have stepped up in the last five minutes already
	await stepUpIfAsked(page, saved);
	const answer = (await (await saved).json()) as { data: { from_name: string; password_set: boolean } };
	expect(answer.data.from_name).toBe('Fernhill IT Telefonanlage');
	await expect(dialog(page, 'Confirm it is you')).toBeHidden();
	await page.reload();
	await expect(page.getByLabel('Sender name')).toHaveValue('Fernhill IT Telefonanlage');
	await page.getByLabel('Sender name').fill('Fernhill IT');
	const back = page.waitForResponse(
		(r) => r.request().method() === 'PUT' && r.url().endsWith('/api/settings/mail') && r.ok()
	);
	await page.getByRole('button', { name: /^Save/ }).click();
	await stepUpIfAsked(page, back);
});

test('a new account with an address gets its password link by mail', async ({ page }) => {
	const username = uniqueName('mailed');
	const email = `${username}@fernhill.example`;
	await open(page, '/admin/people', 'People');
	await addPerson(page, { username, firstName: 'Lotte', lastName: 'Kramer', email });
	const sheet = dialog(page, /^Ready for /);
	await expect(sheet.getByText(`The link also went to ${email} by mail.`)).toBeVisible();
	const shown =
		(
			await sheet
				.getByText(/\/set-password#/)
				.first()
				.textContent()
		)?.trim() ?? '';
	const m = await waitForMail((x) => x.kind === 'welcome' && x.to === email);
	expect(m.subject).toBe('Your NeoPBX account');
	expect(linkIn(m)).toBe(shown);
	expect(linkIn(m).startsWith(new URL(page.url()).origin + `${UI}/set-password#`)).toBe(true);
});
