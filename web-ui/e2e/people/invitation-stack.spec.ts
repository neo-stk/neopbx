/**
 * App invitations against a seeded server (docs/app-sign-in.md, Invitation):
 * the owner invites a new person to the app from the person's page after a
 * step-up, the invitation opened in a browser sets the password once, and
 * the page then says where it was used. A second invitation is withdrawn
 * and stops working.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test e2e/people/invitation-stack.spec.ts
 */
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import { UI } from '../roles.ts';
import { makeAccount, uniqueName, write } from '../stack.ts';
import { ownerApi } from '../extensions/actions.ts';
import { confirm, dialog, stepUpIfAsked } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
// Making an invitation answers 403 step_up_required until the owner confirmed it is them
test.use({ allowProblems: [/http 403: POST .*\/app-invitations$|status of 403/] });

async function newcomer(baseURL: string, username: string): Promise<string> {
	const s = await ownerApi(baseURL);
	try {
		return await makeAccount(s, { username, first_name: 'Nora', last_name: 'Lindqvist' });
	} finally {
		await s.ctx.dispose();
	}
}

async function remove(baseURL: string, id: string): Promise<void> {
	const s = await ownerApi(baseURL);
	try {
		await write(s, 'DELETE', `/api/users/${id}`);
	} finally {
		await s.ctx.dispose();
	}
}

/** Makes an invitation on the person's page and answers its link */
async function invite(page: import('@playwright/test').Page, id: string): Promise<string> {
	await page.goto(`${UI}/admin/people/users/${id}`);
	await expect(page.getByRole('heading', { level: 1, name: 'Nora Lindqvist' })).toBeVisible();
	const section = page.getByRole('region', { name: 'App invitations' });
	await section.getByRole('button', { name: 'Invite to the app' }).click();
	const d = dialog(page, 'Invite to the app');
	await d.getByRole('button', { name: 'Make invitation' }).click();
	// The owner's session may have stepped up a moment ago; else the dialog asks
	const qr = d.getByRole('img', { name: 'QR code of the app invitation for Nora Lindqvist' });
	await stepUpIfAsked(page, qr);
	const link = ((await d.locator('code.value').first().textContent()) ?? '').trim();
	expect(link).toMatch(/\/invite#secret=[0-9a-f]{64}&v=1$/);
	await d.getByRole('button', { name: 'Done' }).click();
	await expect(section.getByText(/^Open until /)).toBeVisible();
	return link;
}

test('an invitation opened in a browser sets the password once and the page says where it was used', async ({
	page,
	browser,
	baseURL
}) => {
	const username = uniqueName('nora');
	const id = await newcomer(baseURL!, username);
	try {
		const link = await invite(page, id);
		await expectNoAxeViolations(page);

		const guest = await browser.newContext();
		try {
			const p = await guest.newPage();
			await p.goto(link);
			await expect(p.getByRole('heading', { level: 1, name: 'Set up your account' })).toBeVisible();
			await expect(p.getByText(`This invitation is for Nora Lindqvist, account ${username}.`)).toBeVisible();
			expect(new URL(p.url()).hash).toBe('');
			await expect(p.getByRole('link', { name: 'Open in the NeoPBX app' })).toHaveAttribute(
				'href',
				/^neopbx:\/\/invite#/
			);
			await expectNoAxeViolations(p);
			await p.getByLabel('Password', { exact: true }).fill('a long phrase for nora 7');
			await p.getByLabel('Password again').fill('a long phrase for nora 7');
			await p.getByRole('button', { name: 'Set the password' }).click();
			await expect(p.getByRole('heading', { level: 1, name: 'Your password is set' })).toBeVisible();

			await p.goto(link);
			await expect(p.getByRole('heading', { level: 1, name: 'This invitation does not work' })).toBeVisible();
		} finally {
			await guest.close();
		}

		await page.reload();
		const section = page.getByRole('region', { name: 'App invitations' });
		await expect(section.getByText(/^Used on .* in a browser from /)).toBeVisible();
		await expect(section.getByRole('button', { name: 'Invite to the app' })).toHaveCount(0);
	} finally {
		await remove(baseURL!, id);
	}
});

test('a withdrawn invitation stops working', async ({ page, browser, baseURL }) => {
	const username = uniqueName('nora');
	const id = await newcomer(baseURL!, username);
	try {
		const link = await invite(page, id);
		const section = page.getByRole('region', { name: 'App invitations' });
		await section.getByRole('button', { name: 'Withdraw' }).click();
		await confirm(page, 'Withdraw the invitation?', 'Withdraw');
		await expect(section.getByText(/^Withdrawn on /)).toBeVisible();

		const guest = await browser.newContext();
		try {
			const p = await guest.newPage();
			await p.goto(link);
			await expect(p.getByRole('heading', { level: 1, name: 'This invitation does not work' })).toBeVisible();
		} finally {
			await guest.close();
		}
	} finally {
		await remove(baseURL!, id);
	}
});
